package highlight

import "testing"

var benchSink []Span

func BenchmarkLexersCold(b *testing.B) {
	pal := defaultPalette()
	cases := []struct {
		name string
		file string
		line string
	}{
		{"Go", "app.go", `	func (a *App) Handle(ctx context.Context, msg string) (int, error) { return len(msg), nil }`},
		{"C_CUDA", "kernel.cu", `	__global__ void gemm(const float4* __restrict__ A, float* C, int N) { if (threadIdx.x < N) C[0] = 1.5e-3f; }`},
		{"Rust", "lib.rs", `pub fn parse<'a>(input: &'a str, count: usize) -> Option<Result<String, Error>> { Some(Ok(input.to_string())) }`},
		{"TS", "view.ts", `export const formatRow = (row: RowItem, idx: number): string => row.label || "default"; // fallback`},
		{"ASM", "gates_amd64.s", `	VBROADCASTSS rnnClampHi<>(SB), Y15 // broadcast clamp`},
		{"PTX", "kernel.ptx", `	@!%p6 selp.f32	%f1, 0fBF800000, 0f3F800000, %p6;`},
		{"Markdown", "README.md", "## Highlighting [gdiff](https://github.com/analytically/gdiff) with `fast_lex.go`"},
	}
	for _, tc := range cases {
		b.Run(tc.name, func(b *testing.B) {
			ext := tc.file[len(tc.file)-4:]
			if ext == ".tsx" || ext == ".cpp" {
				ext = ext[1:]
			}
			b.ReportAllocs()
			for b.Loop() {
				switch tc.name {
				case "Go":
					benchSink = enhanceGoLine(tc.line, nil, pal)
				case "Markdown":
					benchSink = highlightMarkdownLine(tc.line, pal)
				default:
					e := ""
					for i := len(tc.file) - 1; i >= 0; i-- {
						if tc.file[i] == '.' {
							e = tc.file[i:]
							break
						}
					}
					benchSink = highlightFastLine(detectFastLang(e), tc.line, pal)
				}
			}
		})
	}
}

func BenchmarkHighlighterLineHit(b *testing.B) {
	h := New("tokyo-night")
	h.SetPalette(defaultPalette())
	file := "packages/core/kernel.ptx"
	line := "\t@!%p6 selp.f32\t%f1, 0fBF800000, 0f3F800000, %p6;"
	_ = h.Line(file, line)
	b.ReportAllocs()
	for b.Loop() {
		benchSink = h.Line(file, line)
	}
}

func BenchmarkHighlighterLineHitNoPalette(b *testing.B) {
	h := New("tokyo-night")
	file := "packages/core/kernel.ptx"
	line := "\t@!%p6 selp.f32\t%f1, 0fBF800000, 0f3F800000, %p6;"
	_ = h.Line(file, line)
	b.ReportAllocs()
	for b.Loop() {
		benchSink = h.Line(file, line)
	}
}

func BenchmarkHighlighterMissNoPalette(b *testing.B) {
	h := New("tokyo-night")
	file := "packages/core/app.go"
	lines := []string{
		"func foo1(x int) int { return x + 1 }",
		"func foo2(x int) int { return x + 2 }",
		"func foo3(x int) int { return x + 3 }",
		"func foo4(x int) int { return x + 4 }",
	}
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		h.cache = make(map[string]*fileCache)
		benchSink = h.Line(file, lines[i&3])
	}
}
