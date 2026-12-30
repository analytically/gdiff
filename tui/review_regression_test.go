package tui

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/analytically/gdiff/agent/agents"
	"github.com/analytically/gdiff/agent/session"
	"github.com/analytically/gdiff/core/changeset"
	"github.com/analytically/gdiff/diff/search"
	"github.com/analytically/gdiff/vcs/git"
	"github.com/analytically/gdiff/vcs/reviewlog"
	"github.com/gdamore/tcell/v2"
)

func newRangeRepo(t *testing.T) (string, func(...string) string) {
	dir, run := initTestRepo(t)
	r := func(args ...string) string { return run("Test", "2026-03-01T10:00:00Z", args...) }
	r("config", "user.name", "Test")
	r("config", "user.email", "test@example.org")
	for _, n := range []string{"base", "one", "two"} {
		if err := os.WriteFile(filepath.Join(dir, n), []byte(n+"\n"), 0644); err != nil {
			t.Fatal(err)
		}
		r("add", n)
		r("commit", "-qm", n)
	}
	return dir, r
}

func pendingRewrite(t *testing.T) (*App, *agentRebaseEvent, func(...string) string) {
	t.Helper()
	d, g := newRangeRepo(t)
	a := New(changeset.Options{RepoDir: d})
	g("branch", "upstream", "HEAD~2")
	g("branch", "--set-upstream-to=upstream", "main")
	var err error
	a.commits, _, err = git.LoadRecentCommitsFast(t.Context(), a.opts.RepoDir, 3)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := a.captureRewrite(1)
	if err != nil {
		t.Fatal(err)
	}
	e := &agentRebaseEvent{lo: 0, hi: 1, plan: plan, msg: "one and two"}
	return a, e, g
}

func TestReviewAgentStaged(t *testing.T) {
	a, e, g := pendingRewrite(t)
	before := e.plan.head
	d := a.opts.RepoDir
	if err := os.WriteFile(filepath.Join(d, "unrelated"), []byte("separate work\n"), 0644); err != nil {
		t.Fatal(err)
	}
	g("add", "unrelated")
	a.applyAgentRebase(e)
	if g("rev-parse", "HEAD") != before {
		t.Errorf("HEAD rewritten despite new staged change. Now tracked in HEAD: %q, staged: %q", g("ls-tree", "--name-only", "HEAD"), g("diff", "--cached", "--name-only"))
	}
}

func TestReviewSquashMerge(t *testing.T) {
	d, g := newRangeRepo(t)
	g("branch", "upstream", "HEAD~2")
	g("branch", "--set-upstream-to=upstream", "main")
	g("switch", "-qc", "side", "upstream")
	if err := os.WriteFile(filepath.Join(d, "side"), []byte("side\n"), 0644); err != nil {
		t.Fatal(err)
	}
	g("add", "side")
	g("commit", "-qm", "side")
	g("switch", "-q", "main")
	g("merge", "-q", "--no-ff", "side", "-m", "merge")
	a := New(changeset.Options{RepoDir: d})
	list, _, err := git.LoadRecentCommitsFast(context.Background(), d, 12)
	if err != nil || len(list) != 5 {
		t.Fatal(err, len(list))
	}
	a.commits = list
	t.Log("selected", list[0].Subject, list[1].Subject)
	a.squashOrFixupCommitRange(0, 1, false)
	for _, c := range list[2:] {
		if !strings.Contains(g("rev-list", "HEAD"), c.Hash) {
			t.Errorf("Unselected %q lost from branch history. Now %q", c.Subject, g("log", "--format=%s"))
		}
	}
}

func TestReviewStagedRefresh(t *testing.T) {
	dir, g := newRangeRepo(t)
	opts := changeset.Options{Source: changeset.SourceStaged, RepoDir: dir, Staged: true}
	a := New(opts)
	ctx := context.Background()
	stage := func(text string) []changeset.FileEntry {
		if err := os.WriteFile(filepath.Join(dir, "one"), []byte(text+"\n"), 0644); err != nil {
			t.Fatal(err)
		}
		g("add", "one")
		entries, err := git.LoadIndex(ctx, opts)
		if err != nil || len(entries) != 1 {
			t.Fatal(err, entries)
		}
		return entries
	}
	entries := stage("first")
	a.applyEntries(entries)
	a.onPatchLoaded(0, git.LoadFileDiff(ctx, opts, entries[0]))
	next := stage("later")
	if !a.onWatchIndexRefreshed(next) {
		t.Errorf("unchanged according to watch. Displayed %q, index %q", a.slots[0].diff.Hunks[0].Lines[1].Text, g("show", ":one"))
	}
}

