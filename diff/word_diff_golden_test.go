package diff

import (
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"

	"github.com/analytically/gdiff/core/changeset"
)

// assertWordDiffInvariants enforces the structural contracts that prevent
// regressions across both golden cases and FuzzComputeWordDiff.
func assertWordDiffInvariants(t *testing.T, oldText, newText string, oldSpans, newSpans []changeset.Span) {
	t.Helper()
	checkSide := func(side, text string, spans []changeset.Span) {
		prevEnd := 0
		validUTF8 := utf8.ValidString(text)
		for i, sp := range spans {
			if sp.Start < 0 || sp.End <= sp.Start || sp.End > len(text) {
				t.Fatalf("%s span[%d] out of bounds %+v for len=%d text=%q", side, i, sp, len(text), text)
			}
			if i > 0 && sp.Start < prevEnd {
				t.Fatalf("%s span[%d] overlaps previous end=%d: %+v text=%q", side, i, prevEnd, sp, text)
			}
			sub := text[sp.Start:sp.End]
			if !isAllSpace(sub) {
				first, _ := utf8.DecodeRuneInString(sub)
				last, _ := utf8.DecodeLastRuneInString(sub)
				if unicode.IsSpace(first) || unicode.IsSpace(last) {
					t.Fatalf("%s span[%d] has leading/trailing whitespace %q in %q", side, i, sub, text)
				}
			}
			if validUTF8 && !utf8.ValidString(sub) {
				t.Fatalf("%s span[%d] splits UTF-8 sequence: %q in %q", side, i, sub, text)
			}
			prevEnd = sp.End
		}
	}
	checkSide("old", oldText, oldSpans)
	checkSide("new", newText, newSpans)
}

