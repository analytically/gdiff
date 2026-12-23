package highlight

import (
	"path/filepath"
	"strings"
)

const (
	maxHeredocSpecs    = 256
	maxHeredocDelimLen = 64
)

type shellHeredocSpec struct {
	delim     string
	stripTabs bool
	embedFile string // synthetic filename (e.g. "heredoc.c"), or "" for plain string coloring
}

func (s LexState) base() LexState {
	return s & 0xff
}

func packHeredocState(id uint32, stripTabs bool) LexState {
	base := StateShellHeredoc
	if stripTabs {
		base = StateShellHeredocDash
	}
	return base | LexState(id<<8)
}

func unpackHeredocID(s LexState) (id uint32, stripTabs bool, ok bool) {
	b := s.base()
	if b != StateShellHeredoc && b != StateShellHeredocDash {
		return 0, false, false
	}
	return uint32(s >> 8), b == StateShellHeredocDash, true
}

func (h *Highlighter) internHeredocLocked(spec shellHeredocSpec) LexState {
	for i, existing := range h.heredocs {
		if existing == spec {
			return packHeredocState(uint32(i+1), spec.stripTabs)
		}
	}
	if len(h.heredocs) >= maxHeredocSpecs {
		return StateNormal
	}
	h.heredocs = append(h.heredocs, spec)
	return packHeredocState(uint32(len(h.heredocs)), spec.stripTabs)
}

func (h *Highlighter) lookupHeredocLocked(s LexState) (shellHeredocSpec, bool) {
	id, _, ok := unpackHeredocID(s)
	if !ok || id == 0 || int(id) > len(h.heredocs) {
		return shellHeredocSpec{}, false
	}
	return h.heredocs[id-1], true
}

func isHeredocDelimStart(b byte) bool {
	return (b >= 'A' && b <= 'Z') || (b >= 'a' && b <= 'z') || b == '_'
}

func isHeredocDelimChar(b byte) bool {
	return isHeredocDelimStart(b) || (b >= '0' && b <= '9') || b == '-' || b == '.'
}

// inferHeredocEmbedFile picks an embedded synthetic filename from the heredoc delimiter
// or opener command/redirect (e.g. `cat <<'C'` -> "heredoc.c", `> out.py` -> "heredoc.py").
func inferHeredocEmbedFile(openerLine, delim string, opIdx int) string {
	switch strings.ToUpper(delim) {
	case "C", "ANSI_C", "SRC_C":
		return "heredoc.c"
	case "CC", "CPP", "CXX", "H", "HPP":
		return "heredoc.cpp"
	case "CU", "CUDA", "CUH":
		return "heredoc.cu"
	case "GO", "GOLANG":
		return "heredoc.go"
	case "PY", "PYTHON", "PY3":
		return "heredoc.py"
	case "JS", "NODE", "MJS", "CJS":
		return "heredoc.js"
	case "TS", "TYPESCRIPT":
		return "heredoc.ts"
	case "RS", "RUST":
		return "heredoc.rs"
	case "SH", "BASH", "SHELL", "ZSH":
		return "heredoc.sh"
	case "JSON":
		return "heredoc.json"
	case "YAML", "YML":
		return "heredoc.yaml"
	case "TOML":
		return "heredoc.toml"
	case "SQL":
		return "heredoc.sql"
	case "HTML", "HTM":
		return "heredoc.html"
	case "XML":
		return "heredoc.xml"
	case "CSS":
		return "heredoc.css"
	case "MD", "MARKDOWN":
		return "heredoc.md"
	}

	// Scan all `>` redirects (skipping fd dups like `2>&1` and `2>/dev/null` when
	// followed by a real target like `> "$tmp/test.c"`).
	search := openerLine
	for {
		gt := strings.IndexByte(search, '>')
		if gt < 0 {
			break
		}
		rest := search[gt+1:]
		if strings.HasPrefix(rest, "&") {
			search = rest[1:]
			continue
		}
		rest = strings.TrimLeft(rest, ">")
		rest = strings.TrimSpace(rest)
		if rest == "" {
			break
		}
		tok := rest
		advance := 0
		if tok[0] == '"' || tok[0] == '\'' {
			q := tok[0]
			if end := strings.IndexByte(tok[1:], q); end >= 0 {
				tok = tok[1 : 1+end]
				advance = end + 2
			}
		} else if sp := strings.IndexAny(tok, " \t;|)&"); sp >= 0 {
			tok = tok[:sp]
			advance = sp
		} else {
			advance = len(tok)
		}
		ext := strings.ToLower(filepath.Ext(tok))
		switch ext {
		case ".c", ".h", ".cc", ".cpp", ".cxx", ".hpp", ".cu", ".cuh",
			".go", ".py", ".js", ".ts", ".rs", ".sh", ".bash",
			".json", ".yaml", ".yml", ".toml", ".sql", ".html", ".xml", ".css", ".md":
			return "heredoc" + ext
		}
		if advance <= 0 || advance >= len(rest) {
			break
		}
		search = rest[advance:]
	}

	// Match command hints strictly against the command prefix before `<<`
	// (never against redirect targets or trailing `#` comments).
	prefix := openerLine
	if opIdx >= 0 && opIdx <= len(openerLine) {
		prefix = openerLine[:opIdx]
	}
	fields := strings.Fields(strings.ToLower(prefix))
	for i, f := range fields {
		base := strings.ToLower(filepath.Base(f))
		switch base {
		case "python", "python3":
			return "heredoc.py"
		case "node":
			return "heredoc.js"
		case "psql", "sqlite3":
			return "heredoc.sql"
		case "bash":
			return "heredoc.sh"
		case "sh":
			if i+1 < len(fields) && fields[i+1] == "-s" {
				return "heredoc.sh"
			}
		case "gcc", "clang", "cc", "g++", "clang++":
			if i+2 < len(fields) && fields[i+1] == "-x" {
				switch fields[i+2] {
				case "c++", "cpp":
					return "heredoc.cpp"
				case "c":
					return "heredoc.c"
				}
			}
		}
	}
	return ""
}

