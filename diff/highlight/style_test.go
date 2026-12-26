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

	// Struct literal keys and exported selectors (e.g. VerifiedAt: t.VerifiedAt) use struct-field Number color.
	selLine := "VerifiedAt: t.VerifiedAt,"
	sel := h.Line("app.go", selLine)
	hasLitKey, hasSelector := false, false
	for _, sp := range sel {
		if selLine[sp.Start:sp.End] == "VerifiedAt" && sp.Start == 0 && sp.FG == pal.Number {
			hasLitKey = true
		}
		if selLine[sp.Start:sp.End] == "VerifiedAt" && sp.Start > 10 && sp.FG == pal.Number {
			hasSelector = true
		}
	}
	if !hasLitKey || !hasSelector {
		t.Fatalf("expected composite literal key (%v) and selector (%v) highlighted in Number color, got %+v", hasLitKey, hasSelector, sel)
	}

	// Semantic Go highlighting: function & method call sites highlight in Func color,
	// composite literal keys & field accesses highlight in Number color, while receivers stay default FG.
	callLine := "Items: checklistInstanceItemsToDB(c.Items, client.Fetch(ctx)),"
	callSpans := h.Line("app.go", callLine)
	hasDirectCall, hasMethodCall, hasCallKey := false, false, false
	for _, sp := range callSpans {
		tok := callLine[sp.Start:sp.End]
		if tok == "Items" && sp.Start == 0 && sp.FG == pal.Number {
			hasCallKey = true
		}
		if tok == "checklistInstanceItemsToDB" && sp.FG == pal.Func {
			hasDirectCall = true
		}
		if tok == "Fetch" && sp.FG == pal.Func {
			hasMethodCall = true
		}
		if tok == "client" || tok == "ctx" {
			t.Fatalf("expected receiver/arg %q to stay default FG, got %+v", tok, callSpans)
		}
	}
	if !hasCallKey || !hasDirectCall || !hasMethodCall {
		t.Fatalf("expected call-site & struct-key highlighting (key=%v direct=%v method=%v), got %+v", hasCallKey, hasDirectCall, hasMethodCall, callSpans)
	}

	// Struct field names highlight in Number color while qualified types (unsafe.Pointer) highlight in Type color (with package prefix plain FG).
	fieldLine := "\tkDFlash2DynConv1D       unsafe.Pointer"
	fieldSpans := h.Line("app.go", fieldLine)
	hasField, hasFieldType := false, false
	for _, sp := range fieldSpans {
		tok := fieldLine[sp.Start:sp.End]
		if tok == "kDFlash2DynConv1D" && sp.FG == pal.Number {
			hasField = true
		}
		if tok == "unsafe" {
			t.Fatalf("expected package qualifier unsafe to stay default FG, got %+v", fieldSpans)
		}
		if tok == "Pointer" && sp.FG == pal.Type {
			hasFieldType = true
		}
	}
	if !hasField || !hasFieldType {
		t.Fatalf("expected struct field in Number (%v) and Pointer in Type (%v), got %+v", hasField, hasFieldType, fieldSpans)
	}

	// Unexported field selectors (c.kMHAF32), function calls (loadKernel), and constants (nil) highlight semantically while operators stay quiet FG.
	stmtLine := "\tif c.kMHAF32, err = loadKernel(\"k\"); err != nil {"
	stmtSpans := h.Line("app.go", stmtLine)
	wantSemantic := map[string]tcell.Color{
		"if":         pal.Keyword,
		"kMHAF32":    pal.Number,
		"loadKernel": pal.Func,
		"nil":        pal.Number,
	}
	gotSemantic := map[string]bool{}
	for _, sp := range stmtSpans {
		tok := stmtLine[sp.Start:sp.End]
		if tok == "=" || tok == "!=" {
			t.Fatalf("expected operator %q to stay quiet default FG, got %+v", tok, stmtSpans)
		}
		if wantFG, ok := wantSemantic[tok]; ok && sp.FG == wantFG {
			gotSemantic[tok] = true
		}
	}
	for tok := range wantSemantic {
		if !gotSemantic[tok] {
			t.Fatalf("expected %q highlighted with %v in %q, got %+v", tok, wantSemantic[tok], stmtLine, stmtSpans)
		}
	}

	// Indexing before selector (items[i].Name) keeps field highlight; []pkg.Type highlights Type as pal.Type.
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
	hasSliceElemType := false
	for _, sp := range h.Line("app.go", sliceTypeLine) {
		tok := sliceTypeLine[sp.Start:sp.End]
		if tok == "pkg" {
			t.Fatalf("expected package qualifier pkg in []pkg.Type to stay default FG, got %+v", h.Line("app.go", sliceTypeLine))
		}
		if tok == "Type" {
			if sp.FG != pal.Type {
				t.Fatalf("expected []pkg.Type highlighted as Type, got %+v", h.Line("app.go", sliceTypeLine))
			}
			hasSliceElemType = true
		}
	}
	if !hasSliceElemType {
		t.Fatalf("expected Type in []pkg.Type highlighted in Type color, got %+v", h.Line("app.go", sliceTypeLine))
	}

	// Single-line func body highlights parameter/return types in Type color while param names stay plain FG and body selectors use Number.
	oneLine := "func OneLine(ctx context.Context, opts Options) LexState { return c.Bar }"
	oneSpans := h.Line("app.go", oneLine)
	hasCtxType, hasOptsType, hasRetType, hasBodySel := false, false, false, false
	for _, sp := range oneSpans {
		tok := oneLine[sp.Start:sp.End]
		if tok == "ctx" || tok == "context" || tok == "opts" {
			t.Fatalf("expected param/package %q to stay plain FG, got %+v", tok, oneSpans)
		}
		if tok == "Context" && sp.FG == pal.Type {
			hasCtxType = true
		}
		if tok == "Options" && sp.FG == pal.Type {
			hasOptsType = true
		}
		if tok == "LexState" && sp.FG == pal.Type {
			hasRetType = true
		}
		if tok == "Bar" && sp.FG == pal.Number {
			hasBodySel = true
		}
	}
	if !hasCtxType || !hasOptsType || !hasRetType || !hasBodySel {
		t.Fatalf("expected Context/Options/LexState->Type (%v/%v/%v) and Bar->Number (%v), got %+v", hasCtxType, hasOptsType, hasRetType, hasBodySel, oneSpans)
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

	// Composite literals, slice bounds (not confused with Field:), generic calls, type assertions, and map/chan types.
	litLine := "\tsp := Span{Start: text[lo:hi], End: Load[pkg.Config](path)}"
	litSpans := h.Line("app.go", litLine)
	wantLit := map[string]tcell.Color{
		"Span":   pal.Type,
		"Start":  pal.Number,
		"End":    pal.Number,
		"Load":   pal.Func,
		"Config": pal.Type,
	}
	for _, sp := range litSpans {
		tok := litLine[sp.Start:sp.End]
		if tok == "lo" || tok == "hi" || tok == "pkg" || tok == "text" {
			t.Fatalf("expected %q to stay plain FG (not slice bound as struct key or package as type), got %+v", tok, litSpans)
		}
		delete(wantLit, tok)
		_ = sp
	}
	// Verify exact colors on composite literal, generic call, and type expressions.
	for tok, wantFG := range map[string]tcell.Color{
		"Span":   pal.Type,
		"Start":  pal.Number,
		"End":    pal.Number,
		"Load":   pal.Func,
		"Config": pal.Type,
	} {
		found := false
		for _, sp := range litSpans {
			if litLine[sp.Start:sp.End] == tok && sp.FG == wantFG {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("expected %q highlighted with %v in %q, got %+v", tok, wantFG, litLine, litSpans)
		}
	}

	// Type assertions, map[K]V, chan T, new(T), multiline params, interface methods, and switch case exclusion.
	extraCases := []struct {
		line    string
		want    map[string]tcell.Color
		plainFG []string
	}{
		{
			line:    "\tm := make(map[langID][]*pkg.Slot); ch := make(chan watch.Batch, 1)",
			want:    map[string]tcell.Color{"make": pal.Warning, "map": pal.Keyword, "langID": pal.Type, "Slot": pal.Type, "chan": pal.Keyword, "Batch": pal.Type},
			plainFG: []string{"m", "pkg", "ch", "watch"},
		},
		{
			line:    "\tif fl, ok := w.(http.Flusher); ok { mu := new(sync.RWMutex); _ = mu }",
			want:    map[string]tcell.Color{"Flusher": pal.Type, "new": pal.Warning, "RWMutex": pal.Type},
			plainFG: []string{"fl", "w", "http", "sync"},
		},
		{
			line:    "\tctx context.Context,",
			want:    map[string]tcell.Color{"Context": pal.Type},
			plainFG: []string{"ctx", "context"},
		},
		{
			line:    "\tFetch(ctx context.Context) (*Response, error)",
			want:    map[string]tcell.Color{"Fetch": pal.Func, "Context": pal.Type, "Response": pal.Type, "error": pal.Type},
			plainFG: []string{"ctx", "context"},
		},
		{
			line:    "\tcase *ast.Ident: return Span{Start: 0}",
			want:    map[string]tcell.Color{"case": pal.Keyword, "Ident": pal.Type, "return": pal.Keyword, "Span": pal.Type, "Start": pal.Number},
			plainFG: []string{"ast"},
		},
		{
			line:    "func Apply(fn func(x CustomIn) CustomOut, ctx context.Context) Result {",
			want:    map[string]tcell.Color{"func": pal.Keyword, "Apply": pal.Func, "CustomIn": pal.Type, "CustomOut": pal.Type, "Context": pal.Type, "Result": pal.Type},
			plainFG: []string{"fn", "x", "ctx", "context"},
		},
		{
			line:    "\tif fn, ok := v.(func(x Foo) Bar); ok && c.Ready {",
			want:    map[string]tcell.Color{"if": pal.Keyword, "func": pal.Keyword, "Foo": pal.Type, "Bar": pal.Type, "Ready": pal.Number},
			plainFG: []string{"fn", "ok", "v", "x", "c"},
		},
		{
			line:    "\t) && c.Ready {",
			want:    map[string]tcell.Color{"Ready": pal.Number},
			plainFG: []string{"c"},
		},
		{
			line: "\t) (*App, error) {",
			want: map[string]tcell.Color{"App": pal.Type, "error": pal.Type},
		},
		{
			line:    "\tgetChan(ctx) <- msg",
			want:    map[string]tcell.Color{"getChan": pal.Func},
			plainFG: []string{"ctx", "msg"},
		},
		{
			line:    "type Writer interface { Write(p []byte) (n int, err CustomErr) }",
			want:    map[string]tcell.Color{"type": pal.Keyword, "Writer": pal.Type, "interface": pal.Keyword, "Write": pal.Func, "byte": pal.Type, "int": pal.Type},
			plainFG: []string{"p", "n", "err"},
		},
		{
			line: "\tOld, New *FileDiff",
			want: map[string]tcell.Color{"Old": pal.Number, "New": pal.Number, "FileDiff": pal.Type},
		},
		{
			line:    "\tFG, BG tcell.Color",
			want:    map[string]tcell.Color{"FG": pal.Number, "BG": pal.Number, "Color": pal.Type},
			plainFG: []string{"tcell"},
		},
		{
			line:    "\tapp *App,",
			want:    map[string]tcell.Color{"App": pal.Type},
			plainFG: []string{"app"},
		},
		{
			line:    "\titems []Span,",
			want:    map[string]tcell.Color{"Span": pal.Type},
			plainFG: []string{"items"},
		},
		{
			line:    "\tcfg atomic.Pointer[pkg.Config],",
			want:    map[string]tcell.Color{"Pointer": pal.Type, "Config": pal.Type},
			plainFG: []string{"cfg", "atomic", "pkg"},
		},
		{
			line: "\tclose() error",
			want: map[string]tcell.Color{"close": pal.Func, "error": pal.Type},
		},
		{
			line:    "\tfetcher.baseURL[SourceECMWF] = server.URL",
			want:    map[string]tcell.Color{"baseURL": pal.Number, "SourceECMWF": pal.Number, "URL": pal.Number},
			plainFG: []string{"fetcher", "server"},
		},
		{
			line: "\t\tModel: ModelECMWF, North: 45, West: -5,",
			want: map[string]tcell.Color{"Model": pal.Number, "ModelECMWF": pal.Number, "North": pal.Number, "45": pal.Number, "West": pal.Number, "5": pal.Number},
		},
		{
			line: "\t\t{ModelRAP, 13, 20, []int{0, 18}, 11},",
			want: map[string]tcell.Color{"ModelRAP": pal.Number, "13": pal.Number, "int": pal.Type, "18": pal.Number},
		},
		{
			line: "\tStateNormal LexState = iota",
			want: map[string]tcell.Color{"StateNormal": pal.Number, "LexState": pal.Type, "iota": pal.Number},
		},
		{
			line: "const maxLineBytes = 4096",
			want: map[string]tcell.Color{"const": pal.Keyword, "maxLineBytes": pal.Number, "4096": pal.Number},
		},
		{
			line:    "\tServer := httptest.NewServer(h); for i := 0; i < N; i++ {",
			want:    map[string]tcell.Color{"NewServer": pal.Func, "for": pal.Keyword, "0": pal.Number},
			plainFG: []string{"Server", "httptest", "h", "i", "N"},
		},
		{
			line:    "\tFlags |= FlagAsync; Count++; Ch <- EventOK; use(&Config, *ResultPtr, 2*MaxItems, flags&FlagMask)",
			want:    map[string]tcell.Color{"FlagAsync": pal.Number, "EventOK": pal.Number, "use": pal.Func, "2": pal.Number, "MaxItems": pal.Number, "FlagMask": pal.Number},
			plainFG: []string{"Flags", "Count", "Ch", "Config", "ResultPtr", "flags"},
		},
		{
			line:    "\tglobalClient *http.Client = newClient()",
			want:    map[string]tcell.Color{"Client": pal.Type, "newClient": pal.Func},
			plainFG: []string{"globalClient", "http"},
		},
		{
			line:    "func WithHandlers(opts ...Option, handlers ...pkg.Handler) {",
			want:    map[string]tcell.Color{"func": pal.Keyword, "WithHandlers": pal.Func, "Option": pal.Type, "Handler": pal.Type},
			plainFG: []string{"opts", "handlers", "pkg"},
		},
		{
			line:    "\tpkg.BaseModel `json:\",inline\"`",
			want:    map[string]tcell.Color{"BaseModel": pal.Type, "`json:\",inline\"`": pal.Type},
			plainFG: []string{"pkg"},
		},
		{
			line: "\tEmbeddedMeta `yaml:\",inline\"`",
			want: map[string]tcell.Color{"EmbeddedMeta": pal.Type, "`yaml:\",inline\"`": pal.Type},
		},
	}
	for _, tc := range extraCases {
		spans := h.Line("app.go", tc.line)
		for _, plain := range tc.plainFG {
			for _, sp := range spans {
				if tc.line[sp.Start:sp.End] == plain {
					t.Fatalf("expected %q to stay plain FG in %q, got %+v", plain, tc.line, spans)
				}
			}
		}
		for tok, wantFG := range tc.want {
			found := false
			for _, sp := range spans {
				if tc.line[sp.Start:sp.End] == tok && sp.FG == wantFG {
					found = true
					break
				}
			}
			if !found {
				t.Fatalf("expected %q highlighted with %v in %q, got %+v", tok, wantFG, tc.line, spans)
			}
		}
	}
}
