package git

import "testing"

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