// parseShellHeredocOpener scans a single shell line for a heredoc operator (`<<`, `<<-`)
// outside comments and quotes, ignoring bash here-strings (`<<<`) and arithmetic shifts.
func parseShellHeredocOpener(line string) (shellHeredocSpec, bool) {
	n := len(line)
	if n < 3 || !strings.Contains(line, "<<") {
		return shellHeredocSpec{}, false
	}
	inSingle := false
	inDouble := false
	for i := 0; i < n; i++ {
		ch := line[i]
		if inSingle {
			if ch == '\'' {
				inSingle = false
			}
			continue
		}
		if inDouble {
			if ch == '\\' && i+1 < n {
				i++
				continue
			}
			if ch == '"' {
				inDouble = false
			}
			continue
		}
		if ch == '\\' && i+1 < n {
			i++
			continue
		}
		if ch == '#' && (i == 0 || line[i-1] == ' ' || line[i-1] == '\t' || line[i-1] == ';' || line[i-1] == '|' || line[i-1] == '&') {
			return shellHeredocSpec{}, false
		}
		if ch == '\'' {
			inSingle = true
			continue
		}
		if ch == '"' {
			inDouble = true
			continue
		}
		if ch != '<' || i+1 >= n || line[i+1] != '<' {
			continue
		}
		// Skip bash here-string `<<<`.
		if i+2 < n && line[i+2] == '<' {
			i += 2
			continue
		}
		j := i + 2
		stripTabs := false
		if j < n && line[j] == '-' {
			stripTabs = true
			j++
		}
		for j < n && (line[j] == ' ' || line[j] == '\t') {
			j++
		}
		if j >= n {
			return shellHeredocSpec{}, false
		}
		var delim string
		quoted := false
		switch line[j] {
		case '\'', '"':
			q := line[j]
			quoted = true
			j++
			start := j
			for j < n && line[j] != q {
				j++
			}
			if j >= n || j == start {
				return shellHeredocSpec{}, false
			}
			delim = line[start:j]
		case '\\':
			quoted = true
			j++
			start := j
			for j < n && isHeredocDelimChar(line[j]) {
				j++
			}
			if j == start {
				return shellHeredocSpec{}, false
			}
			delim = line[start:j]
		default:
			// Unquoted delimiter must start with a letter or underscore (ignores `(( x << 1 ))`).
			if !isHeredocDelimStart(line[j]) {
				i = j - 1
				continue
			}
			start := j
			for j < n && isHeredocDelimChar(line[j]) {
				j++
			}
			delim = line[start:j]
		}
		if delim == "" || len(delim) > maxHeredocDelimLen {
			return shellHeredocSpec{}, false
		}
		// Reject obvious arithmetic shift expressions like `(( a << b ))` when unquoted.
		if !quoted && strings.Contains(line[:i], "((") && !strings.Contains(line[:i], "))") {
			continue
		}
		return shellHeredocSpec{
			delim:     delim,
			stripTabs: stripTabs,
			embedFile: inferHeredocEmbedFile(line, delim, i),
		}, true
	}
	return shellHeredocSpec{}, false
}

func isShellHeredocClose(line string, spec shellHeredocSpec) bool {
	s := strings.TrimSuffix(line, "\r")
	if spec.stripTabs {
		s = strings.TrimLeft(s, "\t")
	}
	return s == spec.delim
}

func (h *Highlighter) highlightShellHeredocLineLocked(text string, in LexState) ([]Span, LexState) {
	spec, ok := h.lookupHeredocLocked(in)
	if !ok {
		return nil, StateNormal
	}
	pal := h.effectivePalette()
	if isShellHeredocClose(text, spec) {
		return []Span{{Start: 0, End: len(text), FG: pal.String}}, StateNormal
	}
	if spec.embedFile != "" {
		spans, _ := h.lineStateEmbeddedLocked(spec.embedFile, text)
		return spans, in
	}
	return []Span{{Start: 0, End: len(text), FG: pal.String}}, in
}

func (h *Highlighter) lineStateEmbeddedLocked(embedFile, text string) ([]Span, LexState) {
	ext := fastExtLower(embedFile)
	fastL := detectFastLang(ext)
	pal := h.effectivePalette()
	switch {
	case ext == ".go":
		return enhanceGoLineState(text, nil, pal, StateNormal)
	case isMarkdownExt(ext):
		return highlightMarkdownLine(text, pal), StateNormal
	case fastL == langC:
		return highlightCLineState(text, pal, StateNormal)
	case fastL != langNone:
		return highlightFastLineState(fastL, text, pal, StateNormal)
	default:
		return h.chromaLineStateLocked(embedFile, ext, text, ext == ".ex" || ext == ".exs")
	}
}
