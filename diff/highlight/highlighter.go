// Package highlight tokenizes source lines with fast native lexers and Chroma fallback.
package highlight

import (
	"iter"
	"path/filepath"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/alecthomas/chroma/v3"
	"github.com/alecthomas/chroma/v3/lexers"
	"github.com/alecthomas/chroma/v3/styles"
	"github.com/gdamore/tcell/v2"
)

var noEnsureLFOpt = chroma.WithEnsureLF(false)

const (
	maxLineBytes   = 4096
	maxCachedFiles = 512
	maxCachedLines = 8000
)

// LexState tracks cross-line lexical context (multiline comments, raw/triple strings,
// fenced code blocks, embedded <script>/<style>, and shell heredocs).
// StateNormal is the zero-value initial state; internal state tags occupy the low 8 bits
// and pack language-specific payload (hash counts, nesting depth, sub-lexer state, or
// interned heredoc delimiter IDs) into the upper 24 bits.
type LexState uint32

const (
	// StateNormal is the default top-level lexical state at the start of a file or hunk.
	StateNormal LexState = iota

	stateBlockComment
	stateRawString
	stateTripleDouble        // """...""" with backslash escaping (Python, Java, Swift, TOML, Elixir)
	stateTripleSingle        // '''...''' with backslash escaping (Python, Elixir)
	statePyRawTripleDouble   // Python r"""...""" (backslash still escapes closing quote, no escape spans)
	statePyRawTripleSingle   // Python r'''...''' (backslash still escapes closing quote, no escape spans)
	stateLiteralTripleDouble // """...""" with literal backslashes (Kotlin, raw Elixir ~S""")
	stateLiteralTripleSingle // '''...''' with literal backslashes (TOML, raw Elixir ~S''' / ~C''')
	stateHTMLComment
	stateHTMLTag
	stateRustRaw
	stateSQLDollarQuote
	stateNixMultilineString
	stateDockerCont
	stateShellHeredoc
	stateShellHeredocDash
	stateMarkdownFence
	stateHTMLScript
	stateHTMLStyle
	stateHTMLScriptTag
	stateHTMLStyleTag
)

func (s LexState) base() LexState {
	return s & 0xff
}

// SupportsMultilineState reports whether filePath has cross-line lexical state
// (multiline block comments, raw/triple strings, heredocs, code fences, or embedded <script>/<style>).
func SupportsMultilineState(filePath string) bool {
	ext := fastExtLower(filePath)
	switch detectLangPath(filePath, ext) {
	case langGo, langMarkdown, langC, langRust, langJS, langPython, langSQL,
		langJava, langSwift, langKotlin, langZig, langHTML, langCSS, langHCL,
		langProto, langJSON, langTOML, langShell, langNix, langDockerfile,
		langAsm, langPTX:
		return true
	case langYAML, langRuby, langIgnore, langGitAttributes:
		return false
	default:
		return ext == ".ex" || ext == ".exs"
	}
}

func emptyLineLexState(in LexState) LexState {
	if in == stateDockerCont {
		return StateNormal
	}
	if in.base() == stateMarkdownFence {
		isTilde, fenceLen, fenceLang, subIn := unpackMarkdownFenceState(in)
		if fenceLang == langDockerfile && subIn == stateDockerCont {
			return packMarkdownFenceState(isTilde, fenceLen, fenceLang, StateNormal)
		}
	}
	return in
}

func elixirTripleStateParams(in LexState) (quote byte, raw bool, ok bool) {
	switch in {
	case stateTripleDouble:
		return '"', false, true
	case stateTripleSingle:
		return '\'', false, true
	case stateLiteralTripleDouble:
		return '"', true, true
	case stateLiteralTripleSingle:
		return '\'', true, true
	default:
		return 0, false, false
	}
}

func isRawElixirHeredoc(text string, i int) bool {
	return i >= 2 && text[i-2] == '~' && text[i-1] >= 'A' && text[i-1] <= 'Z' && (i == 2 || !isFastIdentPart(text[i-3]))
}

