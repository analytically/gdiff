// Package highlight tokenizes source lines with fast native lexers and Chroma fallback.
package highlight

import (
	"path/filepath"
	"sync"
	"unicode/utf8"

	"github.com/alecthomas/chroma/v2"
	"github.com/alecthomas/chroma/v2/lexers"
	"github.com/alecthomas/chroma/v2/styles"
	"github.com/gdamore/tcell/v2"
)

const (
	maxLineBytes   = 1024
	maxCachedFiles = 512
	maxCachedLines = 8000
)

// Span represents a colored byte range within a single line.
type Span struct {
	Start     int
	End       int
	FG        tcell.Color
	Bold      bool
	Italic    bool
	Underline bool
}

// Palette supplies theme-matched colors for enhanced Markdown and Go highlighting.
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
	lexer chroma.Lexer
	lines map[string][]Span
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
	colorMap       map[chroma.TokenType]tcell.Color
}

// SetItalicComments enables or disables italic styling on syntax comments across
// both native fast lexers and Chroma fallback languages, clearing cached spans.
func (h *Highlighter) SetItalicComments(enabled bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.italicComments == enabled {
		return
	}
	h.italicComments = enabled
	h.rebuildCachedPalette()
	h.cache = make(map[string]*fileCache)
	h.order = nil
}

// SetPalette configures theme-matched colors used for Markdown and Go semantic highlights.
func (h *Highlighter) SetPalette(p Palette) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.palette = p
	h.hasPal = true
	h.rebuildCachedPalette()
	h.cache = make(map[string]*fileCache)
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
	if len(text) == 0 || len(text) > maxLineBytes {
		return nil
	}

	h.mu.Lock()
	defer h.mu.Unlock()

	ext := fastExtLower(filePath)
	// Fast path for Markdown, Go, and common repo languages: skip Chroma XML/regexp2 completely.
	fastL := detectFastLang(ext)
	if isMarkdownExt(ext) || ext == ".go" || fastL != langNone {
		key := ext
		fc, ok := h.cache[key]
		if !ok {
			fc = &fileCache{lines: make(map[string][]Span)}
			h.cache[key] = fc
			h.order = append(h.order, key)
		}
		if spans, hit := fc.lines[text]; hit {
			return spans
		}
		var spans []Span
		switch {
		case ext == ".go":
			spans = enhanceGoLine(text, nil, h.effectivePalette())
		case isMarkdownExt(ext):
			spans = highlightMarkdownLine(text, h.effectivePalette())
		default:
			spans = highlightFastLine(fastL, text, h.effectivePalette())
		}
		if len(fc.lines) >= maxCachedLines {
			fc.lines = make(map[string][]Span)
		}
		fc.lines[text] = spans
		return spans
	}

	fc, ok := h.cache[filePath]
	if !ok {
		lexKey := ext
		if lexKey == "" {
			lexKey = filepath.Base(filePath)
		}
		lex, lCached := h.extLexerCache[lexKey]
		if !lCached {
			lex = lexers.Match(filePath)
			if lex != nil {
				lex = chroma.Coalesce(lex)
			}
			h.extLexerCache[lexKey] = lex
		}
		fc = &fileCache{
			lexer: lex,
			lines: make(map[string][]Span),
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
		return nil
	}
	if spans, hit := fc.lines[text]; hit {
		return spans
	}

	safeText := sanitizeValidUTF8SameLen(text)
	it, err := fc.lexer.Tokenise(nil, safeText)
	if err != nil {
		fc.lines[text] = nil
		return nil
	}

	var spans []Span
	offset := 0
	textLen := len(text)
	for tok := it(); tok != chroma.EOF; tok = it() {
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
		fg, bold, italic, underline := h.resolveStyle(tok.Type)
		if fg != tcell.ColorDefault {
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

	if len(fc.lines) >= maxCachedLines {
		fc.lines = make(map[string][]Span)
	}
	fc.lines[text] = spans
	return spans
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
	if entry.Colour.IsSet() {
		col = tcell.NewRGBColor(int32(entry.Colour.Red()), int32(entry.Colour.Green()), int32(entry.Colour.Blue()))
	}
	h.colorMap[tt] = col
	return col, bold, italic, underline
}

func sanitizeValidUTF8SameLen(s string) string {
	if utf8.ValidString(s) {
		return s
	}
	b := []byte(s)
	for i := 0; i < len(b); {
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
