package highlight

import "testing"

func TestFastLexCommonLanguages(t *testing.T) {
	h := New("github-dark-default")
	cases := []struct {
		file string
		line string
	}{
		{"app.ts", `export const count: number = 42; // answer`},
		{"App.tsx", `return renderView("hello", true);`},
		{"data.json", `  "name": "gdiff", "count": 10`},
		{"dag.yaml", `steps: "run" # pipeline`},
		{"config.toml", `[section]`},
		{"config.toml", `mode = "split"`},
		{"run.sh", `export FOO="$BAR" # env`},
		{"flake.nix", `let pkgs = import nixpkgs { }; in pkgs.hello`},
		{"train.py", `def run_step(x: int) -> None: # doc`},
		{"lib.rs", `pub fn parse(s: &str) -> bool { true }`},
		{"shop.blood", `pub fn greet(name: view str) -> str { "hello, $name" }`},
		{"Service.scala", `given [T](using Show[T]): Codec[T] = s"hi $name"`},
		// Edge cases: trailing escape / unclosed strings / comments must never panic.
		{"edge.ts", `const s = "trailing\`},
		{"edge.py", `x = 'unclosed\`},
		{"edge.rs", `/* unclosed block comment`},
		{"edge.nix", `${UNCLOSED`},
		{"edge.blood", `let s = "${UNCLOSED`},
		{"edge.scala", `val s = s"${UNCLOSED`},
	}
	for _, tc := range cases {
		spans := h.Line(tc.file, tc.line)
		if len(spans) == 0 && len(tc.line) > 0 && tc.file != "edge.ts" && tc.file != "edge.py" && tc.file != "edge.nix" {
			t.Fatalf("expected non-empty spans for %s: %q", tc.file, tc.line)
		}
		for _, sp := range spans {
			if sp.Start < 0 || sp.End > len(tc.line) || sp.Start > sp.End {
				t.Fatalf("out-of-bounds span %+v for %s (%d): %q", sp, tc.file, len(tc.line), tc.line)
			}
		}
	}
}