// DetectLangByShebang maps a '#!' first line to a synthetic filename so
// extensionless scripts get syntax highlighting (matching GitHub's behavior).
func DetectLangByShebang(firstLine string) string {
	if !strings.HasPrefix(firstLine, "#!") {
		return ""
	}
	line := strings.TrimSpace(firstLine[2:])
	fields := strings.Fields(line)
	if len(fields) == 0 {
		return ""
	}
	cmd := filepath.Base(fields[0])
	if cmd == "env" {
		for _, f := range fields[1:] {
			if strings.HasPrefix(f, "-") || strings.Contains(f, "=") {
				continue
			}
			cmd = filepath.Base(f)
			break
		}
	}
	switch {
	case cmd == "sh" || cmd == "bash" || cmd == "zsh" || cmd == "dash" || cmd == "ksh" || cmd == "ash":
		return "script.sh"
	case strings.HasPrefix(cmd, "python"):
		return "script.py"
	case cmd == "node" || cmd == "nodejs" || cmd == "deno" || cmd == "bun":
		return "script.js"
	case cmd == "ruby":
		return "script.rb"
	case cmd == "perl":
		return "script.pl"
	case strings.HasPrefix(cmd, "lua"):
		return "script.lua"
	case strings.HasPrefix(cmd, "tclsh") || cmd == "wish" || cmd == "expect":
		return "script.tcl"
	case cmd == "awk" || cmd == "gawk":
		return "script.awk"
	default:
		return ""
	}
}

// Span represents a colored byte range within a single line.
type Span struct {
	Start     int
	End       int
	FG        tcell.Color
	Bold      bool
	Italic    bool
	Underline bool
}

// Palette supplies theme-matched colors for syntax highlighting.
type Palette struct {
	FG               tcell.Color
	Muted            tcell.Color
	Accent           tcell.Color
	Keyword          tcell.Color
	Type             tcell.Color
	Func             tcell.Color
	String           tcell.Color
	Number           tcell.Color
	Warning          tcell.Color
	Error            tcell.Color
	Comment          tcell.Color
	NoItalicComments bool
}

func (p Palette) commentItalic() bool {
	return !p.NoItalicComments
}

type fileCache struct {
	lexer  chroma.Lexer
	lines  map[string][]Span
	states map[string]LexState
}

// Highlighter performs lazy, viewport-only syntax highlighting with bounded caching.
type Highlighter struct {
	mu             sync.Mutex
	style          *chroma.Style
	palette        Palette
	cachedPal      Palette
	hasPal         bool
	italicComments bool
	cache          map[string]*fileCache
	extLexerCache  map[string]chroma.Lexer
	order          []string
	heredocs       []shellHeredocSpec
	colorMap       map[chroma.TokenType]tcell.Color
}

// SetItalicComments enables or disables italic styling on syntax comments across
// both native lexers and Chroma fallback languages, clearing cached spans.
func (h *Highlighter) SetItalicComments(enabled bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.italicComments == enabled {
		return
	}
	h.italicComments = enabled
	h.rebuildCachedPalette()
	h.cache = make(map[string]*fileCache)
	h.colorMap = make(map[chroma.TokenType]tcell.Color)
	h.order = nil
}

// SetPalette configures theme-matched colors used for semantic syntax highlights.
func (h *Highlighter) SetPalette(p Palette) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.palette = p
	h.hasPal = true
	h.rebuildCachedPalette()
	h.cache = make(map[string]*fileCache)
	h.colorMap = make(map[chroma.TokenType]tcell.Color)
	h.order = nil
}

// New creates a Highlighter for the given chroma style name.
func New(styleName string) *Highlighter {
	st := styles.Get(styleName)
	if st == nil {
		st = styles.Fallback
	}
	h := &Highlighter{
		style:          st,
		italicComments: true,
		cache:          make(map[string]*fileCache),
		extLexerCache:  make(map[string]chroma.Lexer),
		colorMap:       make(map[chroma.TokenType]tcell.Color),
	}
	h.rebuildCachedPalette()
	return h
}

