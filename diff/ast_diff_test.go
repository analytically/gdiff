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

func TestGoStructuralDiffIgnoreComments(t *testing.T) {
	entry := changeset.FileEntry{Path: "pkg/ignore_comments.go", Status: changeset.StatusModified}

	// 1. Comment-only edits (package doc, free banner, type/const/func docs, struct field comments,
	// standalone //, multiline /* ... */, and trailing comment on unchanged code) -> 0 hunks.
	oldCommentOnly := []byte(`// Package sample old doc.
package sample

// === Old Section Banner ===

// Opts old doc.
type Opts struct {
	// Limit old field doc.
	Limit int // old trailing field comment
}

// DefaultLimit old const doc.
const DefaultLimit = 10

// Process old func doc.
func Process(o Opts) int {
	// old single-line comment
	/* old multiline
	   block comment */
	v := o.Limit + DefaultLimit // old trailing note
	return v /* old inline block */ + 1
}
`)
	newCommentOnly := []byte(`// Package sample new doc with extra detail.
// Second package doc line.
package sample

// === New Section Banner ===
// Extra section comment line.

// Opts new doc.
type Opts struct {
	// Limit new field doc.
	Limit int // new trailing field comment
}

// DefaultLimit new const doc.
const DefaultLimit = 10

// Process new func doc.
func Process(o Opts) int {
	// new single-line comment
	// second inline comment line
	/* new multiline
	   updated block comment
	   third line */
	v := o.Limit + DefaultLimit // new trailing note
	return v /* new inline block */ + 1
}
`)

	fdWithComments, ok := BuildStructuralFileDiffWithOptions(entry, oldCommentOnly, newCommentOnly, StructuralOptions{IgnoreComments: false})
	if !ok || len(fdWithComments.Hunks) == 0 {
		t.Fatalf("expected non-empty hunks when IgnoreComments=false, ok=%v hunks=%d", ok, len(fdWithComments.Hunks))
	}

	fdIgnored, ok := BuildStructuralFileDiffWithOptions(entry, oldCommentOnly, newCommentOnly, StructuralOptions{IgnoreComments: true})
	if !ok {
		t.Fatalf("expected BuildStructuralFileDiffWithOptions(IgnoreComments=true) to succeed")
	}
	if len(fdIgnored.Hunks) != 0 || fdIgnored.Entry.Added != 0 || fdIgnored.Entry.Deleted != 0 {
		t.Fatalf("expected 0 hunks and +0/-0 for comment-only Go edits with IgnoreComments=true, got +%d/-%d hunks=%+v",
			fdIgnored.Entry.Added, fdIgnored.Entry.Deleted, fdIgnored.Hunks)
	}

	// 2. Mixed code + comment edits inside a modified function and a renamed function:
	// only real code edits surface, preserving exact 1-based OldNum/NewNum, with all
	// pure-comment edits and trailing-comment-only edits suppressed.
	oldMixed := []byte(`package sample

// Compute v1 doc.
func Compute(x int) int {
	// step 1 old comment
	y := x * 2 // trailing v1
	/* old block
	   comment */
	z := y + 1
	return z
}

// helperOld v1 doc.
func helperOld(a int) int {
	// old helper note
	return a + 5
}
`)
	newMixed := []byte(`package sample

// Compute v2 doc.
// Extra doc line shifting line numbers.
func Compute(x int) int {
	// step 1 new comment
	y := x * 2 // trailing v2
	/* new block
	   comment
	   extra */
	z := y + 10
	// brand new comment after edit
	return z
}

// helperNew v2 doc.
func helperNew(a int) int {
	// new helper note
	return a + 5
}
`)

	fdMixed, ok := BuildGoStructuralDiffWithOptions(entry, oldMixed, newMixed, StructuralOptions{IgnoreComments: true})
	if !ok {
		t.Fatalf("expected mixed Go AST diff with IgnoreComments=true to succeed")
	}
	if len(fdMixed.Hunks) != 2 {
		t.Fatalf("expected 2 hunks (Compute + renamed helper), got %d: %+v", len(fdMixed.Hunks), fdMixed.Hunks)
	}

	var sawCodeDel, sawCodeAdd, sawRenameDel, sawRenameAdd bool
	for _, hk := range fdMixed.Hunks {
		for _, ln := range hk.Lines {
			trimmed := strings.TrimSpace(ln.Text)
			if strings.HasPrefix(trimmed, "//") || strings.HasPrefix(trimmed, "/*") || strings.HasPrefix(trimmed, "*") {
				t.Fatalf("unexpected pure-comment line in IgnoreComments=true hunk %q: %+v", hk.Header, ln)
			}
			if ln.Kind == changeset.LineDelete || ln.Kind == changeset.LineAdd {
				if strings.Contains(ln.Text, "y := x * 2") {
					t.Fatalf("unchanged code line with edited trailing comment should be context, got diff line: %+v", ln)
				}
			}
			if ln.Kind == changeset.LineDelete && strings.Contains(ln.Text, "z := y + 1") {
				sawCodeDel = true
				if ln.OldNum != 9 {
					t.Fatalf("expected OldNum=9 for 'z := y + 1', got %d", ln.OldNum)
				}
			}
			if ln.Kind == changeset.LineAdd && strings.Contains(ln.Text, "z := y + 10") {
				sawCodeAdd = true
				if ln.NewNum != 11 {
					t.Fatalf("expected NewNum=11 for 'z := y + 10', got %d", ln.NewNum)
				}
			}
			if ln.Kind == changeset.LineDelete && strings.Contains(ln.Text, "func helperOld") {
				sawRenameDel = true
				if ln.OldNum != 14 {
					t.Fatalf("expected OldNum=14 for 'func helperOld', got %d", ln.OldNum)
				}
			}
			if ln.Kind == changeset.LineAdd && strings.Contains(ln.Text, "func helperNew") {
				sawRenameAdd = true
				if ln.NewNum != 17 {
					t.Fatalf("expected NewNum=17 for 'func helperNew', got %d", ln.NewNum)
				}
			}
		}
	}
	if !sawCodeDel || !sawCodeAdd || !sawRenameDel || !sawRenameAdd {
		t.Fatalf("missing expected code/rename diff lines: del=%v add=%v renDel=%v renAdd=%v hunks=%+v",
			sawCodeDel, sawCodeAdd, sawRenameDel, sawRenameAdd, fdMixed.Hunks)
	}

	// 3. String literals, rune literals, and multiline raw backtick strings containing
	// "//" and "/* ... */" must NEVER be treated as comments.
	oldLiterals := []byte("package sample\n\nfunc Query() (string, string, rune) {\n\tu := \"https://example.com // v1\"\n\tq := `SELECT 1\n// raw line v1\n/* raw block v1 */\nFROM dual`\n\treturn u, q, '/'\n}\n")
	newLiterals := []byte("package sample\n\nfunc Query() (string, string, rune) {\n\tu := \"https://example.com // v2\"\n\tq := `SELECT 1\n// raw line v2\n/* raw block v2 */\nFROM dual`\n\treturn u, q, '*'\n}\n")

	fdLit, ok := BuildGoStructuralDiffWithOptions(entry, oldLiterals, newLiterals, StructuralOptions{IgnoreComments: true})
	if !ok || len(fdLit.Hunks) == 0 {
		t.Fatalf("expected literal edits containing comment tokens to produce hunks, ok=%v hunks=%+v", ok, fdLit.Hunks)
	}
	var addedLit strings.Builder
	for _, hk := range fdLit.Hunks {
		for _, ln := range hk.Lines {
			if ln.Kind == changeset.LineAdd {
				addedLit.WriteString(ln.Text + "\n")
			}
		}
	}
	for _, want := range []string{"// v2", "// raw line v2", "/* raw block v2 */", "'*'"} {
		if !strings.Contains(addedLit.String(), want) {
			t.Fatalf("expected literal edit %q preserved under IgnoreComments=true, got:\n%s", want, addedLit.String())
		}
	}
}