func TestReviewStagedReload(t *testing.T) {
	opts := parseSessionReloadOptions(changeset.Options{}, "", []string{"diff", "--staged", "HEAD^"})
	if opts.Source != changeset.SourceStaged || opts.Target != "HEAD^" {
		t.Errorf("wrong source %v expected %v, target %q", opts.Source, changeset.SourceStaged, opts.Target)
	}
}

func TestReviewUnloadedPatch(t *testing.T) {
	opts := changeset.Options{RepoDir: t.TempDir(), Source: changeset.SourcePatch, RawPatch: []byte("diff --git a/x b/x\n--- a/x\n+++ b/x\n@@ -1 +1 @@\n-x\n+FIND_ME\n")}
	a := New(opts)
	sim := newTestSimScreen(t, 120, 28)
	a.screen = sim
	ctx := context.Background()
	entries, err := git.LoadIndex(ctx, opts)
	if err != nil || len(entries) != 1 {
		t.Fatal(err, entries)
	}
	a.applyEntries(entries)
	a.searchScope = search.ScopeModified
	a.searchBuf = "FIND_ME"
	find := func() int {
		a.triggerSearch(ctx)
		a.wg.Wait()
		for sim.HasPendingEvent() {
			if e, ok := sim.PollEvent().(*searchResultsEvent); ok {
				return len(e.matches)
			}
		}
		t.Fatal("no search event")
		return -1
	}
	before := find()
	a.onPatchLoaded(0, git.LoadFileDiff(ctx, opts, entries[0]))
	after := find()
	if before != after || before != 1 {
		t.Errorf("matches before load %d, after %d", before, after)
	}
}

