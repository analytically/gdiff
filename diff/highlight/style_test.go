package highlight

import (
	"testing"

	"github.com/gdamore/tcell/v2"
)

func TestMarkdownHighlighting(t *testing.T) {
	h := New("tokyonight-night")
	pal := Palette{
		FG:      tcell.NewRGBColor(200, 200, 220),
		Muted:   tcell.NewRGBColor(100, 100, 120),
		Accent:  tcell.NewRGBColor(120, 160, 250),
		Keyword: tcell.NewRGBColor(190, 150, 250),
		Type:    tcell.NewRGBColor(40, 195, 220),
		Func:    tcell.NewRGBColor(120, 160, 250),
		String:  tcell.NewRGBColor(150, 205, 105),
		Number:  tcell.NewRGBColor(255, 158, 100),
		Warning: tcell.NewRGBColor(225, 175, 105),
		Error:   tcell.NewRGBColor(245, 120, 140),
		Comment: tcell.NewRGBColor(100, 110, 145),
	}
	h.SetPalette(pal)

	// Heading gets bold Keyword color.
	h1 := h.Line("README.md", "# Title")
	if len(h1) < 2 || !h1[1].Bold || h1[1].FG != pal.Keyword {
		t.Fatalf("expected bold H1 heading span, got %+v", h1)
	}

	// Mermaid fence highlights "mermaid" in bold Keyword.
	fence := h.Line("README.md", "```mermaid")
	if len(fence) < 2 || !fence[1].Bold || fence[1].FG != pal.Keyword {
		t.Fatalf("expected bold mermaid fence lang span, got %+v", fence)
	}

	// Inline link gets underlined Accent label and Muted URL.
	link := h.Line("README.md", "See [docs](https://example.com) now")
	foundUnderline := false
	for _, sp := range link {
		if sp.Underline && sp.FG == pal.Accent {
			foundUnderline = true
		}
	}
	if !foundUnderline {
		t.Fatalf("expected underlined link label, got %+v", link)
	}

	// Alert callout badge.
	alert := h.Line("README.md", "> [!WARNING] Careful")
	if len(alert) < 2 || alert[1].FG != pal.Warning || !alert[1].Bold {
		t.Fatalf("expected bold WARNING badge, got %+v", alert)
	}

	// Inline code and bold use sky-blue Type color (GitHub Dark readability on green/red diff lines).
	code := h.Line("README.md", "State `core/llm/batch.go` and **P2**")
	hasCode, hasBold := false, false
	for _, sp := range code {
		if sp.FG == pal.Number && !sp.Bold {
			hasCode = true
		}
		if sp.FG == pal.Number && sp.Bold {
			hasBold = true
		}
	}
	if !hasCode || !hasBold {
		t.Fatalf("expected inline code in Type color and bold in Number color, got %+v", code)
	}
}

