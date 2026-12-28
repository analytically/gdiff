package git

import (
	"bytes"
	"testing"

	"github.com/analytically/gdiff/core/changeset"
)

func FuzzParseNameStatusAndNumstatZ(f *testing.F) {
	f.Add([]byte(":100644 100644 1111111 2222222 M\x00a.go\x00:100644 100644 1111111 2222222 R100\x00old.go\x00new.go\x0010\t2\ta.go\x005\t0\t\x00old.go\x00new.go\x00"))
	f.Add([]byte("10\t2\ta.go\x00-\t-\tlogo.png\x005\t0\t\x00old.go\x00new.go\x00"))
	f.Add([]byte(":100644 100644 0 0 R\x00onlyone"))
	f.Add([]byte{})

	f.Fuzz(func(t *testing.T, data []byte) {
		entries, _ := parseRawAndNumstatZ(data)
		for _, e := range entries {
			_ = e.Status.Code()
		}
		_ = parseNumstatZ(data)
	})
}

func FuzzParseDiffTreeRawZ(f *testing.F) {
	f.Add([]byte(":100644 100644 1111111 2222222 M\x00a.go\x00"))
	f.Add([]byte(":100644 100644 1111111 1111111 R100\x00old/a.go\x00new/a.go\x00"))
	f.Add([]byte(":100644 100644 1111111 2222222 C090\x00src.go\x00dst.go\x00"))
	f.Add([]byte(":100644 100644 0 0 R100\x00\x00new.go\x00"))
	f.Add([]byte(":100644 100644 0 0 R100\x00onlyone"))
	f.Add([]byte(":100644 100644 0 0\x00a.go\x00"))
	f.Add([]byte(":100644 100644 0 0  \x00a.go\x00"))
	f.Add([]byte(":100644 100644 0 0 A\x00\x00"))
	f.Add([]byte("not-a-header\x00foo\x00"))
	f.Add([]byte{})

	f.Fuzz(func(t *testing.T, data []byte) {
		entries := parseDiffTreeRawZ(data)
		for _, e := range entries {
			if e.path == "" {
				t.Fatalf("empty path in entry: %+v", e)
			}
			if len(e.rawBytes) == 0 || e.rawBytes[0] != ':' || e.rawBytes[len(e.rawBytes)-1] != 0 {
				t.Fatalf("malformed rawBytes in entry: %q", e.rawBytes)
			}
			nulCount := bytes.Count(e.rawBytes, []byte{0})
			if e.status == changeset.StatusRenamed || e.status == changeset.StatusCopied {
				if e.oldPath == "" {
					t.Fatalf("empty oldPath on rename/copy: %+v", e)
				}
				if nulCount != 3 {
					t.Fatalf("expected 3 NUL terminators for rename/copy rawBytes, got %d: %q", nulCount, e.rawBytes)
				}
			} else if nulCount != 2 {
				t.Fatalf("expected 2 NUL terminators for single-path rawBytes, got %d: %q", nulCount, e.rawBytes)
			}
		}
	})
}

func FuzzSplitShowStatAndPatch(f *testing.F) {
	f.Add([]byte(" a.go | 1 +\n 1 file changed\n\ndiff --git a/a.go b/a.go\n"))
	f.Add([]byte("diff --git a/a.go b/a.go\n"))
	f.Add([]byte("only stat\n"))
	f.Add([]byte{})

	f.Fuzz(func(t *testing.T, data []byte) {
		stat, patch := splitShowStatAndPatch(data)
		if len(patch) > 0 && !bytes.HasPrefix(patch, []byte("diff --git ")) {
			t.Fatalf("patch must start with 'diff --git ', got %q", patch)
		}
		if len(stat)+len(patch) > len(data) {
			t.Fatalf("split grew output beyond input: %d+%d > %d", len(stat), len(patch), len(data))
		}
	})
}