func TestReviewWrappedTail(t *testing.T) {
	for _, mode := range []changeset.DiffMode{changeset.ModeSplit, changeset.ModeUnified, changeset.ModeSmart, changeset.ModeAuto} {
		opts := changeset.Options{Source: changeset.SourcePatch, Mode: mode, Wrap: true, RawPatch: []byte("diff --git a/x b/x\n--- a/x\n+++ b/x\n@@ -1 +1 @@\n-x\n+" + strings.Repeat("a", 4096) + "TAILMARK\n")}
		a := New(opts)
		sim := newTestSimScreen(t, 128, 24)
		a.screen = sim
		a.width, a.height = 128, 24
		ctx := context.Background()
		entries, err := git.LoadIndex(ctx, opts)
		if err != nil || len(entries) != 1 {
			t.Fatal(err, entries)
		}
		a.applyEntries(entries)
		a.onPatchLoaded(0, git.LoadFileDiff(ctx, opts, entries[0]))
		found := false
		for i := 0; i <= a.maxDiffScroll(a.bodyH()); i++ {
			a.scrollY = i
			a.render()
			if strings.Contains(readSimScreen(sim, 128, 24), "TAILMARK") {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("mode %v: end of wrapped line not visible at any scroll position, maxScroll=%d", mode, a.maxDiffScroll(a.bodyH()))
		}
	}
}

func TestReviewIgnoreShow(t *testing.T) {
	dir, g := newRangeRepo(t)
	if err := os.WriteFile(filepath.Join(dir, "one"), []byte("one    \n"), 0644); err != nil {
		t.Fatal(err)
	}
	g("commit", "-qam", "spaces")
	opts := changeset.Options{Source: changeset.SourceShow, RepoDir: dir, Target: "HEAD"}
	a := New(opts)
	sim := newTestSimScreen(t, 128, 24)
	a.screen = sim
	a.width, a.height = 128, 24
	ctx := context.Background()
	a.runCtx = ctx
	entries, err := git.LoadIndex(ctx, opts)
	if err != nil || len(entries) != 1 {
		t.Fatal(err, entries)
	}
	a.applyEntries(entries)
	a.onPatchLoaded(0, git.LoadFileDiff(ctx, opts, entries[0]))
	for _, tc := range []struct {
		mode changeset.IgnoreMode
		want int
	}{{changeset.IgnoreWhitespace, 0}, {changeset.IgnoreNone, 1}} {
		a.setIgnoreMode(ctx, tc.mode)
		a.wg.Wait()
		for sim.HasPendingEvent() {
			if e, ok := sim.PollEvent().(*indexRefreshedEvent); ok {
				if e.err != nil {
					t.Fatal(e.err)
				}
				a.applyManualRefresh(e)
			}
		}
		if len(a.slots) != tc.want {
			t.Errorf("after W: %d files, want %d, status %q", len(a.slots), tc.want, a.statusMsg)
		}
	}
}

func TestReviewAgentRecord(t *testing.T) {
	dir, g := newRangeRepo(t)
	a := New(changeset.Options{Source: changeset.SourceShow, RepoDir: dir, Target: "HEAD"})
	ctx := context.Background()
	var err error
	a.reviews, err = reviewlog.Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	head := g("rev-parse", "HEAD")
	a.reviews.Approve(head, head[:7], "two", "", "main")
	if err := a.reviews.Save(); err != nil {
		t.Fatal(err)
	}
	_, record, err := a.buildAgentPayload(ctx, sendKindCommit, "check")
	if err != nil {
		t.Fatal(err)
	}
	store, err := reviewlog.Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	e := store.EntryFor("two", "", head)
	if e == nil || !e.Approved {
		t.Errorf("preparing without sending revoked approval: %+v", e)
	}
	if record == nil {
		t.Fatal("missing send receipt")
	}
	if err := record(); err != nil {
		t.Fatal(err)
	}
	store, err = reviewlog.Open(ctx, dir)
	if err != nil || store.SentCount("two", "", head) != 1 {
		t.Fatal("successful send was not recorded", err)
	}
}

func TestReviewLargeMerge(t *testing.T) {
	dir, g := newRangeRepo(t)
	g("switch", "-qc", "side", "HEAD~2")
	for i := range 65 {
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("side%d", i)), []byte("side\n"), 0644); err != nil {
			t.Fatal(err)
		}
	}
	g("add", ".")
	g("commit", "-qm", "side")
	g("switch", "-q", "main")
	g("merge", "-q", "--no-ff", "side", "-m", "merge")
	opts := changeset.Options{Source: changeset.SourceShow, RepoDir: dir, Target: "HEAD"}
	ctx := context.Background()
	plain, err := git.LoadIndex(ctx, opts)
	if err != nil || len(plain) != 65 {
		t.Fatal(err, len(plain))
	}
	fast, _, _, err := git.LoadCommitFastFirst(ctx, opts, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(fast) != len(plain) {
		t.Errorf("first-parent diff has %d files, timeline has %d", len(plain), len(fast))
	}
}

