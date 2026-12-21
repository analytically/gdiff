package diff

import (
	"strings"
	"testing"

	"github.com/analytically/gdiff/core/changeset"
)

func TestBuildGoStructuralDiffFormattingOnlyAndSemantic(t *testing.T) {
	entry := changeset.FileEntry{Path: "pkg/demo.go", Status: changeset.StatusModified}

	// Pure gofmt, reordered imports, and reordered funcs (with unchanged comments) -> 0 AST hunks!
	oldFmt := []byte(`package demo

import (
	"strings"
	"fmt"
)

// Alpha returns a greeting.
func Alpha() string {
	return fmt.Sprintf("%s", strings.TrimSpace(" hi "))
}

func Beta(x int) int { return x + 1 }
`)
	newFmt := []byte(`package demo

import (
	"fmt"

	"strings"
)

func Beta(x int) int {
	return x + 1
}

// Alpha returns a greeting.
func Alpha() string {
	return fmt.Sprintf("%s", strings.TrimSpace(" hi "))
}
`)
	fd, ok := BuildGoStructuralDiff(entry, oldFmt, newFmt)
	if !ok {
		t.Fatalf("expected valid Go AST structural diff")
	}
	if len(fd.Hunks) != 0 {
		t.Fatalf("expected 0 structural hunks for formatting/order-only edits, got %d: %+v", len(fd.Hunks), fd.Hunks)
	}

	// Rename, signature change, modified body, and untouched function.
	oldSem := []byte(`package demo

func Keep() int { return 42 }

func OldName(x int) int {
	return x * 2
}

func Greet(name string) string {
	return "hi " + name
}

func Calc(a, b int) int {
	return a + b
}
`)
	newSem := []byte(`package demo

func Keep() int { return 42 }

func NewName(x int) int {
	return x * 2
}

func Greet(name, title string) string {
	return "hi " + title + " " + name
}

func Calc(a, b int) int {
	return a * b
}
`)
	fd2, ok := BuildGoStructuralDiff(entry, oldSem, newSem)
	if !ok {
		t.Fatalf("expected semantic Go AST diff to succeed")
	}
	headers := make([]string, len(fd2.Hunks))
	for i, hk := range fd2.Hunks {
		headers[i] = hk.Header
	}
	joined := strings.Join(headers, "\n")
	if strings.Contains(joined, "Keep") {
		t.Fatalf("expected untouched func Keep omitted, got:\n%s", joined)
	}
	for _, want := range []string{"⇄ renamed func OldName → NewName", "⚡ signature func Greet", "~ modified func Calc"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("expected semantic header %q in:\n%s", want, joined)
		}
	}

	// Invalid Go syntax falls back cleanly (ok == false).
	if _, ok := BuildGoStructuralDiff(entry, []byte("func broken("), newSem); ok {
		t.Fatalf("expected invalid Go syntax to return ok=false")
	}

	// Wholly added files fall back cleanly so every symbol isn't split into its own hunk bar.
	addedEntry := changeset.FileEntry{Path: "pkg/new.go", Status: changeset.StatusAdded}
	if _, ok := BuildGoStructuralDiff(addedEntry, nil, newSem); ok {
		t.Fatalf("expected wholly added Go file to return ok=false")
	}

	// Added import preserves its real source line number instead of hardcoding line 1.
	oldImp := []byte("package demo\n\nimport (\n\t\"fmt\"\n)\n\nfunc F() { fmt.Println() }\n")
	newImp := []byte("package demo\n\nimport (\n\t\"fmt\"\n\t\"strings\"\n)\n\nfunc F() { fmt.Println(strings.TrimSpace(\"\")) }\n")
	fdImp, ok := BuildGoStructuralDiff(entry, oldImp, newImp)
	if !ok || len(fdImp.Hunks) == 0 {
		t.Fatalf("expected import AST hunk, ok=%v hunks=%+v", ok, fdImp.Hunks)
	}
	impHk := fdImp.Hunks[0]
	if impHk.Header != "@@ -0,0 +5,1 @@ ~ imports" || impHk.Lines[0].NewNum != 5 {
		t.Fatalf("expected real import line 5 in header/line, got %+v", impHk)
	}
}

