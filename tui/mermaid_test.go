package tui

import (
	"context"
	"strings"
	"testing"

	"github.com/analytically/gdiff/core/changeset"
	"github.com/analytically/gdiff/core/config"
	"github.com/analytically/gdiff/diff"
	"github.com/gdamore/tcell/v2"
)

func TestHideMermaidDiffToggle(t *testing.T) {
	app := New(changeset.Options{
		Mode:        changeset.ModeUnified,
		ShowSidebar: false,
		LineNumbers: true,
		HunkHeaders: true,
		TabWidth:    4,
		Theme:       "tokyo-night",
	})
	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatal(err)
	}
	defer sim.Fini()
	sim.SetSize(100, 24)
	app.screen = sim
	app.width, app.height = 100, 24

	patch := []byte(`diff --git a/docs/arch.md b/docs/arch.md
--- a/docs/arch.md
+++ b/docs/arch.md
@@ -1,3 +1,9 @@
 # Architecture
 
+` + "```mermaid" + `
+flowchart LR
+  A[Client] --> B[Server]
+` + "```" + `
+
 After diagram
`)
	e := changeset.FileEntry{Index: 0, Path: "docs/arch.md", Status: changeset.StatusModified, Added: 6}
	app.applyEntries([]changeset.FileEntry{e})
	app.onPatchLoaded(0, diff.ParseSingleFile(patch, e))

	// Initially shown.
	app.render()
	shown := readSimScreen(sim, 100, 24)
	if !strings.Contains(shown, "flowchart LR") {
		t.Fatalf("expected mermaid source visible by default, got:\n%s", shown)
	}

	// Toggle hidden with 'M'.
	app.handleKey(context.Background(), tcell.NewEventKey(tcell.KeyRune, 'M', tcell.ModNone))
	app.render()
	hidden := readSimScreen(sim, 100, 24)
	if strings.Contains(hidden, "flowchart LR") || !strings.Contains(hidden, "mermaid diagram hidden") {
		t.Fatalf("expected mermaid diagram collapsed, got:\n%s", hidden)
	}
	if !strings.Contains(hidden, "After diagram") {
		t.Fatalf("expected surrounding markdown lines preserved, got:\n%s", hidden)
	}

	// Toggle back on with 'M'.
	app.handleKey(context.Background(), tcell.NewEventKey(tcell.KeyRune, 'M', tcell.ModNone))
	app.render()
	restored := readSimScreen(sim, 100, 24)
	if !strings.Contains(restored, "flowchart LR") {
		t.Fatalf("expected mermaid source restored, got:\n%s", restored)
	}
}

