package git

import (
	"testing"
	"time"
)

func TestParseBlamePorcelain(t *testing.T) {
	now := time.Unix(1700000000+3*86400, 0)
	sample := []byte(
		"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa 1 1 2\n" +
			"author Mathias Bogaert\n" +
			"author-time 1700000000\n" +
			"\tpackage main\n" +
			"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa 2 2\n" +
			"\tfunc main() {}\n" +
			"0000000000000000000000000000000000000000 3 3 1\n" +
			"author Not Committed Yet\n" +
			"author-time 1700000000\n" +
			"\t// wip\n" +
			"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb 4 4 1\n" +
			"author Alice\n" +
			"author-time 1700259185\n" +
			"\t// 15s ago\n",
	)
	got := parseBlamePorcelain(sample, now)
	if len(got) != 4 {
		t.Fatalf("expected 4 blame lines, got %d (%+v)", len(got), got)
	}
	if got[1].Hash != "aaaaaaa" || got[1].Author != "Mathias" || got[1].Age != "3d" {
		t.Fatalf("unexpected line 1 blame: %+v", got[1])
	}
	if got[2].Author != "Mathias" || got[2].Hash != "aaaaaaa" {
		t.Fatalf("expected repeated commit line 2 to reuse cached metadata, got %+v", got[2])
	}
	if got[3].Author != "uncommitted" || got[3].Age != "Now" {
		t.Fatalf("expected uncommitted line 3 blame Age='Now', got %+v", got[3])
	}
	if got[4].Author != "Alice" || got[4].Age != "Now" {
		t.Fatalf("expected <1m committed line 4 blame Age='Now', got %+v", got[4])
	}
}

func FuzzParseBlamePorcelain(f *testing.F) {
	f.Add("aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa 1 1 1\nauthor Alice Smith\nauthor-time 1700000000\n\tcode\n")
	f.Add("0000000000000000000000000000000000000000 2 2 1\n\twip\n")
	f.Add("garbage\nlines\n\ttab\n")
	f.Add("")

	now := time.Unix(1700100000, 0)
	f.Fuzz(func(t *testing.T, raw string) {
		_ = parseBlamePorcelain([]byte(raw), now)
	})
}
