package coverage

import (
	"os"
	"path/filepath"
	"testing"
)

func FuzzLoadCoverage(f *testing.F) {
	f.Add([]byte("mode: set\ngithub.com/x/y/a.go:1.1,5.2 2 1\ngithub.com/x/y/a.go:6.1,8.2 1 0\n"))
	f.Add([]byte("TN:\nSF:src/app.ts\nDA:1,3\nDA:2,0\nend_of_record\n"))
	f.Add([]byte("mode: atomic\nbad:line:here\n"))
	f.Add([]byte(""))

	f.Fuzz(func(t *testing.T, data []byte) {
		dir := t.TempDir()
		p := filepath.Join(dir, "cov.out")
		if err := os.WriteFile(p, data, 0o600); err != nil {
			return
		}
		prof, err := LoadFile(p, dir)
		if err != nil || prof == nil {
			return
		}
		for file, rs := range prof.Files {
			for _, r := range rs {
				if r.StartLine <= 0 || r.EndLine < r.StartLine {
					t.Fatalf("invalid range %+v for %s", r, file)
				}
			}
			_ = prof.LineState(file, 1)
			_ = prof.UncoveredRanges(file, []int{1, 2, 3})
		}
	})
}