func TestBuildJSONStructuralDiff(t *testing.T) {
	entry := changeset.FileEntry{Path: "config.json", Status: changeset.StatusModified}

	// Key reordering and whitespace changes -> 0 structural hunks.
	oldEq := []byte(`{"b": 2, "a": {"y": true, "x": [1, 2]}}`)
	newEq := []byte("{\n  \"a\": {\n    \"x\": [1, 2],\n    \"y\": true\n  },\n  \"b\": 2\n}\n")
	fd, ok := BuildJSONStructuralDiff(entry, oldEq, newEq)
	if !ok || len(fd.Hunks) != 0 {
		t.Fatalf("expected 0 JSON structural hunks for key-order/format-only edits, got ok=%v hunks=%+v", ok, fd.Hunks)
	}

	// Real changes produce crisp path-level diffs.
	oldJSON := []byte(`{"mode": "unified", "legacy": true, "port": 8080}`)
	newJSON := []byte(`{"mode": "split", "port": 8080, "fast": true}`)
	fd2, ok := BuildJSONStructuralDiff(entry, oldJSON, newJSON)
	if !ok || len(fd2.Hunks) != 1 {
		t.Fatalf("expected 1 JSON structural hunk, got ok=%v hunks=%+v", ok, fd2.Hunks)
	}
	var texts []string
	for _, ln := range fd2.Hunks[0].Lines {
		texts = append(texts, ln.Text)
	}
	joined := strings.Join(texts, "\n")
	for _, want := range []string{"$.fast: true", "$.legacy: true", `$.mode: "unified"`, `$.mode: "split"`} {
		if !strings.Contains(joined, want) {
			t.Fatalf("expected %q in JSON structural diff, got:\n%s", want, joined)
		}
	}

	if _, ok := BuildJSONStructuralDiff(entry, []byte("{bad"), newJSON); ok {
		t.Fatalf("expected invalid JSON to return ok=false")
	}
	if _, ok := BuildJSONStructuralDiff(changeset.FileEntry{Path: "a.json", Status: changeset.StatusAdded}, nil, newJSON); ok {
		t.Fatalf("expected wholly added JSON file to return ok=false")
	}
	if _, ok := BuildJSONStructuralDiff(entry, nil, newJSON); ok {
		t.Fatalf("expected empty oldSrc JSON to return ok=false")
	}
	if _, ok := BuildJSONStructuralDiff(entry, []byte(`{"a":1} trailing`), newJSON); ok {
		t.Fatalf("expected JSON with trailing garbage to return ok=false")
	}
}

func TestGoStructuralDiffMultipleInitsBlankVarsAndPackageChange(t *testing.T) {
	entry := changeset.FileEntry{Path: "pkg/init.go", Status: changeset.StatusModified}
	oldGo := []byte(`package alpha

var _ io.Reader = (*R)(nil)
var _ io.Writer = (*W)(nil)

func init() { register("a") }
func init() { register("b") }
`)
	newGo := []byte(`package alpha

var _ io.Reader = (*R2)(nil)
var _ io.Writer = (*W)(nil)

func init() { register("a_changed") }
func init() { register("b") }
`)
	fd, ok := BuildGoStructuralDiff(entry, oldGo, newGo)
	if !ok || len(fd.Hunks) < 2 {
		t.Fatalf("expected changes in first init() and first var _ to produce >=2 hunks, got ok=%v hunks=%+v", ok, fd.Hunks)
	}
	syms := AnalyzeGoFile("pkg/init.go", oldGo, newGo)
	if len(syms) < 2 {
		t.Fatalf("expected AnalyzeGoFile to detect first init() and first var _ changes, got %+v", syms)
	}
}

