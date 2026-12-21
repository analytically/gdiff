package reviewlog

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestRecordApproveAndSurviveRebase(t *testing.T) {
	p := filepath.Join(t.TempDir(), "reviews.json")
	st, err := OpenPath(p)
	if err != nil {
		t.Fatal(err)
	}

	r1 := st.RecordSent("aaa111", "aaa111", "feat: add parser", "Change-Id: I12345", "feat/x", []string{"handle EOF"}, 4)
	if r1.Number != 1 {
		t.Fatalf("expected round 1, got %d", r1.Number)
	}
	// Simulate a git rebase changing the commit SHA while keeping Change-Id!
	r2 := st.RecordSent("bbb222", "bbb222", "feat: add parser (refined)", "Change-Id: I12345", "feat/x", []string{"test empty input"}, 1)
	if r2.Number != 2 {
		t.Fatalf("expected round 2 across rebase, got %d", r2.Number)
	}
	if got := st.BranchCount("feat/x"); got != 2 {
		t.Fatalf("expected branch total 2, got %d", got)
	}
	if err := st.Save(); err != nil {
		t.Fatal(err)
	}

	// Reload from disk and verify persistence + approve badge.
	reloaded, err := OpenPath(p)
	if err != nil {
		t.Fatal(err)
	}
	if got := reloaded.FormatBadge("feat: add parser (refined)", "Change-Id: I12345", "ccc333"); got != "rev×2" {
		t.Fatalf("unexpected badge: %q", got)
	}
	reloaded.Approve("ccc333", "ccc333", "feat: add parser (refined)", "Change-Id: I12345", "feat/x")
	if got := reloaded.FormatBadge("feat: add parser (refined)", "Change-Id: I12345", "ccc333"); got != "rev×2 ✓" {
		t.Fatalf("unexpected approved badge: %q", got)
	}
	// Subject-key fallback also survives rebase when no Change-Id exists.
	r := reloaded.RecordSent("111", "111", "fix: race", "", "main", nil, 0)
	rNext := reloaded.RecordSent("222", "222", "fix: race", "", "main", nil, 0)
	if r.Number != 1 || rNext.Number != 2 {
		t.Fatalf("subject rebase tracking failed: %d -> %d", r.Number, rNext.Number)
	}
}

func TestConcurrentSaveMergePreservesRounds(t *testing.T) {
	p := filepath.Join(t.TempDir(), "reviews.json")
	s1, err := OpenPath(p)
	if err != nil {
		t.Fatal(err)
	}
	s2, err := OpenPath(p)
	if err != nil {
		t.Fatal(err)
	}

	s1.RecordSent("aaa", "aaa", "feat: shared", "Change-Id: Imerge", "feat/m", []string{"round from s1"}, 0)
	s2.RecordSent("bbb", "bbb", "feat: shared", "Change-Id: Imerge", "feat/m", []string{"round from s2"}, 0)

	if err := s1.Save(); err != nil {
		t.Fatal(err)
	}
	if err := s2.Save(); err != nil {
		t.Fatal(err)
	}

	merged, err := OpenPath(p)
	if err != nil {
		t.Fatal(err)
	}
	if got := merged.SentCount("feat: shared", "Change-Id: Imerge", "ccc"); got != 2 {
		t.Fatalf("expected both concurrent rounds merged (2), got %d", got)
	}
	if got := merged.BranchCount("feat/m"); got != 2 {
		t.Fatalf("expected branch total 2 after merge, got %d", got)
	}
}

func TestRecordSentDedupsSameCommitAndCompactsLegacyHistory(t *testing.T) {
	p := filepath.Join(t.TempDir(), "reviews.json")
	st, err := OpenPath(p)
	if err != nil {
		t.Fatal(err)
	}

	// Pressing Y repeatedly on the exact same commit with identical notes stays Round 1.
	for i := 0; i < 16; i++ {
		r := st.RecordSent("ef0d92acc2full", "ef0d92acc2", "perf: test", "", "main", nil, 0)
		if r.Number != 1 {
			t.Fatalf("iteration %d: expected round 1 for identical commit/notes, got %d", i, r.Number)
		}
	}
	if got := st.SentCount("perf: test", "", "ef0d92acc2full"); got != 1 {
		t.Fatalf("expected SentCount=1, got %d", got)
	}
	if got := st.BranchCount("main"); got != 1 {
		t.Fatalf("expected BranchCount=1, got %d", got)
	}

	// Adding a new note creates Round 2 even on the same commit SHA.
	r2 := st.RecordSent("ef0d92acc2full", "ef0d92acc2", "perf: test", "", "main", []string{"check bounds"}, 0)
	if r2.Number != 2 {
		t.Fatalf("expected round 2 when notes change, got %d", r2.Number)
	}
	// Repeating Round 2 stays Round 2.
	r2b := st.RecordSent("ef0d92acc2full", "ef0d92acc2", "perf: test", "", "main", []string{"check bounds"}, 0)
	if r2b.Number != 2 {
		t.Fatalf("expected repeated round 2 to stay round 2, got %d", r2b.Number)
	}

	// Simulate legacy bloated reviews.json with consecutive duplicate rounds on disk.
	entry := st.Entries[KeyFor("perf: test", "", "ef0d92acc2full")]
	dup := entry.Rounds[0]
	dup.Number = 2
	entry.Rounds = append([]Round{entry.Rounds[0], dup, dup}, entry.Rounds[1:]...)
	if err := st.Save(); err != nil {
		t.Fatal(err)
	}
	reloaded, err := OpenPath(p)
	if err != nil {
		t.Fatal(err)
	}
	gotEntry := reloaded.EntryFor("perf: test", "", "ef0d92acc2full")
	if len(gotEntry.Rounds) != 2 || gotEntry.Rounds[0].Number != 1 || gotEntry.Rounds[1].Number != 2 {
		t.Fatalf("expected legacy duplicates compacted to 2 rounds, got %+v", gotEntry.Rounds)
	}
	if got := reloaded.BranchCount("main"); got != 2 {
		t.Fatalf("expected BranchCount=2 after compaction, got %d", got)
	}
}

