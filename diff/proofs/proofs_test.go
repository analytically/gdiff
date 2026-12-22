package proofs

import (
	"os"
	"path/filepath"
	"testing"
)

func TestAutoDiscoverAndRejectSymlinks(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".gdiff"), 0o755); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(dir, ".gdiff", "proofs.json")
	if err := os.WriteFile(target, []byte(`{"version":1,"items":[]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	got, ok := AutoDiscover(dir)
	if !ok || got != target {
		t.Fatalf("AutoDiscover = (%q, %v), want (%q, true)", got, ok, target)
	}

	// Reject symlinked manifest.
	symDir := t.TempDir()
	if err := os.Symlink(target, filepath.Join(symDir, "proofs.json")); err != nil {
		t.Fatal(err)
	}
	if got, ok := AutoDiscover(symDir); ok {
		t.Fatalf("AutoDiscover followed symlink: %q", got)
	}
}

func TestLoadAndStalenessRules(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "proofs.json")
	raw := `{
  "version": 1,
  "items": [
    {
      "tool": "quint",
      "spec": "specs/inbox.qnt",
      "property": "noLostMessages",
      "file": "./pkg/inbox/queue.go",
      "symbol": "Enqueue",
      "lines": [10, 20],
      "status": "proven",
      "commit": "abcdef123456"
    },
    {
      "tool": "lean",
      "spec": "proofs/Math.lean",
      "property": "monotonic",
      "file": "pkg/inbox/queue.go",
      "lines": [30, 40],
      "status": "proven",
      "commit": "abcdef123456"
    },
    {
      "tool": "tla",
      "spec": "specs/Lock.tla",
      "property": "MutualExclusion",
      "file": "pkg/inbox/lock.go",
      "status": "failed"
    },
    {
      "tool": "quint",
      "spec": "specs/empty.qnt",
      "file": "",
      "status": "proven"
    }
  ]
}`
	if err := os.WriteFile(path, []byte(raw), 0o644); err != nil {
		t.Fatal(err)
	}
	m, err := LoadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	// Same commit: overlapping lines stay proven.
	same := m.FileSummary("pkg/inbox/queue.go", []int{12, 15}, "abcdef1234567890")
	if same.Proven != 2 || same.Stale != 0 || same.Failed != 0 {
		t.Fatalf("same commit summary unexpected: %+v", same)
	}

	// Different commit touching lines 12-15 downgrades only the overlapping proof to stale.
	diff := m.FileSummary("pkg/inbox/queue.go", []int{12, 15}, "999999999999")
	if diff.Proven != 1 || diff.Stale != 1 {
		t.Fatalf("diff commit summary unexpected: %+v", diff)
	}
	if diff.Items[0].Effective != StatusStale || diff.Items[1].Effective != StatusProven {
		t.Fatalf("expected item 0 stale and item 1 proven, got %+v", diff.Items)
	}

	// Unpinned failed proof stays failed.
	lockSum := m.FileSummary("pkg/inbox/lock.go", []int{1}, "999999999999")
	if lockSum.Failed != 1 {
		t.Fatalf("expected failed=1, got %+v", lockSum)
	}

	// Line range lookup matches overlapping span and whole-file items.
	hits := m.ItemsForLineRange("pkg/inbox/queue.go", 18, 22, []int{12}, "999999999999")
	if len(hits) != 1 || hits[0].Property != "noLostMessages" || hits[0].Effective != StatusStale {
		t.Fatalf("unexpected ItemsForLineRange hits: %+v", hits)
	}
	wholeHits := m.ItemsForLineRange("pkg/inbox/lock.go", 5, 5, nil, "")
	if len(wholeHits) != 1 || wholeHits[0].Property != "MutualExclusion" {
		t.Fatalf("expected whole-file proof hit, got %+v", wholeHits)
	}

	// Deletion-only diff on an unpinned whole-file proof downgrades proven -> stale.
	delPath := filepath.Join(dir, "del_proofs.json")
	if err := os.WriteFile(delPath, []byte(`{"version":1,"items":[{"tool":"quint","spec":"s.qnt","file":"a.go","status":"proven"}]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	dm, err := LoadFile(delPath)
	if err != nil {
		t.Fatal(err)
	}
	delSum := dm.FileSummaryChanged("a.go", nil, true, "deadbeef1234")
	if delSum.Stale != 1 || delSum.Proven != 0 {
		t.Fatalf("expected deletion-only change to downgrade unpinned whole-file proof to stale, got %+v", delSum)
	}
}
