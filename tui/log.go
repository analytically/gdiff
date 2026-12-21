package tui

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/analytically/gdiff/core/changeset"
	"github.com/analytically/gdiff/core/theme"
	"github.com/analytically/gdiff/vcs"
	"github.com/analytically/gdiff/vcs/git"
	"github.com/analytically/gdiff/vcs/reviewlog"
	"github.com/gdamore/tcell/v2"
)

// RunLog launches the interactive commit history browser (`gdiff log`).
func RunLog(ctx context.Context, commits []vcs.CommitEntry, opts changeset.Options) error {
	return RunLogWithLoader(ctx, commits, opts, nil)
}

// RunLogWithLoader launches the interactive commit history browser with live reload support (`r` / `Ctrl-R` / `F5`).
func RunLogWithLoader(ctx context.Context, commits []vcs.CommitEntry, opts changeset.Options, reloadFn func(context.Context) ([]vcs.CommitEntry, error)) error {
	screen, err := tcell.NewScreen()
	if err != nil {
		return err
	}
	if err := screen.Init(); err != nil {
		return err
	}
	defer screen.Fini()

	th := theme.Resolve(opts.Theme)
	reviews, _ := reviewlog.Open(ctx, opts.RepoDir)
	branch := reviewlog.CurrentBranch(ctx, opts.RepoDir)
	branchRounds := 0
	if reviews != nil {
		branchRounds = reviews.BranchCount(branch)
	}
	cursor := 0
	scroll := 0
	filter := ""
	filtering := false

	filteredCommits := func() []vcs.CommitEntry {
		q := strings.ToLower(strings.TrimSpace(filter))
		if q == "" {
			return commits
		}
		out := make([]vcs.CommitEntry, 0, len(commits))
		for _, c := range commits {
			if strings.Contains(strings.ToLower(c.Hash), q) ||
				strings.Contains(strings.ToLower(c.Short), q) ||
				strings.Contains(strings.ToLower(c.Subject), q) ||
				strings.Contains(strings.ToLower(c.Author), q) ||
				strings.Contains(strings.ToLower(c.Refs), q) ||
				strings.Contains(strings.ToLower(c.Body), q) {
				out = append(out, c)
			}
		}
		return out
	}

	render := func() {
		vis := filteredCommits()
		if cursor >= len(vis) {
			cursor = max(0, len(vis)-1)
		}
		w, h := screen.Size()
		bg := tcell.StyleDefault.Background(th.BG).Foreground(th.FG)
		screen.Fill(' ', bg)
		hdr := tcell.StyleDefault.Background(th.HeaderBG).Foreground(th.HeaderFG)
		fillRow(screen, 0, 0, w, hdr)
		cx := drawText(screen, 1, 0, w, " gdiff log ", tcell.StyleDefault.Background(th.Accent).Foreground(th.HeaderBG).Bold(true))
		summary := fmt.Sprintf("%d commits", len(commits))
		if strings.TrimSpace(filter) != "" {
			summary = fmt.Sprintf("%d/%d commits (filter: %s)", len(vis), len(commits), strings.TrimSpace(filter))
		}
		if branch != "" && branchRounds > 0 {
			summary += fmt.Sprintf("  ·  branch %s: %d review round(s)", branch, branchRounds)
		}
		drawText(screen, cx+1, 0, w-1, summary, hdr.Bold(true))

		bodyH := h - 2
		if cursor < scroll {
			scroll = cursor
		}
		if cursor >= scroll+bodyH {
			scroll = cursor - bodyH + 1
		}
		for r := 0; r < bodyH; r++ {
			idx := scroll + r
			if idx >= len(vis) {
				break
			}
			c := vis[idx]
			st := bg
			if idx == cursor {
				st = tcell.StyleDefault.Background(th.SidebarSel).Foreground(th.FG).Bold(true)
				fillRow(screen, 0, 1+r, w, st)
			}
			cx := drawText(screen, 1, 1+r, w, "● ", st.Foreground(th.Accent))
			cx = drawText(screen, cx, 1+r, w, c.Short+" ", st.Foreground(th.ModFG))
			if c.Refs != "" {
				cx = drawText(screen, cx, 1+r, w, "("+c.Refs+") ", st.Foreground(th.RenFG))
			}
			if reviews != nil {
				if badge := reviews.FormatBadge(c.Subject, c.Body, c.Hash); badge != "" {
					cx = drawText(screen, cx, 1+r, w, "["+badge+"] ", st.Foreground(th.WarnFG).Bold(true))
				}
			}
			now := time.Now()
			dateStr := c.Date
			if c.Timestamp > 0 {
				dateStr = formatRelativeSeconds(now.Unix() - c.Timestamp)
			} else if t, ok := parseCommitDateString(c.Date); ok {
				dateStr = formatRelativeSeconds(now.Unix() - t.Unix())
			} else if compact := compactRelativeDate(c.Date); compact != "" {
				dateStr = compact
			}
			meta := "  " + c.Author + "  " + dateStr
			drawText(screen, cx, 1+r, w-len(meta)-1, c.Subject, st)
			if len(meta) < w-cx-4 {
				drawText(screen, w-len(meta)-1, 1+r, w-1, meta, st.Foreground(th.Muted))
			}
		}

		fst := tcell.StyleDefault.Background(th.FooterBG).Foreground(th.FooterFG)
		fillRow(screen, 0, h-1, w, fst)
		if filtering {
			fx := drawText(screen, 1, h-1, w-1, "filter: ", fst.Foreground(th.Accent).Bold(true))
			fx = drawText(screen, fx, h-1, w-1, filter, fst.Foreground(th.FG))
			if fx < w-1 {
				screen.SetContent(fx, h-1, '█', nil, fst.Foreground(th.Accent))
			}
		} else {
			drawText(screen, 1, h-1, w-1, "j/k move  Enter view commit  f// filter  r reload  q quit", fst)
		}
		screen.Show()
	}

	reloadCommits := func() {
		if reloadFn == nil {
			return
		}
		prevHash := ""
		if cursor >= 0 && cursor < len(commits) {
			prevHash = commits[cursor].Hash
		}
		prevCursor := cursor
		prevScroll := scroll
		if fresh, err := reloadFn(ctx); err == nil {
			commits = fresh
			if len(commits) == 0 {
				cursor = 0
				scroll = 0
			} else {
				found := -1
				if prevHash != "" {
					for i := range commits {
						if commits[i].Hash == prevHash {
							found = i
							break
						}
					}
				}
				if found >= 0 {
					delta := found - prevCursor
					cursor = found
					scroll = max(0, prevScroll+delta)
				} else {
					cursor = min(max(0, prevCursor), len(commits)-1)
					scroll = max(0, prevScroll)
				}
			}
		}
		if st, err := reviewlog.Open(ctx, opts.RepoDir); err == nil {
			reviews = st
			branch = reviewlog.CurrentBranch(ctx, opts.RepoDir)
			branchRounds = reviews.BranchCount(branch)
		}
	}

	done := make(chan struct{})
	defer close(done)
	go func() {
		t := time.NewTicker(5 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				_ = screen.PostEvent(tcell.NewEventInterrupt(nil))
				return
			case <-done:
				return
			case now := <-t.C:
				_ = screen.PostEvent(&ageTickEvent{when: now})
			}
		}
	}()

	render()
	for {
		if ctx.Err() != nil {
			return nil
		}
		ev := screen.PollEvent()
		if ev == nil {
			return nil
		}
		switch e := ev.(type) {
		case *tcell.EventInterrupt:
			return nil
		case *tcell.EventResize:
			screen.Sync()
		case *tcell.EventKey:
			if filtering {
				switch e.Key() {
				case tcell.KeyCtrlC:
					return nil
				case tcell.KeyEscape:
					filter = ""
					filtering = false
					cursor = 0
					scroll = 0
				case tcell.KeyCtrlU:
					filter = ""
					cursor = 0
					scroll = 0
				case tcell.KeyEnter:
					filtering = false
					q := strings.TrimSpace(filter)
					if len(filteredCommits()) == 0 && isHexCommitQuery(q) && len(q) >= 7 && opts.RepoDir != "" {
						if meta, err := git.LoadCommitMeta(ctx, opts.RepoDir, q); err == nil {
							commits = append(commits, vcs.CommitEntry{
								Hash:      meta.Hash,
								Short:     meta.Short,
								Refs:      meta.Refs,
								Author:    meta.Author,
								Date:      meta.Date,
								Timestamp: meta.Timestamp,
								Subject:   meta.Subject,
								Body:      meta.Body,
							})
							cursor = 0
							scroll = 0
						}
					}
				case tcell.KeyBackspace, tcell.KeyBackspace2:
					if len(filter) > 0 {
						r := []rune(filter)
						filter = string(r[:len(r)-1])
						cursor = 0
						scroll = 0
					}
				case tcell.KeyUp:
					if cursor > 0 {
						cursor--
					}
				case tcell.KeyDown:
					if vis := filteredCommits(); cursor < len(vis)-1 {
						cursor++
					}
				case tcell.KeyRune:
					filter += string(e.Rune())
					cursor = 0
					scroll = 0
				}
				render()
				continue
			}
			vis := filteredCommits()
			switch e.Key() {
			case tcell.KeyCtrlC:
				return nil
			case tcell.KeyEscape:
				if filter != "" {
					filter = ""
					cursor = 0
					scroll = 0
				}
			case tcell.KeyCtrlR, tcell.KeyF5:
				reloadCommits()
			case tcell.KeyUp:
				if cursor > 0 {
					cursor--
				}
			case tcell.KeyDown:
				if cursor < len(vis)-1 {
					cursor++
				}
			case tcell.KeyPgUp:
				cursor = max(0, cursor-10)
			case tcell.KeyPgDn:
				if len(vis) > 0 {
					cursor = min(len(vis)-1, cursor+10)
				}
			case tcell.KeyHome:
				cursor = 0
			case tcell.KeyEnd:
				if len(vis) > 0 {
					cursor = len(vis) - 1
				}
			case tcell.KeyEnter:
				if cursor >= 0 && cursor < len(vis) {
					c := vis[cursor]
					screen.Fini()
					showOpts := opts
					showOpts.Source = changeset.SourceShow
					showOpts.Target = c.Hash
					showOpts.Label = "show " + c.Short
					return New(showOpts).Run(ctx)
				}
			case tcell.KeyRune:
				switch e.Rune() {
				case 'q':
					return nil
				case 'f', '/':
					filtering = true
				case 'j':
					if cursor < len(vis)-1 {
						cursor++
					}
				case 'k':
					if cursor > 0 {
						cursor--
					}
				case 'g':
					cursor = 0
				case 'G':
					cursor = max(0, len(vis)-1)
				case 'r':
					reloadCommits()
				}
			}
		}
		render()
	}
}
