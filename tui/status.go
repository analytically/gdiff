package tui

import (
	"context"
	"fmt"

	"github.com/analytically/gdiff/core/changeset"
	"github.com/analytically/gdiff/core/theme"
	"github.com/analytically/gdiff/vcs"
	"github.com/gdamore/tcell/v2"
)

func statusPathDiffOptions(opts changeset.Options, repoRoot string, p vcs.StatusPath) changeset.Options {
	diffOpts := opts
	diffOpts.RepoDir = repoRoot
	diffOpts.Pathspecs = []string{p.Path}
	diffOpts.Label = p.Path
	hasStaged := p.Index != "" && p.Index != "unchanged" && p.Index != "untracked"
	hasWorktree := p.Worktree != "" && p.Worktree != "unchanged"
	switch {
	case hasStaged && !hasWorktree:
		diffOpts.Source = changeset.SourceStaged
		diffOpts.Staged = true
	case hasStaged && hasWorktree:
		diffOpts.Source = changeset.SourceRef
		diffOpts.Target = "HEAD"
		diffOpts.Staged = false
	default:
		diffOpts.Source = changeset.SourceWorkingTree
		diffOpts.Staged = false
	}
	return diffOpts
}

// RunStatus launches the interactive workspace & worktrees browser (`gdiff status`).
func RunStatus(ctx context.Context, snap vcs.StatusSnapshot, opts changeset.Options) error {
	screen, err := tcell.NewScreen()
	if err != nil {
		return err
	}
	if err := screen.Init(); err != nil {
		return err
	}
	defer screen.Fini()

	th := theme.Resolve(opts.Theme)
	cursor := 0
	scroll := 0

	render := func() {
		w, h := screen.Size()
		bg := tcell.StyleDefault.Background(th.BG).Foreground(th.FG)
		screen.Fill(' ', bg)
		hdr := tcell.StyleDefault.Background(th.HeaderBG).Foreground(th.HeaderFG)
		fillRow(screen, 0, 0, w, hdr)
		cx := drawText(screen, 1, 0, w, " gdiff status ", tcell.StyleDefault.Background(th.Accent).Foreground(th.HeaderBG).Bold(true))
		drawText(screen, cx+1, 0, w-1, fmt.Sprintf("%s  (%d changed)", snap.Branch, snap.ChangedPathCount), hdr.Bold(true))

		bodyH := h - 2
		if cursor < scroll {
			scroll = cursor
		}
		if cursor >= scroll+bodyH {
			scroll = cursor - bodyH + 1
		}
		row := 1
		if len(snap.Paths) == 0 {
			drawText(screen, 2, row, w-1, "Clean working tree.", bg.Foreground(th.AddFG))
			row += 2
		} else {
			for i := scroll; i < len(snap.Paths) && row < h-1; i++ {
				p := snap.Paths[i]
				st := bg
				if i == cursor {
					st = tcell.StyleDefault.Background(th.SidebarSel).Foreground(th.FG).Bold(true)
					fillRow(screen, 0, row, w, st)
				}
				line := fmt.Sprintf("  %-10s %-10s %s", p.Index, p.Worktree, p.Path)
				drawText(screen, 0, row, w-1, line, st)
				row++
			}
			row++
		}
		if row < h-1 {
			drawText(screen, 1, row, w-1, "Other worktrees", bg.Foreground(th.Accent).Bold(true))
			row++
			for _, wt := range snap.Siblings.Worktrees {
				if wt.Current || row >= h-1 {
					continue
				}
				drawText(screen, 2, row, w-1, fmt.Sprintf("%s  [%s]", wt.Path, wt.Branch), bg.Foreground(th.Muted))
				row++
			}
		}

		fst := tcell.StyleDefault.Background(th.FooterBG).Foreground(th.FooterFG)
		fillRow(screen, 0, h-1, w, fst)
		drawText(screen, 1, h-1, w-1, "j/k move  Enter open diff  r refresh  q quit", fst)
		screen.Show()
	}

	done := make(chan struct{})
	defer close(done)
	go func() {
		select {
		case <-ctx.Done():
			_ = screen.PostEvent(tcell.NewEventInterrupt(nil))
		case <-done:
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
			switch e.Key() {
			case tcell.KeyCtrlC:
				return nil
			case tcell.KeyUp:
				if cursor > 0 {
					cursor--
				}
			case tcell.KeyDown:
				if cursor < len(snap.Paths)-1 {
					cursor++
				}
			case tcell.KeyPgUp:
				cursor = max(0, cursor-10)
			case tcell.KeyPgDn:
				if len(snap.Paths) > 0 {
					cursor = min(len(snap.Paths)-1, cursor+10)
				}
			case tcell.KeyHome:
				cursor = 0
			case tcell.KeyEnd:
				if len(snap.Paths) > 0 {
					cursor = len(snap.Paths) - 1
				}
			case tcell.KeyEnter:
				if cursor >= 0 && cursor < len(snap.Paths) {
					screen.Fini()
					diffOpts := statusPathDiffOptions(opts, snap.RepoRoot, snap.Paths[cursor])
					return New(diffOpts).Run(ctx)
				}
			case tcell.KeyRune:
				switch e.Rune() {
				case 'q':
					return nil
				case 'g':
					cursor = 0
				case 'G':
					if len(snap.Paths) > 0 {
						cursor = len(snap.Paths) - 1
					}
				case 'j':
					if cursor < len(snap.Paths)-1 {
						cursor++
					}
				case 'k':
					if cursor > 0 {
						cursor--
					}
				case 'r':
					if fresh, err := vcs.CollectStatus(ctx, snap.RepoRoot, ""); err == nil {
						snap = fresh
						if cursor >= len(snap.Paths) {
							cursor = max(0, len(snap.Paths)-1)
						}
					}
				}
			}
		}
		render()
	}
}
