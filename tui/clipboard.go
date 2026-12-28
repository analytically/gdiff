package tui

import (
	"context"
	"encoding/base64"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"github.com/analytically/gdiff/core/changeset"
	"github.com/analytically/gdiff/vcs/git"
	"github.com/analytically/gdiff/vcs/reviewlog"
)

var clipboardCopyFn = defaultCopyToClipboard

func copyToClipboard(text string) string {
	return clipboardCopyFn(text)
}

// defaultCopyToClipboard tries native clipboard tools (Wayland, X11, macOS) with a bounded timeout
// and falls back to OSC 52 via /dev/tty so non-TTY stdout is never corrupted.
func defaultCopyToClipboard(text string) string {
	candidates := [][]string{
		{"wl-copy"},
		{"xclip", "-selection", "clipboard"},
		{"xsel", "--clipboard", "--input"},
		{"pbcopy"},
	}
	if runtime.GOOS == "darwin" {
		// X11 tools succeed under XQuartz without touching the macOS clipboard.
		candidates = [][]string{{"pbcopy"}}
	}
	for _, argv := range candidates {
		path, err := exec.LookPath(argv[0])
		if err != nil {
			continue
		}
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		cmd := exec.CommandContext(ctx, path, argv[1:]...)
		cmd.Stdin = strings.NewReader(text)
		err = cmd.Run()
		cancel()
		if err == nil {
			return argv[0]
		}
	}
	// OSC 52 fallback for remote/SSH/modern terminals.
	enc := base64.StdEncoding.EncodeToString([]byte(text))
	if tty, err := os.OpenFile("/dev/tty", os.O_WRONLY, 0); err == nil {
		_, _ = tty.WriteString("\x1b]52;c;" + enc + "\x07")
		_ = tty.Close()
		return "OSC 52"
	}
	return "unavailable"
}

func (a *App) copyCommitHash() {
	_ = copyToClipboard(a.commitHash)
	label := a.commitShort
	if label == "" {
		label = a.commitHash
	}
	a.statusMsg = "copied " + label
}

func (a *App) copyCommitForAgent(ctx context.Context) {
	if ctx == nil {
		ctx = context.Background()
	}
	ref := a.opts.Target
	if a.opts.Source != changeset.SourceShow {
		if a.commitHash != "" {
			ref = a.commitHash
		} else {
			ref = "HEAD"
		}
	}
	pack, meta, err := git.BuildAgentReviewPack(ctx, a.opts.RepoDir, ref, a.notes, a.opts.Pathspecs, a.cov)
	if err != nil {
		a.statusMsg = "review-pack error: " + err.Error()
		return
	}
	roundNote := ""
	if a.reviews != nil {
		var noteSummaries []string
		for _, n := range a.notes {
			noteSummaries = append(noteSummaries, n.Summary)
		}
		uncovered := a.uncoveredAddedCount()
		branch := reviewlog.CurrentBranch(ctx, a.opts.RepoDir)
		prev := a.reviews.EntryFor(meta.Subject, meta.Body, meta.Hash)
		round := a.reviews.RecordSent(meta.Hash, meta.Short, meta.Subject, meta.Body, branch, noteSummaries, uncovered)
		_ = a.reviews.Save()
		if prev != nil && len(prev.Rounds) > 1 {
			pack = fmtPreviousRounds(prev.Rounds[:len(prev.Rounds)-1]) + "\n" + pack
		}
		roundNote = "round " + itoa(round.Number) + " · "
	}
	_ = copyToClipboard(pack)
	a.statusMsg = roundNote + "copied commit " + meta.Short + " for agent"
}

func (a *App) uncoveredAddedCount() int {
	if a.cov == nil {
		return 0
	}
	c, tot := a.totalDiffCoverage()
	if tot <= c {
		return 0
	}
	return tot - c
}

func fmtPreviousRounds(rounds []reviewlog.Round) string {
	var b strings.Builder
	b.WriteString("## Previous review rounds\n\n")
	for _, r := range rounds {
		b.WriteString("- Round ")
		b.WriteString(itoa(r.Number))
		b.WriteString(" (")
		b.WriteString(r.Short)
		b.WriteString(", ")
		b.WriteString(r.Action)
		b.WriteString(" at ")
		b.WriteString(r.SentAt.Format("2006-01-02 15:04Z"))
		b.WriteString(")")
		if len(r.Notes) > 0 {
			b.WriteString(": ")
			b.WriteString(strings.Join(r.Notes, "; "))
		}
		b.WriteByte('\n')
	}
	return b.String()
}