func TestReviewShowHeadApproval(t *testing.T) {
	dir, g := newRangeRepo(t)
	ctx := context.Background()
	opts := changeset.Options{Source: changeset.SourceShow, RepoDir: dir, Target: "HEAD"}
	a := New(opts)
	a.runCtx = ctx
	sim := newTestSimScreen(t, 128, 24)
	a.screen = sim
	a.width, a.height = 128, 24
	prev, err := git.LoadCommitMeta(ctx, dir, "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	a.commitMeta = &prev
	a.commitHash, a.commitShort = prev.Hash, prev.Short
	entries, err := git.LoadIndex(ctx, opts)
	if err != nil {
		t.Fatal(err)
	}
	a.applyEntries(entries)
	if err := os.WriteFile(filepath.Join(dir, "three"), []byte("three\n"), 0644); err != nil {
		t.Fatal(err)
	}
	g("add", "three")
	g("commit", "-qm", "three")
	next := g("rev-parse", "HEAD")
	a.reloadActiveView(ctx)
	a.wg.Wait()
	refreshed := false
	for sim.HasPendingEvent() {
		if e, ok := sim.PollEvent().(*indexRefreshedEvent); ok && e.gen == a.generation {
			if e.err != nil {
				t.Fatal(e.err)
			}
			a.applyManualRefresh(e)
			refreshed = true
		}
	}
	if !refreshed || len(a.slots) != 1 {
		t.Fatal("no refresh")
	}
	shown := a.slots[0].entry.Path
	a.handleKey(ctx, tcell.NewEventKey(tcell.KeyRune, 'A', tcell.ModNone))
	store, err := reviewlog.Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	was := store.EntryFor("two", "", prev.Hash)
	now := store.EntryFor("three", "", next)
	if shown != "three" || now == nil || !now.Approved || (was != nil && was.Approved) {
		t.Errorf("refreshed file %q from HEAD %s, approved previous commit %s instead (%s)", shown, next[:7], prev.Short, a.statusMsg)
	}
}

func TestReviewAgentSwitch(t *testing.T) {
	a, e, g := pendingRewrite(t)
	before := e.plan.head
	g("switch", "-qc", "other")
	a.applyAgentRebase(e)
	if g("rev-parse", "HEAD") != before {
		t.Error("rewrote a different branch at the same commit")
	}
}

func TestReviewRoute(t *testing.T) {
	resetHint := func() {
		agentHintCacheMu.Lock()
		agentHintCacheAt = time.Time{}
		agentHintCacheMu.Unlock()
	}
	resetHint()
	t.Cleanup(resetHint)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", home)
	t.Setenv("PATH", home)
	t.Setenv("ANTIGRAVITY_LS_ADDRESS", "")
	dir := filepath.Join(home, ".claude", "projects", "other")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "other.jsonl"), []byte("{\"cwd\":\"/elsewhere\"}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	a := New(changeset.Options{RepoDir: t.TempDir()})
	a.sendDirectOrPick(t.Context(), sendKindMessage, "review")
	if !a.showAgentPicker || len(a.agentSessions) != 1 {
		t.Errorf("expected picker, got %q", a.statusMsg)
	}
}

func TestReviewPendingSource(t *testing.T) {
	dir, _ := newRangeRepo(t)
	a := New(changeset.Options{RepoDir: dir, Source: changeset.SourceStaged})
	a.screen = newTestSimScreen(t, 120, 28)
	a.applySessionReload(t.Context(), session.Request{ReloadArgs: []string{"show", "missingrev"}})
	a.wg.Wait()
	if a.opts.Source != changeset.SourceStaged {
		t.Fatal("failed reload replaced source")
	}
}

func TestReviewPreserveLoading(t *testing.T) {
	a := New(changeset.Options{})
	entries := []changeset.FileEntry{{Path: "a.go"}, {Path: "b.go"}}
	a.applyEntries(entries)
	a.slots[0].structuralLoading = true
	a.slots[0].blameLoading = true
	entries[1].Added++
	a.onWatchIndexRefreshed(entries)
	if a.slots[0].structuralLoading || a.slots[0].blameLoading {
		t.Error("dropped request still marked loading")
	}
	a.slots[0].structuralLoading = true
	a.toggleIgnoreComments()
	if a.slots[0].structuralLoading {
		t.Error("old AST options still loading")
	}
}

func TestReviewPNG(t *testing.T) {
	dir, g := newRangeRepo(t)
	for _, s := range []string{"index", "disk"} {
		if err := os.WriteFile(filepath.Join(dir, "x.png"), append([]byte(pngMagic), s...), 0644); err != nil {
			t.Fatal(err)
		}
		if s == "index" {
			g("add", "x.png")
		}
	}
	a := New(changeset.Options{RepoDir: dir, Source: changeset.SourceStaged})
	if got := a.loadSafePNG("x.png"); !strings.HasSuffix(string(got), "index") {
		t.Errorf("wrong image %q", got)
	}
	a.opts.Source = changeset.SourcePatch
	if got := a.loadSafePNG("x.png"); got != nil {
		t.Errorf("no image expected %q", got)
	}
}

func TestReviewWebLimit(t *testing.T) {
	a := New(changeset.Options{})
	a.slots = make([]fileSlot, 70)
	for i := range a.slots {
		a.slots[i].entry.Path = fmt.Sprintf("file%d", i)
		a.slots[i].diff = &changeset.FileDiff{Loaded: true, Hunks: []changeset.Hunk{{Header: "@@", Lines: []changeset.DiffLine{{Kind: changeset.LineAdd, Text: "new"}}}}}
	}
	if got := a.buildSessionSnapshot("id").Files[69].Patch; !strings.Contains(got, "+new") {
		t.Fatalf("missing final patch %q", got)
	}
}

func TestReviewOpen(t *testing.T) {
	dir := t.TempDir()
	outside := filepath.Join(t.TempDir(), "outside")
	if err := os.WriteFile(outside, []byte("PRIVATE"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, "escape")); err != nil {
		t.Skip(err)
	}
	view := func(path string) string {
		sim := newTestSimScreen(t, 80, 20)
		if err := sim.PostEvent(tcell.NewEventKey(tcell.KeyEnd, 0, 0)); err != nil {
			t.Fatal(err)
		}
		if err := sim.PostEvent(tcell.NewEventKey(tcell.KeyRune, 'q', 0)); err != nil {
			t.Fatal(err)
		}
		if err := runOpenWithScreen(t.Context(), dir, path, changeset.Options{Wrap: true}, sim); err != nil {
			t.Fatal(err)
		}
		return readSimScreen(sim, 80, 20)
	}
	if strings.Contains(view(""), "PRIVATE") {
		t.Error("preview followed escaping symlink")
	}
	path := filepath.Join(dir, "long")
	if err := os.WriteFile(path, []byte(strings.Repeat("x", 3000)+"TAILMARK"), 0600); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(view(path), "TAILMARK") {
		t.Error("End did not reach wrapped tail")
	}
}

func TestReviewPagerAndScrollOff(t *testing.T) {
	a := New(changeset.Options{Pager: true, ShowSidebar: true, ScrollOff: 5, Mode: changeset.ModeUnified})
	a.width, a.height = 120, 30
	if a.showSidebar {
		t.Error("pager opened full sidebar")
	}
	a.applyEntries([]changeset.FileEntry{{Path: "x", Added: 80}})
	fd := changeset.FileDiff{Entry: a.slots[0].entry, Loaded: true, Hunks: []changeset.Hunk{{NewStart: 1, NewCount: 80}}}
	for i := 1; i <= 80; i++ {
		fd.Hunks[0].Lines = append(fd.Hunks[0].Lines, changeset.DiffLine{Kind: changeset.LineAdd, NewNum: i, Text: "line"})
	}
	a.onPatchLoaded(0, fd)
	a.searchMatches = []search.Match{{File: "x", Line: 30, Col: 1}}
	a.jumpToSearchMatch()
	if a.scrollY != 25 {
		t.Errorf("expected 5 lines of context, scrollY=%d", a.scrollY)
	}
}

func TestReviewNewlineMarker(t *testing.T) {
	for _, mode := range []changeset.DiffMode{changeset.ModeSplit, changeset.ModeUnified} {
		for _, wrap := range []bool{false, true} {
			opts := changeset.Options{Source: changeset.SourcePatch, Mode: mode, Wrap: wrap, RawPatch: []byte("diff --git a/x b/x\n--- a/x\n+++ b/x\n@@ -1 +1 @@\n-x\n+x\n\\ No newline at end of file\n")}
			a := New(opts)
			sim := newTestSimScreen(t, 128, 24)
			a.screen = sim
			a.width, a.height = 128, 24
			entries, err := git.LoadIndex(t.Context(), opts)
			if err != nil || len(entries) != 1 {
				t.Fatal(err, entries)
			}
			a.applyEntries(entries)
			a.onPatchLoaded(0, git.LoadFileDiff(t.Context(), opts, entries[0]))
			a.render()
			if strings.Count(readSimScreen(sim, 128, 24), "No newline") != 1 {
				t.Errorf("mode %v wrap %v: missing or duplicate EOF indicator", mode, wrap)
			}
		}
	}
}

func TestReviewBlameIndex(t *testing.T) {
	dir, g := newRangeRepo(t)
	old := g("rev-parse", "HEAD")
	write := func(s string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, "one"), []byte(s), 0644); err != nil {
			t.Fatal(err)
		}
	}
	write("committed\n")
	g("commit", "-qam", "changed")
	write("index\nonly\n")
	g("add", "one")
	write("worktree\n")
	for _, source := range []changeset.SourceKind{changeset.SourceStaged, changeset.SourceWorkingTree} {
		opts := changeset.Options{RepoDir: dir, Source: source}
		if source == changeset.SourceStaged {
			opts.Target = "HEAD^"
			opts.Staged = true
		}
		oldRev, newRev, _, _ := blameRevsForOpts(opts)
		indexRev := oldRev
		if opts.Staged {
			b, err := git.LoadFileBlameAt(t.Context(), dir, oldRev, "one")
			want := g("log", "-1", "--format=%H", old, "--", "one")
			if err != nil || b[1].Hash != want[:7] {
				t.Errorf("wrong old blame at %q: %v %v", oldRev, b, err)
			}
			indexRev = newRev
		}
		b, err := git.LoadFileBlameAt(t.Context(), dir, indexRev, "one")
		if err != nil || len(b) != 2 || b[2].Author != "uncommitted" {
			t.Errorf("source %v: expected index blame, got %v %v", source, b, err)
		}
	}
}