func TestWordDiffGoldenCases(t *testing.T) {
	type tc struct {
		name     string
		oldText  string
		newText  string
		wantOld  []string
		wantNew  []string
		checkNil bool // expect nil/nil
	}
	cases := []tc{
		// Identical & whitespace-only (GitHub highlights added/removed alignment spaces).
		{name: "identical", oldText: "return err", newText: "return err", checkNil: true},
		{name: "gofmt struct align", oldText: "mu    sync.Mutex", newText: "mu             sync.Mutex", wantNew: []string{"         "}},
		{name: "indent shift only", oldText: "  return 1", newText: "\t\treturn 1", wantOld: []string{"  "}, wantNew: []string{"\t\t"}},
		{name: "trailing space only", oldText: "hello world", newText: "hello world   ", wantNew: []string{"   "}},
		{name: "mixed blank padding", oldText: "dirty map[uint16]string", newText: "dirty      map[uint16]string", wantNew: []string{"     "}},

		// Whole-word / number boundary snapping (diff-match-patch / GitHub style).
		{name: "whole number 25->27", oldText: "25 packages import it", newText: "27 packages import it", wantOld: []string{"25"}, wantNew: []string{"27"}},
		{name: "whole number 20->22", oldText: "with 20 more behind them.", newText: "with 22 more behind them.", wantOld: []string{"20"}, wantNew: []string{"22"}},
		{name: "semver patch", oldText: "version = 1.2.3", newText: "version = 1.2.4", wantOld: []string{"3"}, wantNew: []string{"4"}},
		{name: "identifier prefix shared", oldText: "cfg.Timeout", newText: "cfg.Timeouter", wantOld: []string{"Timeout"}, wantNew: []string{"Timeouter"}},
		{name: "identifier suffix shared", oldText: "return oldHandler(ctx)", newText: "return newHandler(ctx)", wantOld: []string{"oldHandler"}, wantNew: []string{"newHandler"}},

		// Boundary whitespace trimming (never highlight leading/trailing ·).
		{name: "pure word insert", oldText: "the others against in-test machines", newText: "the others only against in-test machines", wantNew: []string{"only"}},
		{name: "pure word delete", oldText: "keep only this token", newText: "keep this token", wantOld: []string{"only"}},
		{name: "lead space in insert", oldText: "ch_lifecycle replays against the real cep.Engine, the others against in-test machines", newText: "ch_lifecycle, inbox and parallel replay against the real code, the others only against in-test machines", wantNew: []string{", inbox and parallel replay", "code", "only"}},

		// Coalescing across accidental space / comma / slash matches.
		{name: "inserted phrase spaces", oldText: "ch_lifecycle replays against the repo", newText: "ch_lifecycle, inbox and parallel replays against the repo", wantNew: []string{", inbox and parallel"}},
		{name: "brace list comma", oldText: "VERIFICATION.md; per-model test, The model index, harness, running instructions, rules, and overview live in core", newText: "VERIFICATION.md; per-model test, and cep/quint/{inbox,parallel} against both. rules, and overview live in core", wantOld: []string{"The model index, harness, running instructions,"}, wantNew: []string{"and cep/quint/{inbox,parallel} against both."}},
		{name: "path slash", oldText: "See the full syntax reference in docs/old/guide and more details here", newText: "See the full syntax reference in acme-org/design and more details here", wantOld: []string{"docs/old/guide"}, wantNew: []string{"acme-org/design"}},

		// Separate pills preserved across unchanged code tokens.
		{name: "two distinct go params", oldText: "func foo(a int) error", newText: "func bar(a string) error", wantOld: []string{"foo", "int"}, wantNew: []string{"bar", "string"}},
		{name: "two distinct assignments", oldText: "a = 1, b = 2", newText: "a = 9, b = 8", wantOld: []string{"1", "2"}, wantNew: []string{"9", "8"}},
		{name: "asm register comment rhs edit", oldText: "//   Y8  = signBit (0x80000000)", newText: "//   Y8  = expC2", wantOld: []string{"signBit (0x80000000)"}, wantNew: []string{"expC2"}},
		{name: "markdown path and line range", oldText: "State type: `core/llm/types.go:817-833`. Not persisted; mapped from provider status on each poll.", newText: "State type: `core/llm/batch.go:9`. Not persisted; mapped from provider status on each poll.", wantOld: []string{"types", "817-833"}, wantNew: []string{"batch", "9"}},

		// Unrelated lines suppressed vs strong-anchor rewritten sentences preserved.
		{name: "unrelated pragma vs decl", oldText: "    #pragma unroll 1", newText: "    int unmaskedTile = (windowRadius == 0);", checkNil: true},
		{name: "unrelated if vs int", oldText: "        if (windowRadius >= 0)", newText: "            int r = rStart;", checkNil: true},
		{name: "strong prefix rewritten tail", oldText: "stubs. It panics after Start. platform/shadow/wiring.go calls it on the replay graph with a long ending.", newText: "stubs. It panics after Start. Shadow replays run with it so that they do not add extra state here."},
		{name: "strong suffix rewritten head", oldText: "Completely old preamble words here, shared stable trailing anchor clause stays intact.", newText: "Totally rewritten opening phrase now, shared stable trailing anchor clause stays intact."},

		// Unicode, CJK, emoji, and oversized input safety.
		{name: "cjk edit", oldText: "ステータス: 接続中", newText: "ステータス: 切断済", wantOld: []string{"接続中"}, wantNew: []string{"切断済"}},
		{name: "emoji edit", oldText: "status 🚀 ready", newText: "status ✅ done", wantOld: []string{"🚀 ready"}, wantNew: []string{"✅ done"}},
		{name: "oversized skipped", oldText: strings.Repeat("a", maxWordDiffBytes+5), newText: strings.Repeat("a", maxWordDiffBytes+5) + "b", checkNil: true},
	}

	sliceTexts := func(s string, spans []changeset.Span) []string {
		if len(spans) == 0 {
			return nil
		}
		out := make([]string, len(spans))
		for i, sp := range spans {
			out[i] = s[sp.Start:sp.End]
		}
		return out
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			os, ns := ComputeWordDiff(c.oldText, c.newText)
			assertWordDiffInvariants(t, c.oldText, c.newText, os, ns)
			if c.checkNil {
				if os != nil || ns != nil {
					t.Fatalf("expected nil/nil, got old=%q new=%q", sliceTexts(c.oldText, os), sliceTexts(c.newText, ns))
				}
				return
			}
			if c.wantOld != nil {
				got := sliceTexts(c.oldText, os)
				if strings.Join(got, "\x00") != strings.Join(c.wantOld, "\x00") {
					t.Fatalf("old spans = %q, want %q", got, c.wantOld)
				}
			}
			if c.wantNew != nil {
				got := sliceTexts(c.newText, ns)
				if strings.Join(got, "\x00") != strings.Join(c.wantNew, "\x00") {
					t.Fatalf("new spans = %q, want %q", got, c.wantNew)
				}
			}
			if c.wantOld == nil && c.wantNew == nil && len(os) == 0 && len(ns) == 0 {
				t.Fatalf("expected non-empty highlights for related edited lines")
			}
		})
	}
}
