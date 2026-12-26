package highlight

import "testing"

var (
	benchSink      []Span
	benchStateSink LexState
)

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

func BenchmarkChromaFallbackCold(b *testing.B) {
	cases := []struct {
		name string
		file string
		line string
	}{
		{"SQL", "query.sql", `SELECT u.id, COUNT(o.total) AS orders FROM users u LEFT JOIN orders o ON o.user_id = u.id WHERE u.active = TRUE GROUP BY u.id; -- summary`},
		{"Java", "Service.java", `public final CompletableFuture<Response<User>> fetchUser(final String id, int timeoutMs) throws IOException { return client.get("/users/" + id, 2500); }`},
		{"Swift", "ViewModel.swift", `@MainActor public func refreshItems(limit: Int = 50) async throws -> [FeedItem] { try await api.fetch(path: "/v1/feed", limit: limit) }`},
		{"Kotlin", "Repository.kt", `suspend fun loadProfile(userId: String, forceRefresh: Boolean = false): Result<UserProfile> = withContext(Dispatchers.IO) { api.getUser(userId) }`},
		{"Ruby", "worker.rb", `def perform(account_id, retry_count: 3) Account.where(active: true, id: account_id).find_each { |acc| SyncJob.perform_later(acc.id) } end # enqueue`},
		{"HTML", "index.html", `<div class="card-header" data-id="42" aria-expanded="true"><span class="badge">Active</span><!-- status --></div>`},
		{"CSS", "theme.css", `.sidebar-card:hover > .title { color: #7aa2f7; background-color: rgba(26, 27, 38, 0.95); padding: 0.75rem 1rem; /* highlight */ }`},
		{"Terraform", "main.tf", `resource "aws_s3_bucket" "artifacts" { bucket = "prod-${var.region}-builds" force_destroy = false tags = { env = "prod", count = 3 } }`},
		{"Protobuf", "service.proto", `message SearchRequest { string query = 1; int32 page_size = 2; repeated Filter filters = 3; bool include_archived = 4; } // request`},
		{"Dockerfile", "Dockerfile", `RUN --mount=type=cache,target=/root/.cache/go-build CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/app ./cmd/app`},
	}
	for _, tc := range cases {
		b.Run(tc.name, func(b *testing.B) {
			h := New("tokyo-night")
			h.SetPalette(defaultPalette())
			// Warm lexer compilation once so we measure steady-state uncached line tokenization.
			_ = h.Line(tc.file, tc.line)
			b.ReportAllocs()
			for b.Loop() {
				for _, fc := range h.cache {
					delete(fc.lines, tc.line)
				}
				benchSink = h.Line(tc.file, tc.line)
			}
		})
	}
}