func TestDetectMovedBlocksIgnoreComments(t *testing.T) {
	files := []changeset.FileDiff{
		{
			Entry:  changeset.FileEntry{Path: "a.go", Status: changeset.StatusModified},
			Loaded: true,
			Hunks: []changeset.Hunk{{
				Lines: []changeset.DiffLine{
					{Kind: changeset.LineDelete, OldNum: 1, Text: "// moved comment 1"},
					{Kind: changeset.LineDelete, OldNum: 2, Text: "// moved comment 2"},
					{Kind: changeset.LineDelete, OldNum: 3, Text: "// moved comment 3"},
					{Kind: changeset.LineDelete, OldNum: 4, Text: "// moved comment 4"},
					{Kind: changeset.LineContext, OldNum: 5, NewNum: 1, Text: "package a"},
					{Kind: changeset.LineDelete, OldNum: 10, Text: "x := computeAlpha()"},
					{Kind: changeset.LineDelete, OldNum: 11, Text: "y := computeBeta(x)"},
					{Kind: changeset.LineDelete, OldNum: 12, Text: "return x + y"},
				},
			}},
		},
		{
			Entry:  changeset.FileEntry{Path: "b.go", Status: changeset.StatusModified},
			Loaded: true,
			Hunks: []changeset.Hunk{{
				Lines: []changeset.DiffLine{
					{Kind: changeset.LineAdd, NewNum: 1, Text: "// moved comment 1"},
					{Kind: changeset.LineAdd, NewNum: 2, Text: "// moved comment 2"},
					{Kind: changeset.LineAdd, NewNum: 3, Text: "// moved comment 3"},
					{Kind: changeset.LineAdd, NewNum: 4, Text: "// moved comment 4"},
					{Kind: changeset.LineContext, OldNum: 1, NewNum: 5, Text: "package b"},
					{Kind: changeset.LineAdd, NewNum: 20, Text: "x := computeAlpha()"},
					{Kind: changeset.LineAdd, NewNum: 21, Text: "y := computeBeta(x)"},
					{Kind: changeset.LineAdd, NewNum: 22, Text: "return x + y"},
				},
			}},
		},
	}

	allMoved := DetectMovedBlocksOpts(files, 3, false)
	if len(allMoved) != 2 {
		t.Fatalf("expected 2 moved blocks when ignoreComments=false, got %d: %+v", len(allMoved), allMoved)
	}
	codeOnlyMoved := DetectMovedBlocksOpts(files, 3, true)
	if len(codeOnlyMoved) != 1 || !strings.Contains(codeOnlyMoved[0].Preview, "computeAlpha") {
		t.Fatalf("expected only real code moved block when ignoreComments=true, got %+v", codeOnlyMoved)
	}
}

func TestGoDirectivesSurviveCommentFilter(t *testing.T) {
	entry := changeset.FileEntry{Path: "f.go", Status: changeset.StatusModified}
	source := func(v string) []byte {
		return []byte("//go:build " + v + "\n\n// Package p " + v + " doc.\npackage p\nimport _ \"embed\"\n// Docs " + v + "\n//go:embed " + v + ".txt\nvar x string\n// More " + v + "\nfunc F(){}\n")
	}
	fd, ok := BuildGoStructuralDiffWithOptions(entry, source("one"), source("two"), StructuralOptions{IgnoreComments: true})
	if !ok || fd.Entry.Added != 2 || fd.Entry.Deleted != 2 {
		t.Fatalf("expected just the two directive edits, got +%d -%d", fd.Entry.Added, fd.Entry.Deleted)
	}
}