func TestReviewAutoMenu(t *testing.T) {
	a := New(changeset.Options{Mode: changeset.ModeAuto})
	var active []string
	for _, it := range a.menuItems(menuView) {
		if it.radio && it.checked != nil && *it.checked && strings.HasSuffix(it.label, " view") {
			active = append(active, it.label)
		}
	}
	if len(active) != 1 || active[0] != "Auto view" {
		t.Errorf("active layouts %v", active)
	}
}

func TestReviewCancelAgentReceipt(t *testing.T) {
	a := New(changeset.Options{})
	a.agentRespCtx.record = func() error { return nil }
	a.agentRespLoading = true
	a.cancelAgentResponse()
	if a.agentRespCtx.record != nil {
		t.Error("cancelled send can still be recorded by a later response")
	}
}

func TestReviewFailedCLIHandOff(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses a POSIX shell stub")
	}
	dir, g := newRangeRepo(t)
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "claude"), []byte("#!/bin/sh\nexit 1\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	head := g("rev-parse", "HEAD")
	a := New(changeset.Options{RepoDir: dir, Source: changeset.SourceShow, Target: head})
	a.screen = newTestSimScreen(t, 120, 28)
	a.runCtx = t.Context()
	var err error
	a.reviews, err = reviewlog.Open(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	a.reviews.Approve(head, head[:7], "two", "", "main")
	if err := a.reviews.Save(); err != nil {
		t.Fatal(err)
	}
	a.agentSessions = []agents.Session{{Provider: agents.ProviderClaude, ID: "fake-test", CWD: dir}}
	a.agentKind = sendKindCommit
	a.dispatchToSelectedAgent(t.Context())
	a.wg.Wait()
	var failed bool
	for a.screen.HasPendingEvent() {
		if e, ok := a.screen.PollEvent().(*agentHandoffEvent); ok {
			failed = e.err != nil
			a.finishHandoff(e)
		}
	}
	if !failed {
		t.Fatal("missing failure notification")
	}
	store, err := reviewlog.Open(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	if e := store.EntryFor("two", "", head); e == nil || !e.Approved || store.SentCount("two", "", head) != 0 {
		t.Errorf("failed handoff changed review state: %s", a.statusMsg)
	}
}

func TestEOFMarkerStylingMarkdownAndCopy(t *testing.T) {
	// 1. Code line with NoNewline keeps copy metadata clean and styles marker muted italic (not syntax Type).
	goPatch := "diff --git a/a.go b/a.go\n--- a/a.go\n+++ b/a.go\n@@ -1 +1 @@\n-x := 1\n+return 42\n\\ No newline at end of file\n"
	for _, mode := range []changeset.DiffMode{changeset.ModeUnified, changeset.ModeSplit} {
		opts := changeset.Options{Source: changeset.SourcePatch, Mode: mode, RawPatch: []byte(goPatch)}
		a := New(opts)
		sim := newTestSimScreen(t, 128, 24)
		a.screen = sim
		a.width, a.height = 128, 24
		entries, err := git.LoadIndex(t.Context(), opts)
		if err != nil || len(entries) != 1 {
			t.Fatal(err, entries)
		}
		a.applyEntries(entries)
		a.onPatchLoaded(0, git.LoadFileDiff(t.Context(), opts, entries[0]))
		a.render()
		screenText := readSimScreen(sim, 128, 24)
		if !strings.Contains(screenText, "[No newline at end of file]") {
			t.Fatalf("mode %v: missing EOF marker on screen", mode)
		}
		for _, cr := range a.codeRows {
			if strings.Contains(cr.text, "No newline at end of file") {
				t.Fatalf("mode %v: copy metadata polluted with EOF marker: %q", mode, cr.text)
			}
		}
		// Locate 'N' in "[No newline" on screen and assert muted italic style.
		foundMarkerCell := false
		for y := 0; y < 24; y++ {
			var row strings.Builder
			for x := 0; x < 128; x++ {
				r, _, _, _ := sim.GetContent(x, y)
				if r == 0 {
					r = ' '
				}
				row.WriteRune(r)
			}
			if col := strings.Index(row.String(), "[No newline"); col >= 0 {
				_, _, st, _ := sim.GetContent(col+1, y)
				fg, _, attr := st.Decompose()
				if fg != a.theme.Muted || attr&tcell.AttrItalic == 0 {
					t.Fatalf("mode %v: expected EOF marker muted italic (fg=%v), got fg=%v italic=%v", mode, a.theme.Muted, fg, attr&tcell.AttrItalic != 0)
				}
				foundMarkerCell = true
				break
			}
		}
		if !foundMarkerCell {
			t.Fatalf("mode %v: could not locate EOF marker cell", mode)
		}
	}

	// 2. Rendered Markdown line with NoNewline still displays EOF marker.
	mdPatch := "diff --git a/README.md b/README.md\n--- a/README.md\n+++ b/README.md\n@@ -1 +1 @@\n-old\n+# Title\n\\ No newline at end of file\n"
	mdOpts := changeset.Options{Source: changeset.SourcePatch, Mode: changeset.ModeUnified, RenderMarkdown: true, RawPatch: []byte(mdPatch)}
	a := New(mdOpts)
	sim := newTestSimScreen(t, 128, 24)
	a.screen = sim
	a.width, a.height = 128, 24
	entries, err := git.LoadIndex(t.Context(), mdOpts)
	if err != nil || len(entries) != 1 {
		t.Fatal(err, entries)
	}
	a.applyEntries(entries)
	a.onPatchLoaded(0, git.LoadFileDiff(t.Context(), mdOpts, entries[0]))
	a.render()
	if !strings.Contains(readSimScreen(sim, 128, 24), "No newline at end of file") {
		t.Fatalf("rendered Markdown dropped EOF marker:\n%s", readSimScreen(sim, 128, 24))
	}
}

func TestOpenWrapToggleResetsHorizontalScroll(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "wide.txt")
	if err := os.WriteFile(path, []byte("LEADMARK"+strings.Repeat("x", 120)+"ENDMARK\n"), 0600); err != nil {
		t.Fatal(err)
	}
	sim := newTestSimScreen(t, 80, 20)
	// Scroll right twice in unwrapped mode, then toggle wrap on with 'w', then quit.
	for _, ev := range []*tcell.EventKey{
		tcell.NewEventKey(tcell.KeyRight, 0, 0),
		tcell.NewEventKey(tcell.KeyRight, 0, 0),
		tcell.NewEventKey(tcell.KeyRight, 0, 0),
		tcell.NewEventKey(tcell.KeyRune, 'w', 0),
		tcell.NewEventKey(tcell.KeyRune, 'q', 0),
	} {
		if err := sim.PostEvent(ev); err != nil {
			t.Fatal(err)
		}
	}
	if err := runOpenWithScreen(t.Context(), dir, path, changeset.Options{Wrap: false}, sim); err != nil {
		t.Fatal(err)
	}
	out := readSimScreen(sim, 80, 20)
	if !strings.Contains(out, "LEADMARK") {
		t.Fatalf("toggling wrap in open mode clipped start of line with stale scrollX:\n%s", out)
	}
}
