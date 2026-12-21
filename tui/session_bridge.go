package tui

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/analytically/gdiff/agent/session"
	"github.com/analytically/gdiff/core/changeset"
	"github.com/analytically/gdiff/vcs/git"
)

func (a *App) startLiveSession(ctx context.Context) {
	sessionID := fmt.Sprintf("sess-%d", time.Now().UnixNano())
	info := a.buildSessionSnapshot(sessionID)
	screen := a.screen
	stateCh := make(chan session.SessionInfo, 1)

	a.mu.Lock()
	a.sessionID = sessionID
	a.stateCh = stateCh
	a.mu.Unlock()

	a.wg.Add(1)
	go func() {
		defer a.wg.Done()
		lc, err := session.ConnectLive(ctx, info)
		if err != nil || lc == nil {
			return
		}
		defer lc.Close()
		a.mu.Lock()
		a.liveSession = lc
		a.mu.Unlock()

		// Dedicated sender goroutine serializes state pushes in order with zero goroutine sprawl.
		connDone := make(chan struct{})
		sendDone := make(chan struct{})
		go func() {
			defer close(sendDone)
			for {
				select {
				case <-ctx.Done():
					return
				case <-connDone:
					return
				case st, ok := <-stateCh:
					if !ok {
						return
					}
					_ = lc.SendState(st)
				}
			}
		}()
		defer func() {
			close(connDone)
			<-sendDone
		}()

		for {
			select {
			case <-ctx.Done():
				return
			case req, ok := <-lc.Commands:
				if !ok {
					return
				}
				if screen != nil {
					_ = screen.PostEvent(&sessionCmdEvent{when: time.Now(), req: req})
				}
			}
		}
	}()
}

func (a *App) pushSessionState() {
	a.mu.Lock()
	ch := a.stateCh
	sid := a.sessionID
	a.mu.Unlock()
	if ch == nil || sid == "" {
		return
	}
	info := a.buildSessionSnapshot(sid)
	// Non-blocking coalescing send: drop stale queued snapshot and enqueue latest.
	select {
	case ch <- info:
	default:
		select {
		case <-ch:
		default:
		}
		select {
		case ch <- info:
		default:
		}
	}
}