func FuzzBuildGoStructuralDiff(f *testing.F) {
	f.Add("package p\nfunc A() int { return 1 }\n", "package p\nfunc B() int { return 1 }\n")
	f.Add("package p\ntype S struct { X int }\n", "package p\ntype S struct { X int64 }\n")
	f.Add("not go code", "")

	entry := changeset.FileEntry{Path: "fuzz.go"}
	f.Fuzz(func(t *testing.T, oldS, newS string) {
		_, _ = BuildGoStructuralDiff(entry, []byte(oldS), []byte(newS))
	})
}

func FuzzBuildJSONStructuralDiff(f *testing.F) {
	f.Add(`{"a":1,"b":[2,3]}`, `{"b":[2,4],"a":1}`)
	f.Add(`{}`, `[]`)
	f.Add(`{invalid`, `null`)

	entry := changeset.FileEntry{Path: "fuzz.json"}
	f.Fuzz(func(t *testing.T, oldS, newS string) {
		_, _ = BuildJSONStructuralDiff(entry, []byte(oldS), []byte(newS))
	})
}

func TestBuildGoStructuralDiffShowsAllGoCommentsCleanly(t *testing.T) {
	entry := changeset.FileEntry{Path: "pkg/comments.go", Status: changeset.StatusModified}

	oldSrc := []byte(`// Package comments tests AST comment fidelity.
package comments

// === Section: Types ===

// Config configures the engine.
type Config struct {
	// Limit in bytes.
	Limit int // max bytes
}

// MaxRetries bounds retries.
const MaxRetries = 3

// Run executes the loop.
func Run(c Config) int {
	// invariant: non-negative limit
	if c.Limit < 0 {
		return 0
	}
	return c.Limit + 1
}
`)

	newSrc := []byte(`// Package comments tests AST comment fidelity and package doc updates.
package comments

// === Section: Core Types ===

// Config configures the engine safely.
type Config struct {
	// Limit in KiB.
	Limit int // max KiB
}

// MaxRetries bounds network retries.
const MaxRetries = 3

// Run executes the bounded loop.
func Run(c Config) int {
	// invariant: strictly positive limit
	if c.Limit <= 0 {
		return 0
	}
	// added inline explanation
	return c.Limit + 1
}
`)

	fd, ok := BuildGoStructuralDiff(entry, oldSrc, newSrc)
	if !ok {
		t.Fatalf("expected Go AST diff to succeed")
	}
	if len(fd.Hunks) == 0 {
		t.Fatalf("expected Go comment + code edits to produce AST hunks, got 0")
	}

	var allLines []string
	for _, hk := range fd.Hunks {
		for _, ln := range hk.Lines {
			allLines = append(allLines, ln.Text)
			// Verify tabs are real tabs (never converted to 4 spaces by go/printer) on indented lines.
			if strings.Contains(ln.Text, "invariant:") && !strings.HasPrefix(ln.Text, "\t") {
				t.Fatalf("expected real leading tab on inline Go comment, got %q", ln.Text)
			}
			// Verify exact real 1-based line number on "// added inline explanation" (line 21 in newSrc).
			if strings.Contains(ln.Text, "// added inline explanation") && ln.NewNum != 21 {
				t.Fatalf("expected real line number 21 for inline comment, got NewNum=%d", ln.NewNum)
			}
		}
	}
	joined := strings.Join(allLines, "\n")
	for _, want := range []string{
		"package doc updates",
		"Section: Core Types",
		"Config configures the engine safely.",
		"Limit in KiB.",
		"max KiB",
		"MaxRetries bounds network retries.",
		"Run executes the bounded loop.",
		"invariant: strictly positive limit",
		"added inline explanation",
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("missing Go comment change %q in AST diff output:\n%s", want, joined)
		}
	}
}