func TestGoSemanticHighlighting(t *testing.T) {
	h := New("tokyonight-night")
	pal := defaultPalette()
	h.SetPalette(pal)

	// Func declaration keyword + regular-weight name + builtin + comment.
	decl := h.Line("app.go", "func Render(x int) string { // note")
	hasFunc, hasCommentItalic, hasType := false, false, false
	for _, sp := range decl {
		if sp.FG == pal.Func {
			hasFunc = true
		}
		if sp.Italic && sp.FG == pal.Comment {
			hasCommentItalic = true
		}
		if sp.FG == pal.Type {
			hasType = true
		}
	}
	if !hasFunc || !hasCommentItalic || !hasType {
		t.Fatalf("expected func, italic comment, and type highlight, got %+v", decl)
	}

	// Struct tag highlights in Type color.
	tag := h.Line("app.go", "  Name string `json:\"name,omitempty\"`")
	hasTag := false
	for _, sp := range tag {
		if sp.FG == pal.Type && sp.End-sp.Start > 10 {
			hasTag = true
		}
	}
	if !hasTag {
		t.Fatalf("expected struct tag highlighted in Type color, got %+v", tag)
	}

	// Exported selectors (e.g. t.VerifiedAt) use sky-blue Number color to match GitHub.
	selLine := "VerifiedAt: t.VerifiedAt,"
	sel := h.Line("app.go", selLine)
	hasSelector := false
	for _, sp := range sel {
		if selLine[sp.Start:sp.End] == "VerifiedAt" && sp.Start > 10 && sp.FG == pal.Number {
			hasSelector = true
		}
	}
	if !hasSelector {
		t.Fatalf("expected exported selector highlighted in Number color, got %+v", sel)
	}

	// Function call sites stay default FG (matching GitHub Dark Default).
	callLine := "Items: checklistInstanceItemsToDB(c.Items),"
	callSpans := h.Line("app.go", callLine)
	for _, sp := range callSpans {
		if callLine[sp.Start:sp.End] == "checklistInstanceItemsToDB" && sp.FG == pal.Func {
			t.Fatalf("expected call site not highlighted as Func, got %+v", callSpans)
		}
	}

	// Struct field names highlight in sky-blue Number while qualified types (unsafe.Pointer) stay default FG.
	fieldLine := "\tkDFlash2DynConv1D       unsafe.Pointer"
	fieldSpans := h.Line("app.go", fieldLine)
	hasField := false
	for _, sp := range fieldSpans {
		tok := fieldLine[sp.Start:sp.End]
		if tok == "kDFlash2DynConv1D" && sp.FG == pal.Number {
			hasField = true
		}
		if tok == "Pointer" {
			t.Fatalf("expected unsafe.Pointer to stay default FG, got %+v", fieldSpans)
		}
	}
	if !hasField {
		t.Fatalf("expected struct field name highlighted in Number color, got %+v", fieldSpans)
	}

	// Unexported field selectors (c.kMHAF32...) and operators (=, !=) highlight in Number color.
	stmtLine := "\tif c.kMHAF32, err = loadKernel(\"k\"); err != nil {"
	stmtSpans := h.Line("app.go", stmtLine)
	wantBlue := map[string]bool{"kMHAF32": false, "=": false, "!=": false, "nil": false}
	for _, sp := range stmtSpans {
		tok := stmtLine[sp.Start:sp.End]
		if _, ok := wantBlue[tok]; ok && sp.FG == pal.Number {
			wantBlue[tok] = true
		}
	}
	for tok, ok := range wantBlue {
		if !ok {
			t.Fatalf("expected %q highlighted in Number color in %q, got %+v", tok, stmtLine, stmtSpans)
		}
	}

	// Indexing before selector (items[i].Name) keeps field highlight; []pkg.Type does not.
	idxLine := "\tx := items[i].Name"
	idxSpans := h.Line("app.go", idxLine)
	hasIdxField := false
	for _, sp := range idxSpans {
		if idxLine[sp.Start:sp.End] == "Name" && sp.FG == pal.Number {
			hasIdxField = true
		}
	}
	if !hasIdxField {
		t.Fatalf("expected items[i].Name field highlighted in Number color, got %+v", idxSpans)
	}
	sliceTypeLine := "\tlist []pkg.Type"
	for _, sp := range h.Line("app.go", sliceTypeLine) {
		if sliceTypeLine[sp.Start:sp.End] == "Type" {
			t.Fatalf("expected []pkg.Type not highlighted as field selector, got %+v", h.Line("app.go", sliceTypeLine))
		}
	}

	// Single-line func body still highlights selectors after '{', while params stay plain FG.
	oneLine := "func OneLine(ctx context.Context) int { return c.Bar }"
	oneSpans := h.Line("app.go", oneLine)
	hasBodySel := false
	for _, sp := range oneSpans {
		tok := oneLine[sp.Start:sp.End]
		if tok == "Context" && sp.FG == pal.Number {
			t.Fatalf("expected param type context.Context not highlighted as field, got %+v", oneSpans)
		}
		if tok == "Bar" && sp.FG == pal.Number {
			hasBodySel = true
		}
	}
	if !hasBodySel {
		t.Fatalf("expected selector Bar in single-line func body highlighted in Number color, got %+v", oneSpans)
	}
	// '{' inside interface{} / struct{} must not end funcSigEnd early.
	ifaceSig := "func Handle(x interface{}, ctx context.Context) { return c.Baz }"
	ifaceSpans := h.Line("app.go", ifaceSig)
	hasIfaceBody := false
	for _, sp := range ifaceSpans {
		tok := ifaceSig[sp.Start:sp.End]
		if tok == "Context" && sp.FG == pal.Number {
			t.Fatalf("expected param type context.Context after interface{} not highlighted as field, got %+v", ifaceSpans)
		}
		if tok == "Baz" && sp.FG == pal.Number {
			hasIfaceBody = true
		}
	}
	if !hasIfaceBody {
		t.Fatalf("expected selector Baz after body '{' highlighted in Number color, got %+v", ifaceSpans)
	}
	// Block comment with unmatched '(' before body '{' must not break findGoFuncBodyBrace.
	cmtSig := "func Cmt(/* ( */ x int) { return c.Qux }"
	cmtSpans := h.Line("app.go", cmtSig)
	hasCmtBody := false
	for _, sp := range cmtSpans {
		if cmtSig[sp.Start:sp.End] == "Qux" && sp.FG == pal.Number {
			hasCmtBody = true
		}
	}
	if !hasCmtBody {
		t.Fatalf("expected selector Qux after /* ( */ highlighted in Number color, got %+v", cmtSpans)
	}

	// Generic function & generic receiver method declarations highlight name in Func color,
	// and inline constraint interface{...} inside [...] does not end funcSigEnd early.
	genLine := "func Map[T interface{ ~int }, U any](in []T, ctx context.Context) []U { return c.Out }"
	genSpans := h.Line("app.go", genLine)
	hasGenFn, hasGenOut := false, false
	for _, sp := range genSpans {
		tok := genLine[sp.Start:sp.End]
		if tok == "Map" && sp.FG == pal.Func {
			hasGenFn = true
		}
		if tok == "Context" && sp.FG == pal.Number {
			t.Fatalf("expected generic param context.Context not highlighted as field, got %+v", genSpans)
		}
		if tok == "Out" && sp.FG == pal.Number {
			hasGenOut = true
		}
	}
	if !hasGenFn || !hasGenOut {
		t.Fatalf("expected generic Map->Func (%v) and body c.Out->Number (%v), got %+v", hasGenFn, hasGenOut, genSpans)
	}

	genMeth := "func (c *Cache[K, V]) Get(k K) V {"
	hasGenMeth := false
	for _, sp := range h.Line("app.go", genMeth) {
		if genMeth[sp.Start:sp.End] == "Get" && sp.FG == pal.Func {
			hasGenMeth = true
		}
	}
	if !hasGenMeth {
		t.Fatalf("expected generic receiver method Get highlighted in Func color, got %+v", h.Line("app.go", genMeth))
	}

	// Declared type names highlight in Type color.
	typeLine := "type Highlighter struct {"
	hasTypeDecl := false
	for _, sp := range h.Line("app.go", typeLine) {
		if typeLine[sp.Start:sp.End] == "Highlighter" && sp.FG == pal.Type {
			hasTypeDecl = true
		}
	}
	if !hasTypeDecl {
		t.Fatalf("expected declared type Highlighter in Type color, got %+v", h.Line("app.go", typeLine))
	}

	// String escapes (\n, \x1b) and fmt verbs (%s, %06x, %w) highlight distinctly while URL %2f stays String.
	fmtLine := `return fmt.Errorf("id=%s hex=%06x\n: %w", id, n, err)`
	wantEsc := map[string]bool{"%s": false, "%06x": false, `\n`: false, "%w": false}
	for _, sp := range h.Line("app.go", fmtLine) {
		tok := fmtLine[sp.Start:sp.End]
		if _, ok := wantEsc[tok]; ok && sp.FG == pal.Warning {
			wantEsc[tok] = true
		}
	}
	for tok, ok := range wantEsc {
		if !ok {
			t.Fatalf("expected string escape/verb %q highlighted in Warning color, got %+v", tok, h.Line("app.go", fmtLine))
		}
	}
	urlLine := `const u = "https://example.com/a%2fb"`
	urlSpans := h.Line("app.go", urlLine)
	for _, sp := range urlSpans {
		if urlLine[sp.Start:sp.End] == "%2f" {
			t.Fatalf("expected URL %%2f not false-highlighted as float verb, got %+v", urlSpans)
		}
	}

	// Compiler directives (//go:build, //nolint:errcheck) highlight directive prefix in Keyword color.
	dirLine := "//go:build darwin && cgo"
	dirSpans := h.Line("app.go", dirLine)
	if len(dirSpans) < 2 || dirLine[dirSpans[0].Start:dirSpans[0].End] != "//go:build" || dirSpans[0].FG != pal.Keyword || dirSpans[0].Italic {
		t.Fatalf("expected //go:build directive prefix in non-italic Keyword color, got %+v", dirSpans)
	}
}