func TestHideMermaidMidDiagramHunkHeader(t *testing.T) {
	patch := []byte("diff --git a/README.md b/README.md\n" +
		"--- a/README.md\n+++ b/README.md\n" +
		"@@ -186,4 +186,6 @@ flowchart TD\n" +
		" f_checkpoint_go --> d_core_event\n" +
		"+f_row_go[\"row.go\"]\n" +
		"+pkg_cep --> f_row_go\n" +
		" f_rules_go[\"rules.go\"]\n" +
		"@@ -200,3 +202,3 @@ classDiagram\n" +
		"-Foo --> Bar\n" +
		"+Foo --> Baz\n" +
		" class Baz\n" +
		"@@ -220,3 +222,3 @@ flowchart TD\n" +
		"+A --> B\n" +
		" ```\n" +
		" After closing fence\n" +
		"@@ -250,2 +252,2 @@ graph theory notes\n" +
		"-prose line\n" +
		"+updated prose line\n")
	e := changeset.FileEntry{Index: 0, Path: "README.md", Status: changeset.StatusModified, Added: 4, Deleted: 2}
	raw := diff.ParseSingleFile(patch, e)
	filtered, hidden := hideMermaidInFileDiff(&raw)
	if hidden != 3 {
		t.Fatalf("expected 3 hidden mermaid hunk blocks, got %d", hidden)
	}
	if len(filtered.Hunks[0].Lines) != 1 || !strings.Contains(filtered.Hunks[0].Lines[0].Text, "mermaid diagram hidden") {
		t.Fatalf("expected hunk 0 collapsed, got %+v", filtered.Hunks[0].Lines)
	}
	if filtered.Hunks[0].Lines[0].Kind != changeset.LineAdd {
		t.Fatalf("expected hunk 0 placeholder to preserve add kind, got %v", filtered.Hunks[0].Lines[0].Kind)
	}
	if len(filtered.Hunks[1].Lines) != 1 || !strings.Contains(filtered.Hunks[1].Lines[0].Text, "mermaid diagram hidden") {
		t.Fatalf("expected classDiagram hunk 1 collapsed, got %+v", filtered.Hunks[1].Lines)
	}
	if len(filtered.Hunks[2].Lines) != 2 || !strings.Contains(filtered.Hunks[2].Lines[1].Text, "After closing fence") {
		t.Fatalf("expected prose after closing fence preserved in hunk 2, got %+v", filtered.Hunks[2].Lines)
	}
	if len(filtered.Hunks[3].Lines) != 2 || !strings.Contains(filtered.Hunks[3].Lines[1].Text, "updated prose line") {
		t.Fatalf("expected non-mermaid prose hunk 3 untouched, got %+v", filtered.Hunks[3].Lines)
	}
}

func TestHideGoImportsDiffToggle(t *testing.T) {
	app := New(changeset.Options{
		Mode:        changeset.ModeUnified,
		ShowSidebar: false,
		LineNumbers: true,
		HunkHeaders: true,
		TabWidth:    4,
		Theme:       "tokyo-night",
	})
	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatal(err)
	}
	defer sim.Fini()
	sim.SetSize(100, 24)
	app.screen = sim
	app.width, app.height = 100, 24

	patch := []byte(`diff --git a/pkg/main.go b/pkg/main.go
--- a/pkg/main.go
+++ b/pkg/main.go
@@ -1,7 +1,9 @@
 package pkg
 
 import (
 	"fmt"
+	"os"
+	"strings"
 )
 
 func Run() { fmt.Println("hi") }
`)
	e := changeset.FileEntry{Index: 0, Path: "pkg/main.go", Status: changeset.StatusModified, Added: 2}
	app.applyEntries([]changeset.FileEntry{e})
	app.onPatchLoaded(0, diff.ParseSingleFile(patch, e))

	app.render()
	shown := readSimScreen(sim, 100, 24)
	if !strings.Contains(shown, `"strings"`) {
		t.Fatalf("expected Go imports visible by default, got:\n%s", shown)
	}

	app.handleKey(context.Background(), tcell.NewEventKey(tcell.KeyRune, 'I', tcell.ModNone))
	app.render()
	hidden := readSimScreen(sim, 100, 24)
	if strings.Contains(hidden, `"strings"`) || !strings.Contains(hidden, "only Go import changes") {
		t.Fatalf("expected import-only file collapsed to clean message, got:\n%s", hidden)
	}

	app.handleKey(context.Background(), tcell.NewEventKey(tcell.KeyRune, 'I', tcell.ModNone))
	app.render()
	restored := readSimScreen(sim, 100, 24)
	if !strings.Contains(restored, `"strings"`) {
		t.Fatalf("expected Go imports restored, got:\n%s", restored)
	}
}

func TestOptionPersistenceOnToggle(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	app := New(changeset.Options{
		Mode:         changeset.ModeSplit,
		PersistPrefs: true,
		Theme:        "tokyo-night",
	})
	app.toggleHideMermaid()
	app.toggleHideGoImports()
	app.setMode(changeset.ModeSmart)

	got := config.LoadPreferences()
	if got.HideMermaid == nil || !*got.HideMermaid {
		t.Fatalf("expected HideMermaid persisted true, got %+v", got.HideMermaid)
	}
	if got.HideGoImports == nil || !*got.HideGoImports {
		t.Fatalf("expected HideGoImports persisted true, got %+v", got.HideGoImports)
	}
	if got.Mode != "smart" {
		t.Fatalf("expected Mode='smart' persisted, got %q", got.Mode)
	}
}