func (a *App) onSessionCommand(ctx context.Context, req session.Request) {
	switch req.Action {
	case "navigate":
		a.stopMomentum()
		a.currentLine = 0
		hdrH := a.streamCommitHeaderHeight()
		handledComment := false
		if req.CommentID != "" {
			for _, n := range a.notes {
				if n.ID == req.CommentID {
					handledComment = true
					a.currentLine = n.Line
					if idx, ok := a.pathIndex[n.FilePath]; ok {
						slot := &a.slots[idx]
						off := 0
						if n.Hunk > 0 && n.Hunk <= len(slot.hunkOffsets) {
							a.selectedHunk = n.Hunk - 1
							off = hunkLandingOffset(slot, n.Hunk-1)
						} else if n.Line > 0 {
							if hi, lo, found := a.resolveHunkAndOffsetForLine(slot, n.Side, n.Line); found {
								a.selectedHunk = hi
								off = lo
							}
						}
						a.scrollY = hdrH + a.layout.offsets[idx] + off
						a.clampScroll(a.bodyH())
						a.syncSidebarToActive()
						a.statusMsg = fmt.Sprintf("navigated: %s", n.FilePath)
					}
					break
				}
			}
		}
		if !handledComment && req.FilePath != "" {
			if idx, ok := a.pathIndex[req.FilePath]; ok {
				slot := &a.slots[idx]
				if req.Line > 0 {
					a.currentLine = req.Line
					if hi, lo, found := a.resolveHunkAndOffsetForLine(slot, req.Side, req.Line); found {
						a.selectedHunk = hi
						a.scrollY = hdrH + a.layout.offsets[idx] + lo
					} else if req.HunkNumber > 0 && req.HunkNumber-1 < len(slot.hunkOffsets) {
						a.selectedHunk = req.HunkNumber - 1
						a.scrollY = hdrH + a.layout.offsets[idx] + hunkLandingOffset(slot, req.HunkNumber-1)
					} else {
						a.selectedHunk = 0
						a.scrollY = hdrH + a.layout.offsets[idx]
					}
				} else if req.HunkNumber > 0 {
					a.selectedHunk = req.HunkNumber - 1
					if req.HunkNumber-1 < len(slot.hunkOffsets) {
						a.scrollY = hdrH + a.layout.offsets[idx] + hunkLandingOffset(slot, req.HunkNumber-1)
					} else {
						a.scrollY = hdrH + a.layout.offsets[idx]
					}
				} else {
					a.selectedHunk = 0
					a.scrollY = hdrH + a.layout.offsets[idx]
				}
				a.clampScroll(a.bodyH())
				a.syncSidebarToActive()
				a.statusMsg = fmt.Sprintf("navigated: %s", req.FilePath)
			}
		}
		a.pushSessionState()

	case "reload":
		a.applySessionReload(ctx, req)

	case "comment-add":
		hunk := 0
		if req.FilePath != "" && req.Line > 0 {
			if idx, ok := a.pathIndex[req.FilePath]; ok && a.slots[idx].diff != nil {
				for hi, h := range a.slots[idx].diff.Hunks {
					start, count := h.NewStart, h.NewCount
					if req.Side == "old" {
						start, count = h.OldStart, h.OldCount
					}
					if count == 0 {
						count = 1
					}
					if req.Line >= start && req.Line < start+count {
						hunk = hi + 1
						break
					}
				}
			}
		}
		a.notes = append(a.notes, changeset.Note{
			ID:        req.CommentID,
			FilePath:  req.FilePath,
			Side:      req.Side,
			Line:      req.Line,
			Hunk:      hunk,
			Summary:   req.Summary,
			Rationale: req.Rationale,
			Markup:    req.Markup,
			Author:    req.Author,
			Kind:      "agent",
		})
		if req.Reveal && req.FilePath != "" {
			if idx, ok := a.pathIndex[req.FilePath]; ok {
				a.scrollY = a.streamCommitHeaderHeight() + a.layout.offsets[idx]
				if hunk > 0 && hunk-1 < len(a.slots[idx].hunkOffsets) {
					a.scrollY += a.slots[idx].hunkOffsets[hunk-1]
					a.selectedHunk = hunk - 1
				}
				a.syncSidebarToActive()
			}
			a.opts.AgentNotes = true
		}
		a.pushSessionState()
		a.statusMsg = "note added"

	case "comment-apply":
		for _, c := range req.Comments {
			a.notes = append(a.notes, changeset.Note{
				ID:        c.ID,
				FilePath:  c.FilePath,
				Side:      c.Side,
				Line:      c.Line,
				Hunk:      c.Hunk,
				Summary:   c.Summary,
				Rationale: c.Rationale,
				Markup:    c.Markup,
				Author:    c.Author,
				Kind:      "agent",
			})
		}
		if req.Reveal && len(req.Comments) > 0 {
			a.opts.AgentNotes = true
		}
		a.statusMsg = fmt.Sprintf("applied %d note(s)", len(req.Comments))

	case "comment-rm":
		out := a.notes[:0]
		for _, n := range a.notes {
			if n.ID == req.CommentID {
				continue
			}
			out = append(out, n)
		}
		a.notes = out

	case "comment-clear":
		includeUser := req.IncludeUser || req.All
		var kept []changeset.Note
		for _, n := range a.notes {
			matchFile := req.FilePath == "" || n.FilePath == req.FilePath
			matchKind := includeUser || n.Kind != "user"
			if matchFile && matchKind {
				continue
			}
			kept = append(kept, n)
		}
		a.notes = kept

	case "highlight-add":
		a.highlights = append(a.highlights, session.Highlight{
			FilePath: req.FilePath,
			Side:     req.Side,
			Line:     req.Line,
			Start:    req.Start,
			End:      req.End,
			Tone:     req.Tone,
		})
		if req.Reveal && req.FilePath != "" {
			if idx, ok := a.pathIndex[req.FilePath]; ok {
				a.scrollY = a.streamCommitHeaderHeight() + a.layout.offsets[idx]
				a.syncSidebarToActive()
			}
		}

	case "highlight-clear":
		var kept []session.Highlight
		for _, hl := range a.highlights {
			if req.FilePath == "" || hl.FilePath == req.FilePath {
				continue
			}
			kept = append(kept, hl)
		}
		a.highlights = kept
	}
}

