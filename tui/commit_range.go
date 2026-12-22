package tui

import (
	"fmt"
	"os/exec"
	"strings"
	"time"

	"github.com/analytically/gdiff/agent/agents"
	"github.com/analytically/gdiff/vcs/watch"
)

type agentRebaseEvent struct {
	when     time.Time
	lo       int
	hi       int
	oldest   string
	prevHead string
	msg      string
	err      error
}

func (e *agentRebaseEvent) When() time.Time { return e.when }

func (a *App) rebaseRangeWithAgent(lo, hi int) {
	if hi <= lo || !a.commitRangeAllLocal(lo, hi) {
		a.statusMsg = "cannot rewrite pushed commits"
		return
	}
	if lo != 0 {
		a.statusMsg = "select range through HEAD to rebase with agent"
		return
	}
	if a.opts.RepoDir == "" || a.runCtx == nil || a.screen == nil {
		a.statusMsg = "cannot run agent rebase"
		return
	}
	stOut, err := exec.Command("git", "-C", a.opts.RepoDir, "status", "--porcelain").Output()
	if err != nil {
		a.statusMsg = "git status failed: " + err.Error()
		return
	}
	if strings.TrimSpace(string(stOut)) != "" {
		a.statusMsg = "working tree not clean — commit or stash first"
		return
	}
	sessions := agents.Discover(a.runCtx, a.opts.RepoDir)
	var target agents.Session
	found := false
	defName, _ := defaultOmarchyAgentAndModel()
	for _, s := range sessions {
		if s.SameRepo && s.Provider == agents.ProviderAGY {
			target = s
			found = true
			break
		}
	}
	if !found && defName != "" {
		for _, s := range sessions {
			if strings.EqualFold(string(s.Provider), defName) && s.Provider == agents.ProviderAGY {
				target = s
				found = true
				break
			}
		}
	}
	if !found {
		for _, s := range sessions {
			if s.Provider == agents.ProviderAGY {
				target = s
				found = true
				break
			}
		}
	}
	if !found {
		a.statusMsg = "no agy session found for auto-rebase"
		return
	}

	oldest := a.commits[hi].Hash
	prevHead := a.commits[0].Hash
	var subjects strings.Builder
	for i := hi; i >= lo; i-- {
		c := a.commits[i]
		subjects.WriteString("- ")
		subjects.WriteString(c.Short)
		subjects.WriteString(" ")
		subjects.WriteString(c.Subject)
		subjects.WriteByte('\n')
		if b := strings.TrimSpace(c.Body); b != "" {
			subjects.WriteString("  ")
			subjects.WriteString(strings.ReplaceAll(b, "\n", "\n  "))
			subjects.WriteByte('\n')
		}
	}
	statOut, _ := exec.Command("git", "-C", a.opts.RepoDir, "diff", "--stat", oldest+"^.."+prevHead).Output()
	prompt := fmt.Sprintf("Draft ONE clean Conventional Commit message (concise imperative subject line, blank line, brief body summarizing what changed and why) that squashes these %d commits. Reply with ONLY the raw commit message — no markdown fences, no commentary.\n\nCommits:\n%s\nDiff stat:\n%s", hi-lo+1, subjects.String(), strings.TrimSpace(string(statOut)))
	a.statusMsg = fmt.Sprintf("drafting commit message for %d commits via agy…", hi-lo+1)
	runCtx := a.runCtx
	screen := a.screen
	a.wg.Add(1)
	go func() {
		defer a.wg.Done()
		out, sendErr := agents.SendCapturing(runCtx, target, prompt, agents.SendOptions{Effort: "medium"})
		_ = screen.PostEvent(&agentRebaseEvent{
			when:     time.Now(),
			lo:       lo,
			hi:       hi,
			oldest:   oldest,
			prevHead: prevHead,
			msg:      strings.TrimSpace(out),
			err:      sendErr,
		})
	}()
}

func (a *App) applyAgentRebase(e *agentRebaseEvent) {
	if e.err != nil {
		a.statusMsg = "agent rebase draft failed: " + e.err.Error()
		return
	}
	msg := strings.TrimSpace(strings.Trim(e.msg, "`"))
	if msg == "" {
		a.statusMsg = "agent returned empty commit message"
		return
	}
	// Perform the deterministic soft-reset + commit with prevHead rollback safety.
	if out, err := exec.Command("git", "-C", a.opts.RepoDir, "reset", "--soft", e.oldest+"^").CombinedOutput(); err != nil {
		a.statusMsg = "reset failed: " + strings.TrimSpace(string(out))
		return
	}
	if out, err := exec.Command("git", "-C", a.opts.RepoDir, "commit", "-m", msg).CombinedOutput(); err != nil {
		_ = exec.Command("git", "-C", a.opts.RepoDir, "reset", "--soft", e.prevHead).Run()
		a.statusMsg = "commit failed: " + strings.TrimSpace(string(out))
		return
	}
	a.lastRewriteHead = e.prevHead
	a.clearCommitRange()
	a.commitsCursor = 0
	a.statusMsg = fmt.Sprintf("rebased %d commits via agy (prev HEAD %s)", e.hi-e.lo+1, shortIDStr(e.prevHead))
	if a.runCtx != nil {
		a.onWatchEvent(a.runCtx, watch.Event{FullRefresh: true})
	}
}