// SetStyle switches the active chroma style and clears cached tokens.
func (h *Highlighter) SetStyle(styleName string) {
	st := styles.Get(styleName)
	if st == nil {
		st = styles.Fallback
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.style = st
	h.cache = make(map[string]*fileCache)
	h.extLexerCache = make(map[string]chroma.Lexer)
	h.order = nil
	h.colorMap = make(map[chroma.TokenType]tcell.Color)
	h.rebuildCachedPalette()
}

// Line returns syntax-highlight spans for a single line of filePath.
// Returns nil when no lexer matches or the line is too large.
func (h *Highlighter) Line(filePath, text string) []Span {
	spans, _ := h.LineState(filePath, text, StateNormal)
	return spans
}

// NextLexState advances the cross-line lexical state over text without allocating
// syntax spans or acquiring the highlighter cache lock (except for shell heredoc interning).
func (h *Highlighter) NextLexState(filePath, text string, in LexState) LexState {
	if len(text) == 0 {
		return emptyLineLexState(in)
	}
	ext := fastExtLower(filePath)
	lang := detectLangPath(filePath, ext)
	if lang == langShell {
		h.mu.Lock()
		defer h.mu.Unlock()
		if in != StateNormal {
			if spec, ok := h.lookupHeredocLocked(in); ok {
				if isShellHeredocClose(text, spec) {
					return StateNormal
				}
				return in
			}
			return StateNormal
		}
		if spec, ok := parseShellHeredocOpener(text); ok {
			return h.internHeredocLocked(spec)
		}
		return StateNormal
	}
	if lang != langNone {
		return nextLangLexState(lang, text, in)
	}
	if ext != ".ex" && ext != ".exs" {
		return StateNormal
	}
	n := len(text)
	i := 0
	if q, raw, ok := elixirTripleStateParams(in); ok {
		end, closed := scanTripleQuote(text, 0, q, raw)
		if !closed {
			return in
		}
		i = end
	}
	for i < n {
		ch := text[i]
		if ch == '#' {
			break
		}
		if (ch == '"' || ch == '\'') && i+2 < n && text[i+1] == ch && text[i+2] == ch && !(i > 0 && text[i-1] == '?') {
			raw := isRawElixirHeredoc(text, i)
			end, closed := scanTripleQuote(text, i+3, ch, raw)
			if !closed {
				if raw {
					if ch == '"' {
						return stateLiteralTripleDouble
					}
					return stateLiteralTripleSingle
				}
				if ch == '"' {
					return stateTripleDouble
				}
				return stateTripleSingle
			}
			i = end
			continue
		}
		if ch == '"' || ch == '\'' {
			if i > 0 && text[i-1] == '?' {
				i++
				continue
			}
			q := ch
			i++
			for i < n {
				if text[i] == '\\' && i+1 < n {
					i += 2
					continue
				}
				if text[i] == q {
					i++
					break
				}
				i++
			}
			continue
		}
		i++
	}
	return StateNormal
}

// LineState highlights a single line starting from lexical state in and returns
// the resulting spans and ending lexical state for multiline constructs.
func (h *Highlighter) LineState(filePath, text string, in LexState) ([]Span, LexState) {
	if len(text) == 0 {
		return nil, emptyLineLexState(in)
	}
	if len(text) > maxLineBytes {
		return nil, h.NextLexState(filePath, text, in)
	}

	h.mu.Lock()
	defer h.mu.Unlock()

	ext := fastExtLower(filePath)
	lang := detectLangPath(filePath, ext)
	isElixir := ext == ".ex" || ext == ".exs"
	if in != StateNormal {
		switch {
		case lang == langShell:
			return h.highlightShellHeredocLineLocked(text, in)
		case lang != langNone:
			return highlightLangLineState(lang, text, h.effectivePalette(), in)
		case isElixir:
			if q, raw, ok := elixirTripleStateParams(in); ok {
				end, closed := scanTripleQuote(text, 0, q, raw)
				head := Span{Start: 0, End: end, FG: h.effectivePalette().String}
				if !closed {
					return appendSpan(nil, len(text), head), in
				}
				if end >= len(text) {
					return appendSpan(nil, len(text), head), StateNormal
				}
				restSpans, out := h.chromaLineStateLocked(filePath, ext, text[end:], true)
				if head.FG == tcell.ColorDefault {
					combined := make([]Span, 0, len(restSpans))
					for _, sp := range restSpans {
						sp.Start += end
						sp.End += end
						combined = append(combined, sp)
					}
					return combined, out
				}
				combined := make([]Span, 0, 1+len(restSpans))
				startIdx := 0
				if len(restSpans) > 0 && restSpans[0].Start == 0 && restSpans[0].FG == head.FG &&
					!restSpans[0].Bold && !restSpans[0].Italic && !restSpans[0].Underline {
					head.End = end + restSpans[0].End
					startIdx = 1
				}
				combined = append(combined, head)
				for _, sp := range restSpans[startIdx:] {
					sp.Start += end
					sp.End += end
					combined = append(combined, sp)
				}
				return combined, out
			}
		}
	}

	// Native zero-regex scanner path for all 25 built-in languages.
	if lang != langNone {
		key := langCacheKey(ext, lang)
		fc, ok := h.cache[key]
		if !ok {
			fc = &fileCache{lines: make(map[string][]Span), states: make(map[string]LexState)}
			h.cache[key] = fc
		}
		if spans, hit := fc.lines[text]; hit {
			out := fc.states[text]
			if lang == langShell && out == StateNormal {
				if spec, ok := parseShellHeredocOpener(text); ok {
					out = h.internHeredocLocked(spec)
				}
			}
			return spans, out
		}
		spans, out := highlightLangLineState(lang, text, h.effectivePalette(), StateNormal)
		if lang == langShell && out == StateNormal {
			if spec, ok := parseShellHeredocOpener(text); ok {
				out = h.internHeredocLocked(spec)
			}
		}
		if len(fc.lines) >= maxCachedLines {
			fc.lines = make(map[string][]Span)
			fc.states = make(map[string]LexState)
		}
		fc.lines[text] = spans
		if out != StateNormal && lang != langShell {
			fc.states[text] = out
		}
		return spans, out
	}

	return h.chromaLineStateLocked(filePath, ext, text, isElixir)
}

func (h *Highlighter) chromaLineStateLocked(filePath, ext, text string, isElixir bool) ([]Span, LexState) {
	fc, ok := h.cache[filePath]
	if !ok {
		lexKey := ext
		if lexKey == "" {
			lexKey = filepath.Base(filePath)
		}
		lex, lCached := h.extLexerCache[lexKey]
		if !lCached {
			matchName := filePath
			if alias := chromaMatchAlias(ext); alias != "" {
				matchName = alias
			}
			lex = lexers.Match(matchName)
			if lex != nil {
				lex = chroma.Coalesce(lex)
			}
			h.extLexerCache[lexKey] = lex
		}
		fc = &fileCache{
			lexer: lex,
			lines: make(map[string][]Span),
		}
		if isElixir {
			fc.states = make(map[string]LexState)
		}
		if len(h.cache) >= maxCachedFiles {
			evict := h.order[0]
			h.order = h.order[1:]
			delete(h.cache, evict)
		}
		h.cache[filePath] = fc
		h.order = append(h.order, filePath)
	}
	if fc.lexer == nil {
		return nil, StateNormal
	}
	if spans, hit := fc.lines[text]; hit {
		return spans, fc.states[text]
	}

	out := StateNormal
	if isElixir {
		out = h.NextLexState(filePath, text, StateNormal)
	}

	safeText := sanitizeValidUTF8SameLen(text)
	it, err := fc.lexer.Tokenise(safeText, noEnsureLFOpt)
	if err != nil {
		fc.lines[text] = nil
		if out != StateNormal {
			fc.states[text] = out
		}
		return nil, out
	}

	spans := h.collectChromaSpansLocked(it, len(text))

	if len(fc.lines) >= maxCachedLines {
		fc.lines = make(map[string][]Span)
		if isElixir {
			fc.states = make(map[string]LexState)
		}
	}
	fc.lines[text] = spans
	if out != StateNormal {
		fc.states[text] = out
	}
	return spans, out
}

// collectChromaSpansLocked consumes a Chroma v3 token iterator while recovering
// any mid-stream lexer/timeout panic as required by chroma.Lexer.Tokenise.
func (h *Highlighter) collectChromaSpansLocked(it iter.Seq[chroma.Token], textLen int) (spans []Span) {
	defer func() {
		_ = recover()
	}()
	offset := 0
	for tok := range it {
		if offset >= textLen {
			break
		}
		n := len(tok.Value)
		if n == 0 {
			continue
		}
		end := offset + n
		if end > textLen {
			end = textLen
		}
		if end <= offset {
			break
		}
		if tok.Type == chroma.TextWhitespace || isWhitespaceOnly(tok.Value) {
			offset = end
			continue
		}
		fg, bold, italic, underline := h.resolveStyle(tok.Type)
		if fg != tcell.ColorDefault || bold || italic || underline {
			if len(spans) > 0 && spans[len(spans)-1].End == offset && spans[len(spans)-1].FG == fg &&
				spans[len(spans)-1].Bold == bold && spans[len(spans)-1].Italic == italic && spans[len(spans)-1].Underline == underline {
				spans[len(spans)-1].End = end
			} else {
				spans = append(spans, Span{
					Start:     offset,
					End:       end,
					FG:        fg,
					Bold:      bold,
					Italic:    italic,
					Underline: underline,
				})
			}
		}
		offset = end
	}
	return spans
}

func isWhitespaceOnly(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c != ' ' && c != '\t' && c != '\n' && c != '\r' {
			return false
		}
	}
	return true
}

