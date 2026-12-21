package tui

import (
	"strings"
	"testing"

	"github.com/analytically/gdiff/core/changeset"
	"github.com/analytically/gdiff/diff"
	"github.com/gdamore/tcell/v2"
)

func TestWhitespaceFormattingAcrossModesAndAST(t *testing.T) {
	goOld := []byte("package demo\n\nfunc calc(a int) int {\n\treturn a + 1\n}\n")
	goNew := []byte("package demo\n\nfunc calc(a int) int {\n\treturn a + 2\n}\n")
	goPatch := []byte("diff --git a/demo.go b/demo.go\n--- a/demo.go\n+++ b/demo.go\n@@ -2,4 +2,4 @@\n \n func calc(a int) int {\n-\treturn a + 1\n+\treturn a + 2\n }\n")

	longGoOld := []byte("package demo\n\nfunc longFn(a int) int {\n\tx := \"alpha beta gamma delta epsilon zeta eta theta iota kappa lambda mu nu\"\n\treturn len(x) + a\n}\n")
	longGoNew := []byte("package demo\n\nfunc longFn(a int) int {\n\tx := \"alpha beta gamma delta epsilon zeta eta theta iota kappa lambda mu xi\"\n\treturn len(x) + a\n}\n")
	longGoPatch := []byte("diff --git a/long.go b/long.go\n--- a/long.go\n+++ b/long.go\n@@ -2,4 +2,4 @@\n \n func longFn(a int) int {\n-\tx := \"alpha beta gamma delta epsilon zeta eta theta iota kappa lambda mu nu\"\n+\tx := \"alpha beta gamma delta epsilon zeta eta theta iota kappa lambda mu xi\"\n \treturn len(x) + a\n }\n")

	modes := []changeset.DiffMode{changeset.ModeUnified, changeset.ModeSplit, changeset.ModeSmart}
	for _, mode := range modes {
		for _, showWS := range []bool{false, true} {
			for _, wrap := range []bool{false, true} {
				for _, astOn := range []bool{false, true} {
					name := mode.String()
					if showWS {
						name += "/ws"
					} else {
						name += "/nows"
					}
					if wrap {
						name += "/wrap"
					} else {
						name += "/nowrap"
					}
					if astOn {
						name += "/ast"
					} else {
						name += "/plain"
					}
					t.Run(name, func(t *testing.T) {
						sim := tcell.NewSimulationScreen("UTF-8")
						if err := sim.Init(); err != nil {
							t.Fatal(err)
						}
						defer sim.Fini()
						const w, h = 120, 26
						if wrap {
							sim.SetSize(72, h)
						} else {
							sim.SetSize(w, h)
						}
						screenW, screenH := sim.Size()

						app := New(changeset.Options{
							Mode:            mode,
							Theme:           "github-dark-default",
							LineNumbers:     true,
							HunkHeaders:     true,
							TabWidth:        4,
							ShowWhitespaces: showWS,
							Wrap:            wrap,
							Structural:      astOn,
						})
						app.screen = sim
						app.width, app.height = screenW, screenH

						entry := changeset.FileEntry{Index: 0, Path: "demo.go", Status: changeset.StatusModified, Added: 1, Deleted: 1}
						patch := goPatch
						oldSrc, newSrc := goOld, goNew
						if wrap {
							entry.Path = "long.go"
							patch = longGoPatch
							oldSrc, newSrc = longGoOld, longGoNew
						}
						app.applyEntries([]changeset.FileEntry{entry})
						app.onPatchLoaded(0, diff.ParseSingleFile(patch, entry))
						if astOn {
							if sfd, ok := diff.BuildGoStructuralDiff(entry, oldSrc, newSrc); ok {
								app.onStructuralLoaded(0, sfd, true)
							} else {
								t.Fatalf("expected Go AST diff to succeed")
							}
						}
						app.render()
						frame := readSimScreen(sim, screenW, screenH)

						// Verify tab/space markers match ShowWhitespaces across every combination.
						if showWS {
							if !strings.ContainsRune(frame, '→') {
								t.Fatalf("expected tab marker '→' when ShowWhitespaces=true, got:\n%s", frame)
							}
							if !strings.ContainsRune(frame, '·') {
								t.Fatalf("expected space marker '·' when ShowWhitespaces=true, got:\n%s", frame)
							}
							// Trailing right-edge padding past end of code line must never leak '·'.
							for r := topBodyY; r < screenH-1; r++ {
								row := readSimRow(sim, r, screenW)
								if strings.HasSuffix(row, "··") {
									t.Fatalf("row %d leaked space marker into trailing padding: %q", r, row)
								}
							}
						} else {
							if strings.ContainsRune(frame, '→') {
								t.Fatalf("unexpected tab marker '→' when ShowWhitespaces=false, got:\n%s", frame)
							}
						}

						// In wrapped mode, verify the second half of the long string still renders.
						if wrap && !strings.Contains(frame, "kappa") {
							t.Fatalf("expected wrapped continuation text 'kappa' visible, got:\n%s", frame)
						}
					})
				}
			}
		}
	}
}

func TestIgnoreModeBadgesStayDistinctFromShowWhitespaces(t *testing.T) {
	cases := []struct {
		mode changeset.IgnoreMode
		want string
	}{
		{changeset.IgnoreNone, ""},
		{changeset.IgnoreTrimWhitespace, "trim"},
		{changeset.IgnoreWhitespace, "ign-ws"},
		{changeset.IgnoreWhitespaceEmpty, "ign-ws+blank"},
		{changeset.IgnoreImportsFormat, "no-imp+fmt"},
	}
	for _, tc := range cases {
		if got := tc.mode.Badge(); got != tc.want {
			t.Errorf("IgnoreMode(%q).Badge() = %q, want %q", tc.mode, got, tc.want)
		}
	}
}