func TestSaveRefusesToClobberCorruptDiskAndDedupsRefreshedSentAt(t *testing.T) {
	p := filepath.Join(t.TempDir(), "reviews.json")
	winA, err := OpenPath(p)
	if err != nil {
		t.Fatal(err)
	}
	winA.RecordSent("aaa", "aaa", "feat: dedup", "Change-Id: Idedup", "main", []string{"note1"}, 0)
	if err := winA.Save(); err != nil {
		t.Fatal(err)
	}

	// Window B loads Round 1, records Round 2 ("bbb"), and saves.
	winB, err := OpenPath(p)
	if err != nil {
		t.Fatal(err)
	}
	winB.RecordSent("bbb", "bbb", "feat: dedup", "Change-Id: Idedup", "main", []string{"note2"}, 0)
	if err := winB.Save(); err != nil {
		t.Fatal(err)
	}

	// Window A re-copies "aaa" (refreshing SentAt in place) and saves: must NOT duplicate Round 1 as Round 3!
	winA.RecordSent("aaa", "aaa", "feat: dedup", "Change-Id: Idedup", "main", []string{"note1"}, 0)
	if err := winA.Save(); err != nil {
		t.Fatal(err)
	}
	merged, err := OpenPath(p)
	if err != nil {
		t.Fatal(err)
	}
	if got := merged.SentCount("feat: dedup", "Change-Id: Idedup", "bbb"); got != 2 {
		t.Fatalf("expected SentCount=2 after SentAt refresh merge, got %d (rounds=%+v)", got, merged.EntryFor("feat: dedup", "Change-Id: Idedup", "bbb").Rounds)
	}

	// Corrupt disk file must NOT be silently overwritten by Save().
	if err := os.WriteFile(p, []byte("{corrupt-json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := winA.Save(); err == nil {
		t.Fatal("expected Save() to return error when on-disk reviews.json is corrupt, got nil")
	}
}

func TestStorePathOpenCurrentBranchAndSortedEntries(t *testing.T) {
	repo := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = repo
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=A", "GIT_AUTHOR_EMAIL=a@example.com", "GIT_COMMITTER_NAME=A", "GIT_COMMITTER_EMAIL=a@example.com")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	run("init", "-qb", "feat/review")
	if err := os.WriteFile(filepath.Join(repo, "a.go"), []byte("package a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run("add", ".")
	run("commit", "-qm", "init")

	ctx := context.Background()
	sp, err := StorePath(ctx, repo)
	if err != nil || !strings.HasSuffix(filepath.ToSlash(sp), "/gdiff/reviews.json") {
		t.Fatalf("StorePath = %q err=%v", sp, err)
	}
	if br := CurrentBranch(ctx, repo); br != "feat/review" {
		t.Fatalf("CurrentBranch = %q, want feat/review", br)
	}
	st, err := Open(ctx, repo)
	if err != nil {
		t.Fatal(err)
	}
	st.RecordSent("aaa", "aaa", "first change", "", "feat/review", []string{"note"}, 1)
	st.RecordSent("bbb", "bbb", "second change", "", "feat/review", nil, 0)
	if err := st.Save(); err != nil {
		t.Fatal(err)
	}
	reloaded, err := Open(ctx, repo)
	if err != nil {
		t.Fatal(err)
	}
	sorted := reloaded.SortedEntries()
	if len(sorted) != 2 {
		t.Fatalf("SortedEntries len = %d, want 2", len(sorted))
	}
	if ent := reloaded.EntryFor("first change", "", "aaa"); ent == nil || len(ent.Rounds) != 1 {
		t.Fatalf("EntryFor failed: %+v", ent)
	}
	if reloaded.EntryFor("missing", "", "zzz") != nil {
		t.Fatal("expected nil EntryFor missing commit")
	}
	if reloaded.FormatBadge("missing", "", "zzz") != "" {
		t.Fatal("expected empty badge for missing commit")
	}
}