func chromaMatchAlias(ext string) string {
	switch ext {
	case ".pascal":
		return "file.pas"
	case ".props", ".targets", ".xaml", ".slnx":
		return "file.xml"
	case ".gitconfig":
		return "file.ini"
	case ".nimble":
		return "file.nim"
	case ".vy":
		return "file.py"
	case ".less":
		return "file.css"
	case ".jinja2", ".j2":
		return "file.html"
	case ".ru":
		return "file.rb"
	case ".gitmodules", ".npmrc":
		return "file.ini"
	case ".bazelrc":
		return "file.properties"
	case ".cshtml":
		return "file.html"
	case ".wxs":
		return "file.xml"
	default:
		return ""
	}
}

func (h *Highlighter) resolveStyle(tt chroma.TokenType) (tcell.Color, bool, bool, bool) {
	entry := h.style.Get(tt)
	bold := entry.Bold == chroma.Yes
	italic := entry.Italic == chroma.Yes
	if !h.italicComments && tt.InCategory(chroma.Comment) {
		italic = false
	}
	underline := entry.Underline == chroma.Yes
	if c, ok := h.colorMap[tt]; ok {
		return c, bold, italic, underline
	}
	col := tcell.ColorDefault
	if h.hasPal {
		switch {
		case tt.InCategory(chroma.Comment) && h.palette.Comment != 0:
			col = h.palette.Comment
		case (tt == chroma.LiteralStringEscape || tt == chroma.LiteralStringInterpol || tt == chroma.LiteralStringAffix) && h.palette.Warning != 0:
			col = h.palette.Warning
		case tt.InSubCategory(chroma.LiteralNumber) && h.palette.Number != 0:
			col = h.palette.Number
		case tt.InSubCategory(chroma.LiteralString) && h.palette.String != 0:
			col = h.palette.String
		case tt == chroma.KeywordConstant && h.palette.Number != 0:
			col = h.palette.Number
		case tt == chroma.KeywordType && h.palette.Type != 0:
			col = h.palette.Type
		case tt.InCategory(chroma.Keyword) && h.palette.Keyword != 0:
			col = h.palette.Keyword
		case (tt == chroma.NameFunction || tt == chroma.NameFunctionMagic) && h.palette.Func != 0:
			col = h.palette.Func
		case (tt == chroma.NameBuiltin || tt == chroma.NameBuiltinPseudo) && h.palette.Warning != 0:
			col = h.palette.Warning
		case (tt == chroma.NameClass || tt == chroma.NameException) && h.palette.Type != 0:
			col = h.palette.Type
		case tt == chroma.NameConstant && h.palette.Number != 0:
			col = h.palette.Number
		case tt == chroma.NameDecorator && h.palette.Accent != 0:
			col = h.palette.Accent
		case tt == chroma.NameTag && h.palette.Keyword != 0:
			col = h.palette.Keyword
		case (tt == chroma.NameAttribute || tt == chroma.NameProperty) && h.palette.Type != 0:
			col = h.palette.Type
		case (tt == chroma.NameNamespace || tt == chroma.Text || tt.InCategory(chroma.Punctuation) || tt.InCategory(chroma.Operator) || tt.InSubCategory(chroma.Name)) && h.palette.FG != 0:
			col = h.palette.FG
		}
	}
	if col == tcell.ColorDefault && entry.Colour.IsSet() {
		col = tcell.NewRGBColor(int32(entry.Colour.Red()), int32(entry.Colour.Green()), int32(entry.Colour.Blue()))
		if h.hasPal && col == tcell.NewRGBColor(0xe6, 0xed, 0xf3) && h.palette.FG != 0 {
			col = h.palette.FG
		}
	}
	h.colorMap[tt] = col
	return col, bold, italic, underline
}