func TestHideMermaidDoesNotJumpBetweenFilesInDiffMode(t *testing.T) {
	app := New(changeset.Options{
		Mode:        changeset.ModeUnified,
		ShowSidebar: true,
		LineNumbers: true,
		HunkHeaders: true,
		TabWidth:    4,
		Theme:       "github-dark-default",
	})
	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatal(err)
	}
	defer sim.Fini()
	sim.SetSize(120, 18)
	app.screen = sim
	app.width, app.height = 120, 18

	var md0 strings.Builder
	md0.WriteString("diff --git a/0_arch.md b/0_arch.md\n--- a/0_arch.md\n+++ b/0_arch.md\n@@ -1,2 +1,38 @@\n # Arch\n+```mermaid\n+flowchart TD\n")
	for i := range 32 {
		md0.WriteString("+  N" + itoa(i) + " --> N" + itoa(i+1) + "\n")
	}
	md0.WriteString("+```\n Tail\n")

	var md1 strings.Builder
	md1.WriteString("diff --git a/1_ecs.md b/1_ecs.md\n--- a/1_ecs.md\n+++ b/1_ecs.md\n@@ -1,2 +1,28 @@\n # ECS\n+```mermaid\n+flowchart LR\n")
	for i := range 20 {
		md1.WriteString("+  E" + itoa(i) + " --> E" + itoa(i+1) + "\n")
	}
	md1.WriteString("+```\n+## See Also\n+- link one\n+- link two\n")

	var go2 strings.Builder
	go2.WriteString("diff --git a/2_nfa.go b/2_nfa.go\n--- a/2_nfa.go\n+++ b/2_nfa.go\n@@ -1,1 +1,25 @@\n package ecs\n")
	for i := range 24 {
		go2.WriteString("+var Line" + itoa(i) + " = " + itoa(i) + "\n")
	}

	var go3 strings.Builder
	go3.WriteString("diff --git a/3_tail.go b/3_tail.go\n--- a/3_tail.go\n+++ b/3_tail.go\n@@ -1,1 +1,25 @@\n package ecs\n")
	for i := range 24 {
		go3.WriteString("+var Tail" + itoa(i) + " = " + itoa(i) + "\n")
	}

	entries := []changeset.FileEntry{
		{Index: 0, Path: "0_arch.md", Status: changeset.StatusModified, Added: 36},
		{Index: 1, Path: "1_ecs.md", Status: changeset.StatusModified, Added: 26},
		{Index: 2, Path: "2_nfa.go", Status: changeset.StatusModified, Added: 24},
		{Index: 3, Path: "3_tail.go", Status: changeset.StatusModified, Added: 24},
	}
	app.applyEntries(entries)
	app.onPatchLoaded(0, diff.ParseSingleFile([]byte(md0.String()), entries[0]))
	app.onPatchLoaded(1, diff.ParseSingleFile([]byte(md1.String()), entries[1]))
	app.onPatchLoaded(2, diff.ParseSingleFile([]byte(go2.String()), entries[2]))
	app.onPatchLoaded(3, diff.ParseSingleFile([]byte(go3.String()), entries[3]))

	// 1) Viewing 2_nfa.go at local offset 4: toggling HideMermaid ON and OFF must NOT jump to 3_tail.go or 1_ecs.md!
	app.scrollY = app.layout.offsets[2] + 4
	app.render()
	if got := app.activeFileIdx(); got != 2 {
		t.Fatalf("precondition: expected activeFileIdx=2, got %d", got)
	}
	app.toggleHideMermaid()
	app.render()
	if got := app.activeFileIdx(); got != 2 || app.scrollY != app.layout.offsets[2]+4 {
		t.Fatalf("enabling HideMermaid jumped away from 2_nfa.go: active=%d scrollY=%d wantScrollY=%d",
			got, app.scrollY, app.layout.offsets[2]+4)
	}
	app.toggleHideMermaid()
	app.render()
	if got := app.activeFileIdx(); got != 2 || app.scrollY != app.layout.offsets[2]+4 {
		t.Fatalf("disabling HideMermaid jumped away from 2_nfa.go: active=%d scrollY=%d wantScrollY=%d",
			got, app.scrollY, app.layout.offsets[2]+4)
	}

	// 2) Viewing the bottom "## See Also" lines of 1_ecs.md: enabling HideMermaid must stay in 1_ecs.md (never spill into 2_nfa.go).
	app.scrollY = app.layout.offsets[1] + app.slots[1].rowCount - 3
	app.render()
	if got := app.activeFileIdx(); got != 1 {
		t.Fatalf("precondition: expected activeFileIdx=1, got %d", got)
	}
	app.toggleHideMermaid()
	app.render()
	if got := app.activeFileIdx(); got != 1 {
		t.Fatalf("enabling HideMermaid at bottom of 1_ecs.md spilled into file %d (scrollY=%d offset2=%d)",
			got, app.scrollY, app.layout.offsets[2])
	}

	// 3) Hunk jump ']' skips 0_arch.md (whose only + lines are hidden Mermaid) and lands on 1_ecs.md ("## See Also").
	app.scrollY = 0
	app.jumpHunk(1)
	if got := app.activeFileIdx(); got != 1 {
		t.Fatalf("expected ']' with HideMermaid=true to skip Mermaid-only 0_arch.md and land on file 1, got file %d", got)
	}

	// 4) Lazy onPatchLoaded while scrolled inside an unloaded Mermaid-heavy file must NOT catapult into downstream files.
	lazyApp := New(changeset.Options{
		Mode:        changeset.ModeUnified,
		ShowSidebar: true,
		HideMermaid: true,
		LineNumbers: true,
		HunkHeaders: true,
		Theme:       "github-dark-default",
	})
	lazyApp.screen = sim
	lazyApp.width, lazyApp.height = 120, 18
	lazyEntries := []changeset.FileEntry{
		{Index: 0, Path: "0_arch.md", Status: changeset.StatusModified, Added: 90, Deleted: 90},
		{Index: 1, Path: "2_nfa.go", Status: changeset.StatusModified, Added: 24},
		{Index: 2, Path: "3_tail.go", Status: changeset.StatusModified, Added: 24},
	}
	lazyApp.applyEntries(lazyEntries)
	// User scrolls 40 rows into unloaded 0_arch.md (estimated ~183 rows) before patch loads.
	lazyApp.scrollY = 40
	lazyApp.onPatchLoaded(0, diff.ParseSingleFile([]byte(md0.String()), lazyEntries[0]))
	if got := lazyApp.activeFileIdx(); got != 0 {
		t.Fatalf("lazy load of collapsed Mermaid file catapulted from file 0 into file %d (scrollY=%d)", got, lazyApp.scrollY)
	}
}

