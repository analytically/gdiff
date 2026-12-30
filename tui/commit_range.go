package tui

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/analytically/gdiff/agent/agents"
	"github.com/analytically/gdiff/vcs/watch"
)

type agentRebaseEvent struct {
	when time.Time
	lo   int
	hi   int
	plan rewritePlan
	msg  string
	err  error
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
	plan, err := a.captureRewrite(hi)
	if err != nil {
		a.statusMsg = err.Error()
		return
	}
	// AGY discovery does not provide repository identity. Use a fresh local conversation.
	target := agents.Session{Provider: agents.ProviderAGY, CWD: plan.repo, SameRepo: true}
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
	statOut, _ := exec.Command("git", "-C", a.opts.RepoDir, "diff", "--stat", "--end-of-options", oldest+"^.."+prevHead, "--").Output()
	prompt := fmt.Sprintf("Draft ONE clean Conventional Commit message (concise imperative subject line, blank line, brief body summarizing what changed and why) that squashes these %d commits. Reply with ONLY the raw commit message — no markdown fences, no commentary.\n\nCommits:\n%s\nDiff stat:\n%s", hi-lo+1, subjects.String(), strings.TrimSpace(string(statOut)))
	a.statusMsg = fmt.Sprintf("drafting commit message for %d commits via agy…", hi-lo+1)
	runCtx := a.runCtx
	screen := a.screen
	a.wg.Add(1)
	go func() {
		defer a.wg.Done()
		out, sendErr := agents.SendCapturing(runCtx, target, prompt, agents.SendOptions{Effort: "medium"})
		_ = screen.PostEvent(&agentRebaseEvent{
			when: time.Now(),
			lo:   lo,
			hi:   hi,
			plan: plan,
			msg:  strings.TrimSpace(out),
			err:  sendErr,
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
	if err := e.plan.apply(a.opts.RepoDir, msg); err != nil {
		a.statusMsg = err.Error()
		return
	}
	a.lastRewriteHead = e.plan.head
	a.clearCommitRange()
	a.commitsCursor = 0
	a.statusMsg = fmt.Sprintf("rebased %d commits via agy (prev HEAD %s)", e.hi-e.lo+1, shortIDStr(e.plan.head))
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
	plan, err := a.captureRewrite(hi)
	if err != nil {
		a.statusMsg = err.Error()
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

	if err := plan.apply(a.opts.RepoDir, msg); err != nil {
		a.statusMsg = err.Error()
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

// A rewrite is bound to the exact branch and linear history selected in the timeline.
type rewritePlan struct {
	repo, branch, head, base, oldest, tree, upstream string
}

func (p rewritePlan) git(args ...string) (string, error) {
	return p.runGit("", args...)
}

func (p rewritePlan) runGit(privateDir string, args ...string) (string, error) {
	cmd := exec.Command("git", append([]string{"-C", p.repo}, args...)...)
	if privateDir != "" {
		cmd.Env = append(os.Environ(), "GIT_DIR="+privateDir, "GIT_WORK_TREE="+p.repo,
			"GIT_INDEX_FILE="+filepath.Join(privateDir, "index"))
	}
	out, err := cmd.Output()
	if err != nil {
		if exit, ok := err.(*exec.ExitError); ok && len(exit.Stderr) > 0 {
			return "", fmt.Errorf("git %s: %s", args[0], strings.TrimSpace(string(exit.Stderr)))
		}
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}

func (a *App) captureRewrite(hi int) (rewritePlan, error) {
	p := rewritePlan{repo: a.opts.RepoDir, head: a.commits[0].Hash, oldest: a.commits[hi].Hash}
	var err error
	if p.branch, err = p.git("symbolic-ref", "-q", "HEAD"); err != nil {
		return p, fmt.Errorf("rewrite requires a checked-out branch")
	}
	if p.upstream, err = p.git("rev-parse", "--verify", "@{u}"); err != nil {
		return p, fmt.Errorf("cannot verify upstream for rewrite")
	}
	lines, err := p.git("rev-list", "--parents", fmt.Sprintf("--max-count=%d", hi+1), "HEAD", "--")
	if err != nil {
		return p, err
	}
	rows := strings.Split(lines, "\n")
	if len(rows) != hi+1 {
		return p, fmt.Errorf("commit selection is stale")
	}
	for i, row := range rows {
		fields := strings.Fields(row)
		if len(fields) != 2 || fields[0] != a.commits[i].Hash || (i < hi && fields[1] != a.commits[i+1].Hash) {
			return p, fmt.Errorf("select a linear range through HEAD without merges")
		}
		p.base = fields[1]
	}
	if _, err := p.git("merge-base", "--is-ancestor", p.oldest, p.upstream); err == nil {
		return p, fmt.Errorf("cannot rewrite pushed commits")
	} else if e, ok := err.(*exec.ExitError); !ok || e.ExitCode() != 1 {
		return p, err
	}
	p.tree, err = p.git("rev-parse", "--verify", p.head+"^{tree}")
	if err != nil {
		return p, err
	}
	return p, p.validate(p.repo)
}

func (p rewritePlan) validate(repo string) error {
	if repo == "" || repo != p.repo {
		return fmt.Errorf("repository changed during rewrite")
	}
	branch, err := p.git("symbolic-ref", "-q", "HEAD")
	if err != nil || branch != p.branch {
		return fmt.Errorf("branch changed during rewrite")
	}
	refs, err := p.git("rev-parse", "HEAD", "@{u}")
	if err != nil || refs != p.head+"\n"+p.upstream {
		return fmt.Errorf("HEAD or upstream changed during rewrite")
	}
	st, err := p.git("status", "--porcelain", "--untracked-files=normal")
	if err != nil {
		return err
	}
	if st != "" {
		return fmt.Errorf("working tree not clean — commit or stash first")
	}
	return nil
}

func (p rewritePlan) apply(repo, msg string) error {
	if err := p.validate(repo); err != nil {
		return err
	}
	id, err := p.createCommit(msg)
	if err != nil {
		return err
	}
	if err := p.validate(repo); err != nil {
		return err
	}
	_, err = p.git("update-ref", "-m", "gdiff: squash selected commits", p.branch, id, p.head)
	return err
}

// Use a detached HEAD and a private index, sharing the repository's objects,
// configuration and hooks. Only the conditional update-ref touches the branch.
func (p rewritePlan) createCommit(msg string) (string, error) {
	common, err := p.git("rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		return "", err
	}
	dir, err := os.MkdirTemp("", "gdiff-rewrite-*")
	if err != nil {
		return "", err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	for name, value := range map[string]string{"commondir": common, "HEAD": p.base} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(value+"\n"), 0600); err != nil {
			return "", err
		}
	}
	if _, err := p.runGit(dir, "read-tree", p.tree); err != nil {
		return "", err
	}
	if _, err := p.runGit(dir, "commit", "-m", msg); err != nil {
		return "", fmt.Errorf("commit failed: %w", err)
	}
	out, err := p.runGit(dir, "log", "-1", "--format=%H %T %P", "HEAD", "--")
	if err != nil {
		return "", err
	}
	fields := strings.Fields(out)
	if len(fields) != 3 || fields[1] != p.tree || fields[2] != p.base {
		return "", fmt.Errorf("new commit differs from the reviewed tree or parent")
	}
	return fields[0], nil
}