func sanitizeValidUTF8SameLen(s string) string {
	if utf8.ValidString(s) && strings.IndexByte(s, '\r') < 0 {
		return s
	}
	b := []byte(s)
	for i := 0; i < len(b); {
		if b[i] == '\r' {
			// Preserve exact 1-to-1 byte offsets while keeping LF line endings for Chroma regex anchors.
			if i+1 < len(b) && b[i+1] == '\n' {
				b[i] = ' '
			} else {
				b[i] = '\n'
			}
			i++
			continue
		}
		if b[i] < utf8.RuneSelf {
			i++
			continue
		}
		r, size := utf8.DecodeRune(b[i:])
		if r == utf8.RuneError && size == 1 {
			b[i] = ' '
			i++
			continue
		}
		i += size
	}
	return string(b)
}

func (h *Highlighter) effectivePalette() Palette {
	return h.cachedPal
}

func (h *Highlighter) rebuildCachedPalette() {
	var p Palette
	if h.hasPal {
		p = h.palette
	} else if h.style != nil {
		p = h.paletteFromStyle()
	} else {
		p = defaultPalette()
	}
	if !h.italicComments {
		p.NoItalicComments = true
	}
	h.cachedPal = p
}

func (h *Highlighter) paletteFromStyle() Palette {
	pick := func(tt chroma.TokenType) tcell.Color {
		c, _, _, _ := h.resolveStyle(tt)
		return c
	}
	fg := pick(chroma.Text)
	comment := pick(chroma.Comment)
	kw := pick(chroma.Keyword)
	typ := pick(chroma.KeywordType)
	if typ == tcell.ColorDefault {
		typ = pick(chroma.NameClass)
	}
	fn := pick(chroma.NameFunction)
	str := pick(chroma.LiteralString)
	num := pick(chroma.LiteralNumber)
	errCol := pick(chroma.GenericError)
	return Palette{
		FG:      fg,
		Muted:   comment,
		Accent:  fn,
		Keyword: kw,
		Type:    typ,
		Func:    fn,
		String:  str,
		Number:  num,
		Warning: num,
		Error:   errCol,
		Comment: comment,
	}
}

func defaultPalette() Palette {
	return Palette{
		FG:      tcell.NewRGBColor(192, 202, 245),
		Muted:   tcell.NewRGBColor(110, 118, 145),
		Accent:  tcell.NewRGBColor(122, 162, 247),
		Keyword: tcell.NewRGBColor(187, 154, 247),
		Type:    tcell.NewRGBColor(42, 195, 222),
		Func:    tcell.NewRGBColor(122, 162, 247),
		String:  tcell.NewRGBColor(158, 206, 106),
		Number:  tcell.NewRGBColor(255, 158, 100),
		Warning: tcell.NewRGBColor(224, 175, 104),
		Error:   tcell.NewRGBColor(247, 118, 142),
		Comment: tcell.NewRGBColor(102, 112, 148),
	}
}