func TestHideMermaidInterleavedDeleteAddAndHeadingHunk(t *testing.T) {
	// 1) Interleaved -``` followed by +new_edge and +``` in the same hunk must NOT leak + lines.
	// 2) Mid-diagram hunk with Markdown section header "@@ -103,5 +103,7 @@ ## Imports" (instead of "flowchart TD")
	//    and Mermaid edges + closing ``` must also be recognized and hidden cleanly.
	patch := []byte("diff --git a/README.md b/README.md\n" +
		"--- a/README.md\n+++ b/README.md\n" +
		"@@ -10,6 +10,6 @@\n" +
		" ```mermaid\n" +
		" flowchart TD\n" +
		"-    A --> B\n" +
		"-```\n" +
		"+    A --> C\n" +
		"+```\n" +
		" After first block\n" +
		"@@ -103,5 +103,7 @@ ## Imports\n" +
		"     pkg_cep_pattern_ecs --> f_ecs_go\n" +
		"+    f_nfa_go[\"nfa.go\"]\n" +
		"+    pkg_cep_pattern_ecs --> f_nfa_go\n" +
		"     stdlib[\"stdlib only\"]\n" +
		" ```\n" +
		" <!-- readme-graphs:end imports -->\n")
	e := changeset.FileEntry{Index: 0, Path: "README.md", Status: changeset.StatusModified, Added: 4, Deleted: 2}
	raw := diff.ParseSingleFile(patch, e)
	filtered, hidden := hideMermaidInFileDiff(&raw)
	if hidden < 2 {
		t.Fatalf("expected both mermaid hunks collapsed (hidden>=2), got hidden=%d hunks=%+v", hidden, filtered.Hunks)
	}
	for hi, hk := range filtered.Hunks {
		for _, ln := range hk.Lines {
			if strings.Contains(ln.Text, "A --> C") || strings.Contains(ln.Text, "pkg_cep_pattern_ecs --> f_nfa_go") || strings.TrimSpace(ln.Text) == "```" {
				t.Fatalf("mermaid line leaked in hunk %d: %+v", hi, hk.Lines)
			}
		}
	}
}

