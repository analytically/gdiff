package highlight

import (
	"testing"

	"github.com/gdamore/tcell/v2"
)

func TestShellHeredocEmbeddedCAndFallbackString(t *testing.T) {
	h := New("github-dark")
	pal := Palette{
		FG:               tcell.NewRGBColor(0xe6, 0xed, 0xf3),
		Muted:            tcell.NewRGBColor(0x8b, 0x94, 0x9e),
		Accent:           tcell.NewRGBColor(0x58, 0xa6, 0xff),
		Keyword:          tcell.NewRGBColor(0xff, 0x7b, 0x72),
		Type:             tcell.NewRGBColor(0xff, 0xa6, 0x57),
		Func:             tcell.NewRGBColor(0xd2, 0xa8, 0xff),
		String:           tcell.NewRGBColor(0xa5, 0xd6, 0xff),
		Number:           tcell.NewRGBColor(0x79, 0xc0, 0xff),
		Comment:          tcell.NewRGBColor(0x8b, 0x94, 0x9e),
		NoItalicComments: false,
	}
	h.SetPalette(pal)

	// 1) Embedded C heredoc: `cat <<'C'` highlights `#include`, `typedef`, `struct`, `int`, `1000000ULL` as C.
	_, st := h.LineState("run.sh", "cat <<'C'", StateNormal)
	if st == StateNormal {
		t.Fatal("expected cat <<'C' to enter shell heredoc state")
	}
	// Cached opener line must still return heredoc state on second call.
	if _, stAgain := h.LineState("run.sh", "cat <<'C'", StateNormal); stAgain != st {
		t.Fatalf("expected cached heredoc opener state %v, got %v", st, stAgain)
	}
	if ns := h.NextLexState("run.sh", "cat <<'C'", StateNormal); ns != st {
		t.Fatalf("expected NextLexState to match LineState (%v), got %v", st, ns)
	}

	incLine := "#include <stdbool.h>"
	incSp, incSt := h.LineState("run.sh", incLine, st)
	if incSt != st || len(incSp) == 0 {
		t.Fatalf("expected #include to stay in heredoc state with C spans, st=%v spans=%+v", incSt, incSp)
	}
	for _, sp := range incSp {
		if sp.FG == pal.Comment && sp.Italic {
			t.Fatalf("did not expect #include inside <<'C' highlighted as italic shell comment: %+v", incSp)
		}
	}

	defLine := "#define NSEC_PER_MSEC 1000000ULL"
	defSp, _ := h.LineState("run.sh", defLine, st)
	if len(defSp) == 0 || defSp[0].FG == pal.Comment {
		t.Fatalf("expected #define highlighted as C preprocessor instead of shell comment, got %+v", defSp)
	}

	structLine := "struct xe_exec_queue {"
	sSp, _ := h.LineState("run.sh", structLine, st)
	var sawStruct bool
	for _, sp := range sSp {
		if structLine[sp.Start:sp.End] == "struct" && (sp.FG == pal.Keyword || sp.FG == pal.Type) {
			sawStruct = true
		}
	}
	if !sawStruct {
		t.Fatalf("expected 'struct' highlighted as C keyword/type inside <<'C', got %+v", sSp)
	}

	// Closing delimiter returns cleanly to StateNormal.
	_, closeSt := h.LineState("run.sh", "C", st)
	if closeSt != StateNormal {
		t.Fatalf("expected closing 'C' to return to StateNormal, got %v", closeSt)
	}

	// 2) Generic EOF heredoc without language hint colors body as String (never italic shell comment).
	_, eofSt := h.LineState("deploy.sh", "cat <<'EOF'", StateNormal)
	if eofSt == StateNormal {
		t.Fatal("expected cat <<'EOF' to enter heredoc state")
	}
	bodyLine := "# not a shell comment"
	bSp, bSt := h.LineState("deploy.sh", bodyLine, eofSt)
	if bSt != eofSt || len(bSp) != 1 || bSp[0].FG != pal.String {
		t.Fatalf("expected generic heredoc body colored String, got st=%v spans=%+v", bSt, bSp)
	}

	// 3) Tab-stripped heredoc `<<-'EOF'` closes on leading-tab delimiter.
	_, dashSt := h.LineState("deploy.sh", "cat <<-'EOF'", StateNormal)
	if dashSt == StateNormal {
		t.Fatal("expected <<-'EOF' to enter dash heredoc state")
	}
	if got := h.NextLexState("deploy.sh", "\tEOF", dashSt); got != StateNormal {
		t.Fatalf("expected tab-indented EOF to close <<-'EOF', got %v", got)
	}

	// 4) Redirect target infers language even with generic EOF delimiter.
	_, pySt := h.LineState("gen.sh", `cat <<'EOF' > "$tmp/check.py"`, StateNormal)
	pySp, _ := h.LineState("gen.sh", "def foo(): return 1", pySt)
	var sawDef bool
	for _, sp := range pySp {
		if "def foo(): return 1"[sp.Start:sp.End] == "def" && sp.FG == pal.Keyword {
			sawDef = true
		}
	}
	if !sawDef {
		t.Fatalf("expected redirect to .py to highlight heredoc as Python, got %+v", pySp)
	}

	// 5) Multiple redirects skip `2>/dev/null` / `2>&1` and still infer `.py` / `.c`.
	_, multiPySt := h.LineState("gen.sh", `cat <<'EOF' 2>/dev/null > "$tmp/check.py"`, StateNormal)
	multiPySp, _ := h.LineState("gen.sh", "def bar(): return 2", multiPySt)
	var sawMultiDef bool
	for _, sp := range multiPySp {
		if "def bar(): return 2"[sp.Start:sp.End] == "def" && sp.FG == pal.Keyword {
			sawMultiDef = true
		}
	}
	if !sawMultiDef {
		t.Fatalf("expected second redirect .py after 2>/dev/null to highlight as Python, got %+v", multiPySp)
	}

	// 6) Command keywords inside redirect filenames or trailing comments do NOT false-infer language.
	for _, plain := range []string{
		`cat <<'EOF' > /tmp/python3_notes.txt`,
		`cat <<'EOF' # see node docs`,
	} {
		_, pst := h.LineState("gen.sh", plain, StateNormal)
		psp, _ := h.LineState("gen.sh", "def not_python():", pst)
		if len(psp) != 1 || psp[0].FG != pal.String {
			t.Fatalf("expected %q to fall back to plain String heredoc, got %+v", plain, psp)
		}
	}

	// 7) Here-strings (`<<<`) and comments with `<<` do NOT open a heredoc.
	for _, non := range []string{
		`grep foo <<< "$var"`,
		`# cat <<'EOF'`,
		`echo "cat <<'EOF'"`,
		`echo $((x << 2))`,
	} {
		if got := h.NextLexState("x.sh", non, StateNormal); got != StateNormal {
			t.Fatalf("expected %q NOT to open heredoc, got %v", non, got)
		}
	}
}
