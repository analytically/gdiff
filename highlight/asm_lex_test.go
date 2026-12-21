package highlight

import (
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"
)

func TestAssemblyHighlightingPlan9X86AndARM64(t *testing.T) {
	pal := Palette{
		FG:      tcell.NewRGBColor(230, 237, 243),
		Muted:   tcell.NewRGBColor(125, 133, 144),
		Accent:  tcell.NewRGBColor(88, 166, 255),
		Keyword: tcell.NewRGBColor(210, 168, 255),
		Type:    tcell.NewRGBColor(121, 192, 255),
		Func:    tcell.NewRGBColor(240, 136, 62),
		String:  tcell.NewRGBColor(165, 214, 255),
		Number:  tcell.NewRGBColor(88, 166, 255),
		Warning: tcell.NewRGBColor(210, 153, 34),
		Error:   tcell.NewRGBColor(255, 123, 114),
		Comment: tcell.NewRGBColor(139, 148, 158),
	}
	h := New("github-dark")
	h.SetPalette(pal)

	colorAt := func(line string, substr string, spans []Span) (tcell.Color, bool) {
		idx := strings.Index(line, substr)
		if idx < 0 {
			t.Fatalf("substring %q not in %q", substr, line)
		}
		for _, sp := range spans {
			if sp.Start <= idx && idx < sp.End {
				return sp.FG, true
			}
		}
		return tcell.ColorDefault, false
	}

	tests := []struct {
		name  string
		file  string
		line  string
		wants map[string]tcell.Color
	}{
		{
			name: "plan9 comment never errors",
			file: "packages/core/nn/rnn/gates_amd64.s",
			line: "//   Y11 = magicBias (0x4b40007f)",
			wants: map[string]tcell.Color{
				"//   Y11": pal.Comment,
			},
		},
		{
			name: "plan9 DATA symbol offset register and float immediate",
			file: "packages/core/nn/rnn/gates_amd64.s",
			line: "DATA rnnOne<>+0(SB)/4,       $1.0",
			wants: map[string]tcell.Color{
				"SB":   pal.Type,
				"$1.0": pal.Accent,
			},
		},
		{
			name: "plan9 GLOBL flags and hex immediate",
			file: "packages/core/nn/rnn/gates_amd64.s",
			line: "GLOBL rnnAbsMask<>(SB), RODATA|NOPTR, $0x7fffffff",
			wants: map[string]tcell.Color{
				"RODATA":      pal.Type,
				"NOPTR":       pal.Type,
				"$0x7fffffff": pal.Accent,
			},
		},
		{
			name: "preprocessor define macro and backslash continuation",
			file: "packages/core/nn/rnn/gates_amd64.s",
			line: "#define HOIST_RNN_CONSTS \\",
			wants: map[string]tcell.Color{
				"#define":          pal.Accent,
				"HOIST_RNN_CONSTS": pal.Func,
			},
		},
		{
			name: "AVX2 mnemonic and YMM register with continuation",
			file: "packages/core/nn/rnn/gates_amd64.s",
			line: "\tVBROADCASTSS rnnClampHi<>(SB), Y15 \\",
			wants: map[string]tcell.Color{
				"VBROADCASTSS": pal.Keyword,
				"SB":           pal.Type,
				"Y15":          pal.Type,
			},
		},
		{
			name: "plan9 TEXT declaration with middle dot",
			file: "packages/core/nn/rnn/gates_amd64.s",
			line: "TEXT ·gateAVX2(SB), NOSPLIT, $0-48",
			wants: map[string]tcell.Color{
				"TEXT":     pal.Keyword,
				"gateAVX2": pal.Func,
				"NOSPLIT":  pal.Type,
				"$0-48":    pal.Accent,
			},
		},
		{
			name: "ARM64 SIMD vector arrangement",
			file: "gates_arm64.S",
			line: "\tFMLA V0.4S, V1.4S, V2.4S",
			wants: map[string]tcell.Color{
				"FMLA": pal.Keyword,
				"V0":   pal.Type,
				"V1":   pal.Type,
			},
		},
		{
			name: "GAS AT&T syntax and semicolon asm comment",
			file: "kernel.asm",
			line: "\tmovq $0x10, %rax ; load offset",
			wants: map[string]tcell.Color{
				"movq":          pal.Keyword,
				"$0x10":         pal.Accent,
				"%rax":          pal.Type,
				"; load offset": pal.Comment,
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			spans := h.Line(test.file, test.line)
			for _, sp := range spans {
				if sp.FG == pal.Error {
					t.Fatalf("unexpected Error token color on %q [%d:%d] (%q)",
						test.line, sp.Start, sp.End, test.line[sp.Start:sp.End])
				}
			}
			for tok, wantFG := range test.wants {
				gotFG, ok := colorAt(test.line, tok, spans)
				if !ok || gotFG != wantFG {
					t.Fatalf("token %q in %q: got color=%v (ok=%v), want %v (spans=%+v)",
						tok, test.line, gotFG, ok, wantFG, spans)
				}
			}
		})
	}
}