func (a *App) selectedCommitRange() (lo, hi int) {
	if len(a.commits) == 0 {
		return 0, 0
	}
	cur := a.commitsCursor
	if cur < 0 {
		cur = 0
	}
	if cur >= len(a.commits) {
		cur = len(a.commits) - 1
	}
	if a.commitsRangeAnchor < 0 || a.commitsRangeAnchor >= len(a.commits) {
		return cur, cur
	}
	anc := a.commitsRangeAnchor
	if anc < cur {
		return anc, cur
	}
	return cur, anc
}

func (a *App) clearCommitRange() {
	a.commitsRangeAnchor = -1
}

func (a *App) commitRangeAllLocal(lo, hi int) bool {
	if lo < 0 || hi >= len(a.commits) || hi < lo {
		return false
	}
	for i := lo; i <= hi; i++ {
		if !a.commits[i].LocalOnly {
			return false
		}
	}
	return true
}

func (a *App) commitRangeSpec(lo, hi int) string {
	if lo < 0 || hi >= len(a.commits) || hi < lo {
		return ""
	}
	oldest := a.commits[hi].Short
	newest := a.commits[lo].Short
	if oldest == "" {
		oldest = a.commits[hi].Hash
	}
	if newest == "" {
		newest = a.commits[lo].Hash
	}
	return oldest + "^.." + newest
}

func (a *App) squashOrFixupCommitRange(lo, hi int, fixup bool) {
	if hi <= lo || !a.commitRangeAllLocal(lo, hi) {
		a.statusMsg = "cannot rewrite pushed commits"
		return
	}
	if lo != 0 {
		a.statusMsg = "select range through HEAD to squash/fixup"
		return
	}
	if a.opts.RepoDir == "" {
		a.statusMsg = "no repository directory"
		return
	}
	// Require a clean working tree so uncommitted work is never mixed into the rewrite.
	stOut, err := exec.Command("git", "-C", a.opts.RepoDir, "status", "--porcelain").Output()
	if err != nil {
		a.statusMsg = "git status failed: " + err.Error()
		return
	}
	if strings.TrimSpace(string(stOut)) != "" {
		a.statusMsg = "working tree not clean — commit or stash first"
		return
	}

	oldest := a.commits[hi]
	prevHead := a.commits[0].Hash
	var msg string
	if fixup {
		msg = oldest.Subject
		if b := strings.TrimSpace(oldest.Body); b != "" {
			msg += "\n\n" + b
		}
	} else {
		var parts []string
		// Oldest -> newest order for natural squashed commit history.
		for i := hi; i >= lo; i-- {
			c := a.commits[i]
			p := strings.TrimSpace(c.Subject)
			if b := strings.TrimSpace(c.Body); b != "" {
				p += "\n\n" + b
			}
			if p != "" {
				parts = append(parts, p)
			}
		}
		msg = strings.Join(parts, "\n\n")
	}

	resetCmd := exec.Command("git", "-C", a.opts.RepoDir, "reset", "--soft", oldest.Hash+"^")
	if out, err := resetCmd.CombinedOutput(); err != nil {
		a.statusMsg = "reset failed: " + strings.TrimSpace(string(out))
		return
	}
	commitCmd := exec.Command("git", "-C", a.opts.RepoDir, "commit", "-m", msg)
	if out, err := commitCmd.CombinedOutput(); err != nil {
		// Restore previous HEAD on commit failure so no commits are left detached.
		_ = exec.Command("git", "-C", a.opts.RepoDir, "reset", "--soft", prevHead).Run()
		a.statusMsg = "commit failed: " + strings.TrimSpace(string(out))
		return
	}
	a.lastRewriteHead = prevHead
	a.clearCommitRange()
	a.commitsCursor = 0
	action := "squashed"
	if fixup {
		action = "fixed up"
	}
	a.statusMsg = fmt.Sprintf("%s %d commits (prev HEAD %s)", action, hi-lo+1, shortIDStr(prevHead))
	if a.runCtx != nil {
		a.onWatchEvent(a.runCtx, watch.Event{FullRefresh: true})
	}
}

func shortIDStr(h string) string {
	if len(h) > 7 {
		return h[:7]
	}
	return h
}