func TestHideGoImportsOnlyHidesChangedImportsNotUnchangedContext(t *testing.T) {
	newApp := func() (*App, tcell.SimulationScreen) {
		app := New(changeset.Options{
			Mode:            changeset.ModeUnified,
			ShowSidebar:     false,
			HideGoImports:   true,
			ShowWhitespaces: true,
			LineNumbers:     true,
			HunkHeaders:     true,
			TabWidth:        4,
			Theme:           "github-dark-default",
		})
		sim := tcell.NewSimulationScreen("UTF-8")
		if err := sim.Init(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { sim.Fini() })
		sim.SetSize(110, 26)
		app.screen = sim
		app.width, app.height = 110, 26
		return app, sim
	}

	t.Run("unchanged_import_context_stays_untouched", func(t *testing.T) {
		app, sim := newApp()
		patch := []byte(`diff --git a/cep/ir/simplify.go b/cep/ir/simplify.go
--- a/pkg/ir/normalize.go
+++ b/pkg/ir/normalize.go
@@ -2,8 +2,9 @@ package ir
 
 import "math"
 
-// Normalize performs safe rewrites.
+// NormalizeExpr performs safe rewrites
+// before type checking.
 func NormalizeExpr() float64 { return math.Pi }
`)
		e := changeset.FileEntry{Index: 0, Path: "pkg/ir/normalize.go", Status: changeset.StatusModified, Added: 2, Deleted: 1}
		app.applyEntries([]changeset.FileEntry{e})
		app.onPatchLoaded(0, diff.ParseSingleFile(patch, e))
		app.render()

		frame := readSimScreen(sim, 110, 26)
		if !strings.Contains(frame, `import·"math"`) && !strings.Contains(frame, `import "math"`) {
			t.Fatalf("unchanged import context should NOT be hidden:\n%s", frame)
		}
		if strings.Contains(frame, "import line hidden") || strings.Contains(frame, "import lines hidden") {
			t.Fatalf("must never show pointless 'Go import line hidden' placeholder on unchanged import:\n%s", frame)
		}
		if !strings.Contains(frame, "NormalizeExpr") {
			t.Fatalf("expected non-import diff preserved:\n%s", frame)
		}
	})

	t.Run("mixed_hunk_strips_only_changed_import_lines_without_placeholder", func(t *testing.T) {
		app, sim := newApp()
		patch := []byte(`diff --git a/pkg/mixed.go b/pkg/mixed.go
--- a/pkg/mixed.go
+++ b/pkg/mixed.go
@@ -1,10 +1,11 @@
 package pkg
 
 import (
 	"fmt"
-	"io"
+	"os"
+	"strings"
 )
 
-func Run() { fmt.Println("old") }
+func Run() { fmt.Println("new") }
`)
		e := changeset.FileEntry{Index: 0, Path: "pkg/mixed.go", Status: changeset.StatusModified, Added: 3, Deleted: 2}
		app.applyEntries([]changeset.FileEntry{e})
		app.onPatchLoaded(0, diff.ParseSingleFile(patch, e))
		app.render()

		frame := readSimScreen(sim, 110, 26)
		for _, hiddenImport := range []string{`"io"`, `"os"`, `"strings"`, "import line"} {
			if strings.Contains(frame, hiddenImport) {
				t.Fatalf("expected changed import %q hidden in mixed hunk:\n%s", hiddenImport, frame)
			}
		}
		if !strings.Contains(frame, `"fmt"`) || !strings.Contains(frame, `"new"`) {
			t.Fatalf("expected unchanged import context and func Run() diff preserved:\n%s", frame)
		}
	})

	t.Run("import_only_hunks_and_mid_block_import_hunks_drop_cleanly", func(t *testing.T) {
		app, sim := newApp()
		patch := []byte(`diff --git a/pkg/multi.go b/pkg/multi.go
--- a/pkg/multi.go
+++ b/pkg/multi.go
@@ -1,7 +1,8 @@
 package pkg
 
 import (
 	"bytes"
+	"context"
 	"fmt"
@@ -22,5 +23,6 @@
 	"github.com/example/app/core/bus"
+	"github.com/example/app/core/metrics"
 	"github.com/example/app/core/time"
 )
@@ -80,4 +82,4 @@ func Execute() int {
 	x := 1
-	return x
+	return x + 1
 }
`)
		e := changeset.FileEntry{Index: 0, Path: "pkg/multi.go", Status: changeset.StatusModified, Added: 3, Deleted: 1}
		app.applyEntries([]changeset.FileEntry{e})
		app.onPatchLoaded(0, diff.ParseSingleFile(patch, e))
		if len(app.slots[0].diff.Hunks) != 1 {
			t.Fatalf("expected both import-only hunks dropped leaving 1 code hunk, got %d hunks: %+v",
				len(app.slots[0].diff.Hunks), app.slots[0].diff.Hunks)
		}
		app.render()
		frame := readSimScreen(sim, 110, 26)
		if strings.Contains(frame, `"context"`) || strings.Contains(frame, `core/metrics`) {
			t.Fatalf("expected import-only hunks omitted from display:\n%s", frame)
		}
		if !strings.Contains(frame, "return·x·+·1") && !strings.Contains(frame, "return x + 1") {
			t.Fatalf("expected code hunk at line 80 displayed:\n%s", frame)
		}
	})

	t.Run("ast_mode_single_import_hunk_also_hidden", func(t *testing.T) {
		astFD, ok := diff.BuildGoStructuralDiff(
			changeset.FileEntry{Path: "pkg/ast.go", Status: changeset.StatusModified},
			[]byte("package pkg\n\nimport \"fmt\"\n\nfunc Run() { fmt.Println(1) }\n"),
			[]byte("package pkg\n\nimport (\n\t\"fmt\"\n\t\"os\"\n)\n\nfunc Run() { fmt.Println(2) }\n"),
		)
		if !ok {
			t.Fatalf("expected BuildGoStructuralDiff ok")
		}
		filtered, hidden := hideGoImportsInFileDiff(&astFD)
		if hidden != 1 || len(filtered.Hunks) != 1 || strings.Contains(filtered.Hunks[0].Header, "~ imports") {
			t.Fatalf("expected 1-line AST '~ imports' hunk dropped leaving only func Run hunk: hidden=%d hunks=%+v",
				hidden, filtered.Hunks)
		}
	})
}