var all23FastLexBenchCases = []struct {
	name string
	file string
	line string
}{
	{"Go", "app.go", `	func Map[T ~int](ctx context.Context, s []T) ([]T, error) { return fmt.Errorf("n=%d\n: %w", len(s), nil) }`},
	{"Markdown", "README.md", "### Highlighting **bold**, ~~old~~, `fast_lex.go`, and [gdiff](https://github.com/analytically/gdiff)"},
	{"C_CUDA", "kernel.cu", `	[[nodiscard]] __global__ void gemm(const __nv_fp8_e4m3* __restrict__ A, float* C, int N) { if (threadIdx.x < N) C[0] = 1.5e-3f; }`},
	{"Rust", "lib.rs", `#[inline] pub fn parse<'a>(input: &'a str, count: usize) -> Option<Result<String, Error>> { println!("n={count}"); None }`},
	{"TSX", "view.tsx", "export const Row = ({ item }: Props): JSX.Element => <div className={`row-${item.id}`} onClick={save}>{/ok/gi.test(item.name)}</div>;"},
	{"Python", "train.py", `@torch.no_grad() def run_step(self, x: float, limit: int = 10) -> list[str]: return [f"v={x:.3f}\n" for _ in range(limit)]`},
	{"Zig", "alloc.zig", `pub fn allocBuf(allocator: std.mem.Allocator, bits: u12, len: usize) ![]u8 { return try allocator.alloc(u8, len); }`},
	{"SQL", "query.sql", `SELECT u.id, COALESCE(o.payload::jsonb, '{}'::jsonb) AS data FROM "users" u LEFT JOIN orders o ON o.user_id = u.id WHERE u.active = TRUE; -- ok`},
	{"Java", "Service.java", `@Override public final CompletableFuture<Response<User>> fetchUser(final String id, int timeoutMs) { return client.get("/users/%s\n", 2500); }`},
	{"Swift", "ViewModel.swift", `@MainActor public func refreshItems(limit: Int = 50) async throws -> [FeedItem] { try await api.fetch(path: "/v1/\(limit)", raw: #"ok"#) }`},
	{"Kotlin", "Repository.kt", `suspend fun loadProfile(userId: String, force: Boolean = false): Result<UserProfile> = withContext(Dispatchers.IO) { api.get("u=$userId") }`},
	{"Ruby", "worker.rb", `def self.perform(id, tags: %i[fast safe]) Account.where(active: true, id: id).find_each { |a| SyncJob.perform_later("acc=#{a.id}") } end # run`},
	{"HTML", "index.html", `<div class="card-header" data-id="42" @click="open"><span class="badge">{{ user.name }} &amp; Active</span><!-- status --></div>`},
	{"CSS", "theme.scss", `&[data-theme="dark"]:hover > .title { --fg: #7aa2f7; color: var(--fg); margin: -0.75rem 1rem !important; /* highlight */ }`},
	{"Terraform", "main.tf", `resource "aws_s3_bucket" "artifacts" { bucket = "prod-${var.region}-builds" force_destroy = false tags = { env = "prod", count = 3 } }`},
	{"Protobuf", "service.proto", `rpc Search (SearchRequest) returns (stream SearchResponse) [deprecated = true]; // streaming search`},
	{"Dockerfile", "Dockerfile", `RUN --mount=type=cache,target=/root/.cache/go-build CGO_ENABLED=0 GOOS=linux go build -trimpath -o /out/app "${SRC_DIR}/cmd/app" \`},
	{"JSONC", "tsconfig.json", `  "compilerOptions": { "target": "ES2024", "strict": true, "maxNodeModuleJsDepth": -1, "out": "dist\n" } /* ts */`},
	{"YAML", "ci.yml", `  "on": { push: &main { ref: "${{ github.sha }}", retries: 3, active: true } } # workflow`},
	{"TOML", "config.toml", `ui.display.mode = "split\n" # view mode`},
	{"Shell", "build.sh", `FOO="hi ${USER:-guest} $(uname -s)" printf -- '%s\n' "$FOO" && exit 0 # done`},
	{"Nix", "flake.nix", `let msg = "hi ${pkgs.stdenv.name}"; src = ./pkgs/app; in pkgs.mkShell { inherit msg src; } # nix`},
	{"ASM", "gates_amd64.s", `	VFMADD231PS rnnClampHi<>(SB), Y14, Z15 {k1}{z} // fused clamp`},
	{"PTX_SASS", "kernel.ptx", `	@!%p6 selp.f32	%f1, 0fBF800000, 0f3F800000, %p6;`},
	{"Ignore", ".gitattributes", `**/testdata/[0-9]*.go linguist-generated=true eol=lf`},
}

func BenchmarkAll25FastLexDirect(b *testing.B) {
	pal := defaultPalette()
	for _, tc := range all23FastLexBenchCases {
		b.Run(tc.name, func(b *testing.B) {
			ext := fastExtLower(tc.file)
			isMD := isMarkdownExt(ext)
			lang := detectFastLangPath(tc.file, ext)
			b.ReportAllocs()
			for b.Loop() {
				switch {
				case ext == ".go":
					benchSink, benchStateSink = enhanceGoLineState(tc.line, nil, pal, StateNormal)
				case isMD:
					benchSink = highlightMarkdownLine(tc.line, pal)
				default:
					benchSink, benchStateSink = highlightFastLineState(lang, tc.line, pal, StateNormal)
				}
			}
		})
	}
}
