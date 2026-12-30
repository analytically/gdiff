package tui

import (
	"strings"
	"time"

	"github.com/analytically/gdiff/core/changeset"
	"github.com/analytically/gdiff/core/config"
	"github.com/analytically/gdiff/vcs/git"
	"github.com/gdamore/tcell/v2"
	"github.com/rivo/uniseg"
)

const blameColWidth = 16 // "<author:10> <age:4> "

type blameLoadedEvent struct {
	when     time.Time
	gen      uint64
	idx      int
	blame    map[int]changeset.BlameLine
	oldBlame map[int]changeset.BlameLine
	err      error
}

func (e *blameLoadedEvent) When() time.Time { return e.when }

func (a *App) toggleBlame() {
	a.opts.Blame = !a.opts.Blame
	a.savePref(func(p *config.Preferences) { p.Blame = ptrBool(a.opts.Blame) })
	if a.opts.Blame {
		a.statusMsg = "blame gutter: on"
		a.enqueueBlameVisible()
	} else {
		a.statusMsg = "blame gutter: off"
	}
}

func (a *App) blameWidth(paneW int) int {
	if !a.opts.Blame || paneW < 80 {
		return 0
	}
	return blameColWidth
}

func blameRevsForOpts(opts changeset.Options) (oldRev string, newRev string, hasOld bool, hasNew bool) {
	switch opts.Source {
	case changeset.SourcePatch, changeset.SourceFiles:
		return "", "", false, false
	case changeset.SourceShow:
		target := opts.Target
		if target == "" {
			target = "HEAD"
		}
		return target + "^", target, true, true
	case changeset.SourceRange:
		from, to := opts.From, opts.To
		if to == "" {
			to = "HEAD"
		}
		return from, to, from != "", true
	case changeset.SourceRef:
		target := opts.Target
		if target == "" {
			target = "HEAD"
		}
		return target, "", true, true
	case changeset.SourceStash:
		target := opts.Target
		if target == "" {
			target = "stash@{0}"
		}
		return target + "^1", target, true, true
	default:
		if opts.Source == changeset.SourceStaged || opts.Staged {
			target := opts.Target
			if target == "" {
				target = "HEAD"
			}
			return target, git.BlameIndex, true, true
		}
		return git.BlameIndex, "", true, true
	}
}

func (a *App) enqueueBlameVisible() {
	if !a.opts.Blame || a.opts.RepoDir == "" || a.runCtx == nil || a.screen == nil || len(a.slots) == 0 {
		return
	}
	oldRev, newRev, hasOld, hasNew := blameRevsForOpts(a.opts)
	if !hasOld && !hasNew {
		return
	}
	rng := a.visibleFileRange(1)
	for i := rng.start; i <= rng.end && i < len(a.slots); i++ {
		slot := &a.slots[i]
		if (slot.blame != nil || slot.oldBlame != nil) || slot.blameLoading || slot.diff == nil || slot.diff.Binary {
			continue
		}
		if slot.entry.Status == changeset.StatusUntracked {
			continue
		}
		if slot.entry.Status == changeset.StatusAdded && newRev == "" && a.opts.Source == changeset.SourceWorkingTree {
			continue
		}
		slot.blameLoading = true
		gen := a.generation
		entry := slot.entry
		idx := i
		ctx := a.runCtx
		screen := a.screen
		repo := a.opts.RepoDir
		sem := a.bgSem
		a.wg.Add(1)
		go func() {
			defer a.wg.Done()
			if sem != nil {
				select {
				case sem <- struct{}{}:
					defer func() { <-sem }()
				case <-ctx.Done():
					return
				}
			}
			var newMap, oldMap map[int]changeset.BlameLine
			var firstErr error
			if hasNew && entry.Status != changeset.StatusDeleted {
				b, err := git.LoadFileBlameAt(ctx, repo, newRev, entry.Path)
				if err != nil {
					firstErr = err
				} else {
					newMap = b
				}
			}
			if hasOld && entry.Status != changeset.StatusAdded && entry.Status != changeset.StatusUntracked {
				oldPath := entry.Path
				if entry.OldPath != "" {
					oldPath = entry.OldPath
				}
				if b, err := git.LoadFileBlameAt(ctx, repo, oldRev, oldPath); err == nil {
					oldMap = b
				} else if firstErr == nil {
					firstErr = err
				}
			}
			if ctx.Err() != nil {
				return
			}
			_ = screen.PostEvent(&blameLoadedEvent{
				when:     time.Now(),
				gen:      gen,
				idx:      idx,
				blame:    newMap,
				oldBlame: oldMap,
				err:      firstErr,
			})
		}()
	}
}

func (a *App) blameAuthorColor(hash string) tcell.Color {
	if hash == "" {
		return a.theme.Muted
	}
	// Deterministic subtle tint per commit hash so contiguous commits group visually.
	h := hash[0]
	switch h & 3 {
	case 0:
		return a.theme.HunkFG
	case 1:
		return a.theme.RenFG
	case 2:
		return a.theme.ModFG
	default:
		return a.theme.Muted
	}
}

func truncateBlameAuthor(s string, maxCols int) string {
	if maxCols <= 0 || s == "" {
		return ""
	}
	if uniseg.StringWidth(s) <= maxCols {
		return s
	}
	g := uniseg.NewGraphemes(s)
	cols := 0
	end := 0
	for g.Next() {
		w := g.Width()
		if cols+w > maxCols {
			break
		}
		cols += w
		_, to := g.Positions()
		end = to
	}
	return s[:end]
}

func (a *App) drawBlameCell(x, y, maxX int, slot *fileSlot, ln changeset.DiffLine, baseSt tcell.Style) int {
	if maxX <= x {
		return x
	}
	var b changeset.BlameLine
	var ok bool
	if slot != nil {
		if ln.Kind == changeset.LineDelete {
			if slot.oldBlame != nil && ln.OldNum > 0 {
				b, ok = slot.oldBlame[ln.OldNum]
			}
		} else if slot.blame != nil && ln.NewNum > 0 {
			b, ok = slot.blame[ln.NewNum]
		}
	}
	fillRow(a.screen, x, y, blameColWidth, baseSt)
	if !ok {
		if slot != nil && slot.blameLoading {
			drawText(a.screen, x, y, maxX, "…", baseSt.Foreground(a.theme.Muted))
		}
		return x + blameColWidth
	}
	authSt := baseSt.Foreground(a.blameAuthorColor(b.Hash))
	author := truncateBlameAuthor(b.Author, 10)
	drawText(a.screen, x, y, x+10, author, authSt)
	if b.Author != "" {
		a.blameHits = append(a.blameHits, blameHit{
			y:      y,
			startX: x,
			endX:   x + 10,
			author: b.Author,
		})
	}
	age := b.Age
	if b.Time > 0 && b.Author != "uncommitted" {
		age = git.CompactAge(a.currentNow().Unix() - b.Time)
	} else if strings.EqualFold(age, "now") || (len(age) >= 2 && age[len(age)-1] == 's' && age[0] >= '0' && age[0] <= '9') {
		age = "Now"
	}
	if age != "" {
		ageSt := baseSt.Foreground(a.theme.Muted)
		ax := x + 15 - len(age)
		if ax < x+11 {
			ax = x + 11
		}
		drawText(a.screen, ax, y, x+15, age, ageSt)
	}
	a.screen.SetContent(x+15, y, '│', nil, baseSt.Foreground(a.theme.Border))
	return x + blameColWidth
}