func parseSessionReloadOptions(base changeset.Options, sourcePath string, args []string) changeset.Options {
	next := base
	if sourcePath != "" {
		next.RepoDir = sourcePath
	}
	if len(args) == 0 {
		return next
	}
	next.Staged = false
	next.Target = ""
	next.From = ""
	next.To = ""
	cmd := args[0]
	rest := args[1:]

	var flagPart, pathspecs []string
	for i, a := range rest {
		if a == "--" {
			flagPart = rest[:i]
			pathspecs = rest[i+1:]
			break
		}
	}
	if flagPart == nil {
		flagPart = rest
	}
	next.Pathspecs = append([]string(nil), pathspecs...)

	var pos []string
	filesMode := false
	for i := 0; i < len(flagPart); i++ {
		f := flagPart[i]
		switch {
		case f == "--staged" || f == "--cached":
			next.Staged = true
		case f == "--exclude-untracked":
			next.ExcludeUntracked = true
		case f == "--no-exclude-untracked":
			next.ExcludeUntracked = false
		case f == "--wrap":
			next.Wrap = true
		case f == "--no-wrap":
			next.Wrap = false
		case f == "--files":
			filesMode = true
		case f == "--mode" && i+1 < len(flagPart):
			i++
			next.Mode = parseReloadMode(flagPart[i])
		case strings.HasPrefix(f, "--mode="):
			next.Mode = parseReloadMode(strings.TrimPrefix(f, "--mode="))
		case !strings.HasPrefix(f, "-"):
			pos = append(pos, f)
		}
	}

	switch cmd {
	case "diff":
		next.Staged = next.Staged && !filesMode
		if filesMode && len(pos) >= 2 {
			next.Source = changeset.SourceFiles
			next.From = pos[0]
			next.To = pos[1]
			next.Label = filepath.Base(pos[0]) + " ↔ " + filepath.Base(pos[1])
		} else if len(pos) >= 2 {
			next.Source = changeset.SourceRange
			next.From = pos[0]
			next.To = pos[1]
			next.Label = pos[0] + " → " + pos[1]
		} else if len(pos) == 1 {
			next.Source = changeset.SourceRef
			next.Target = pos[0]
			next.Label = pos[0]
		} else if next.Staged {
			next.Source = changeset.SourceStaged
			next.Label = "staged"
		} else {
			next.Source = changeset.SourceWorkingTree
			next.Label = "working tree"
		}
	case "show":
		next.Source = changeset.SourceShow
		next.Target = "HEAD"
		if len(pos) > 0 {
			next.Target = pos[0]
		}
		next.Label = "show " + next.Target
	}
	return next
}

func parseReloadMode(s string) changeset.DiffMode {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "split":
		return changeset.ModeSplit
	case "unified", "stack":
		return changeset.ModeUnified
	case "smart":
		return changeset.ModeSmart
	default:
		return changeset.ModeAuto
	}
}

func (a *App) applySessionReload(ctx context.Context, req session.Request) {
	args := req.ReloadArgs
	if len(args) == 0 {
		a.reloadActiveView(ctx)
		return
	}
	a.stopMomentum()
	a.currentLine = 0
	next := parseSessionReloadOptions(a.opts, req.SourcePath, args)
	a.opts = next
	a.generation++
	a.mu.Lock()
	a.workGen = a.generation
	a.workOpts = next
	a.workQueue = nil
	clear(a.inFlight)
	clear(a.dirtyInFlight)
	a.mu.Unlock()
	a.commitMeta = nil
	a.commitHash = ""
	a.commitShort = ""
	if next.Source == changeset.SourceShow {
		if meta, err := git.LoadCommitMeta(ctx, next.RepoDir, next.Target); err == nil {
			a.commitMeta = &meta
			a.commitHash = meta.Hash
			a.commitShort = meta.Short
		}
	}
	screen := a.screen
	gen := a.generation
	a.wg.Add(1)
	go func() {
		defer a.wg.Done()
		entries, err := git.LoadIndex(ctx, next)
		if ctx.Err() != nil || screen == nil {
			return
		}
		_ = screen.PostEvent(&indexRefreshedEvent{
			when:    time.Now(),
			gen:     gen,
			entries: entries,
			err:     err,
		})
	}()
	a.statusMsg = "reloaded via session"
}
