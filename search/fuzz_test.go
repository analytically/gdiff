package search

import "testing"

func FuzzParseRGLine(f *testing.F) {
	f.Add("pkg/app.go:42:9:return fmt.Errorf(\"a:b\")")
	f.Add(":::")
	f.Add("a:0:0:x")
	f.Add("a:-1:2:x")
	f.Add("")

	f.Fuzz(func(t *testing.T, line string) {
		m, ok := parseRGLine(line)
		if ok {
			if m.File == "" || m.Line <= 0 || m.Col < 0 {
				t.Fatalf("invalid parsed match %+v from %q", m, line)
			}
		}
	})
}
