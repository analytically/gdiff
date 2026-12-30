package highlight

import (
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/gdamore/tcell/v2"
)

const (
	maxHeredocSpecs    = 256
	maxHeredocDelimLen = 64
)

var (
	shKeywords = map[string]bool{
		"case": true, "do": true, "done": true, "elif": true, "else": true,
		"esac": true, "export": true, "false": true, "fi": true, "for": true,
		"function": true, "if": true, "in": true, "local": true, "readonly": true,
		"return": true, "select": true, "set": true, "then": true, "true": true,
		"unset": true, "until": true, "while": true,
	}

	shBuiltins = map[string]bool{
		"alias": true, "bg": true, "bind": true, "builtin": true, "caller": true,
		"cd": true, "command": true, "compgen": true, "complete": true, "declare": true,
		"dirs": true, "disown": true, "echo": true, "enable": true, "eval": true,
		"exec": true, "exit": true, "fg": true, "getopts": true, "hash": true,
		"help": true, "history": true, "jobs": true, "kill": true, "let": true,
		"logout": true, "mapfile": true, "popd": true, "printf": true, "pushd": true,
		"pwd": true, "read": true, "readarray": true, "shift": true, "shopt": true,
		"source": true, "suspend": true, "test": true, "times": true, "trap": true,
		"type": true, "typeset": true, "ulimit": true, "umask": true, "unalias": true,
		"wait": true,
	}
)

type shellHeredocSpec struct {
	delim     string
	stripTabs bool
	embedFile string // synthetic filename (e.g. "heredoc.c"), or "" for plain string coloring
}

func highlightShellLine(text string, pal Palette) []Span {
	n := len(text)
	if n == 0 {
		return nil
	}
	if strings.HasPrefix(text, "#!") {
		return appendSpan(nil, n, Span{Start: 0, End: n, FG: pal.Comment, Bold: true, Italic: pal.commentItalic()})
	}
	var spans []Span
	escFG := pal.Warning
	if escFG == tcell.ColorDefault || escFG == pal.String {
		escFG = pal.Type
	}
	canHighlightEsc := escFG != tcell.ColorDefault && escFG != pal.String

	for i := 0; i < n; {
		ch := text[i]
		if ch == ' ' || ch == '\t' {
			i++
			continue
		}
		// Unquoted backslash escape (e.g. `\"`, `\'`, `\$HOME`, `\;`).
		if ch == '\\' {
			if i+1 >= n {
				spans = appendSpan(spans, n, Span{Start: i, End: n, FG: pal.Muted})
				break
			}
			_, w := utf8.DecodeRuneInString(text[i+1:])
			spans = appendSpan(spans, n, Span{Start: i, End: i + 1 + w, FG: escFG})
			i += 1 + w
			continue
		}
		if ch == '#' && (i == 0 || text[i-1] == ' ' || text[i-1] == '\t' || text[i-1] == ';' || text[i-1] == '|' || text[i-1] == '&' || text[i-1] == '(') {
			spans = appendSpan(spans, n, Span{Start: i, End: n, FG: pal.Comment, Italic: pal.commentItalic()})
			break
		}
		// ANSI-C string $'...\n...'
		if ch == '$' && i+1 < n && text[i+1] == '\'' {
			segStart := i
			j := i + 2
			for j < n {
				if text[j] == '\'' {
					j++
					break
				}
				if text[j] == '\\' {
					escEnd := scanGoStringEscape(text, j)
					if canHighlightEsc {
						if j > segStart {
							spans = appendSpan(spans, n, Span{Start: segStart, End: j, FG: pal.String})
						}
						spans = appendSpan(spans, n, Span{Start: j, End: escEnd, FG: escFG})
						segStart = escEnd
					}
					j = escEnd
					continue
				}
				j++
			}
			if j > segStart {
				spans = appendSpan(spans, n, Span{Start: segStart, End: j, FG: pal.String})
			}
			i = j
			continue
		}
		if ch == '\'' {
			j := i + 1
			for j < n && text[j] != '\'' {
				j++
			}
			if j < n {
				j++
			}
			spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.String})
			i = j
			continue
		}
		if ch == '"' {
			var end int
			spans, end = appendShellDoubleString(spans, text, i, pal)
			i = end
			continue
		}
		if ch == '`' {
			j := i + 1
			for j < n && text[j] != '`' {
				if text[j] == '\\' && j+1 < n {
					j++
				}
				j++
			}
			if j < n {
				j++
			}
			spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Accent})
			i = j
			continue
		}
		if ch == '$' && i+1 < n {
			if end := scanShellDollarExpansion(text, i); end > i {
				spans = appendSpan(spans, n, Span{Start: i, End: end, FG: pal.Accent})
				i = end
				continue
			}
		}
		if ch == '-' && i+1 < n && (isFastIdentStart(text[i+1]) || (text[i+1] == '-' && i+2 < n && isFastIdentStart(text[i+2]))) &&
			(i == 0 || text[i-1] == ' ' || text[i-1] == '\t' || text[i-1] == '(' || text[i-1] == '[') {
			j := i + 2
			for j < n && (isFastIdentPart(text[j]) || text[j] == '-') {
				j++
			}
			spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Type})
			i = j
			continue
		}
		if ch >= '0' && ch <= '9' && (i == 0 || !isFastIdentPart(text[i-1])) {
			j := i + 1
			for j < n && (text[j] >= '0' && text[j] <= '9') {
				j++
			}
			if j == n || (!isFastIdentPart(text[j]) && text[j] != '.') {
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Number})
				i = j
				continue
			}
		}
		if isFastIdentStart(ch) && (i == 0 || (text[i-1] != '/' && text[i-1] != '.' && text[i-1] != '-' && text[i-1] != '=')) {
			j := i + 1
			for j < n && isFastIdentPart(text[j]) {
				j++
			}
			word := text[i:j]
			if j < n && (text[j] == '=' || (text[j] == '+' && j+1 < n && text[j+1] == '=')) {
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Func})
				i = j
				continue
			}
			k := j
			for k < n && (text[k] == ' ' || text[k] == '\t') {
				k++
			}
			if k+1 < n && text[k] == '(' && text[k+1] == ')' {
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Func})
				i = j
				continue
			}
			delimAfter := j == n || text[j] == ' ' || text[j] == '\t' || text[j] == ';' || text[j] == ')' || text[j] == '|' || text[j] == '&'
			if delimAfter && shKeywords[word] {
				fg := pal.Keyword
				if word == "true" || word == "false" {
					fg = pal.Number
				}
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: fg})
			} else if delimAfter && shBuiltins[word] {
				fg := escFG
				if fg == tcell.ColorDefault {
					fg = pal.Func
				}
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: fg})
			}
			i = j
			continue
		}
		i++
	}
	return spans
}

func scanShellDollarExpansion(text string, i int) int {
	return scanShellDollarExpansionDepth(text, i, 0)
}

func scanShellDollarExpansionDepth(text string, i, depth int) int {
	n := len(text)
	if i+1 >= n || text[i] != '$' || depth > 24 {
		return i
	}
	c := text[i+1]
	if c == '{' || c == '(' {
		openCh := c
		closeCh := byte('}')
		if c == '(' {
			closeCh = ')'
		}
		j := i + 2
		d := 1
		for j < n && d > 0 {
			b := text[j]
			if b == '\\' && j+1 < n {
				j += 2
				continue
			}
			if b == '$' && j+1 < n && text[j+1] == '\'' {
				j += 2
				for j < n && text[j] != '\'' {
					if text[j] == '\\' && j+1 < n {
						j++
					}
					j++
				}
				if j < n {
					j++
				}
				continue
			}
			if b == '$' && j+1 < n && (text[j+1] == '{' || text[j+1] == '(') {
				if endExp := scanShellDollarExpansionDepth(text, j, depth+1); endExp > j {
					j = endExp
					continue
				}
			}
			if b == '\'' {
				j++
				for j < n && text[j] != '\'' {
					j++
				}
				if j < n {
					j++
				}
				continue
			}
			if b == '"' {
				j++
				for j < n && text[j] != '"' {
					if text[j] == '\\' && j+1 < n {
						j += 2
						continue
					}
					if text[j] == '$' && j+1 < n && (text[j+1] == '{' || text[j+1] == '(') {
						if endExp := scanShellDollarExpansionDepth(text, j, depth+1); endExp > j {
							j = endExp
							continue
						}
					}
					j++
				}
				if j < n {
					j++
				}
				continue
			}
			switch b {
			case openCh:
				d++
			case closeCh:
				d--
			}
			j++
		}
		return j
	}
	if isFastIdentStart(c) {
		j := i + 2
		for j < n && isFastIdentPart(text[j]) {
			j++
		}
		return j
	}
	if (c >= '0' && c <= '9') || c == '@' || c == '*' || c == '#' || c == '?' || c == '-' || c == '$' || c == '!' {
		return i + 2
	}
	return i
}

func appendShellDoubleString(spans []Span, text string, start int, pal Palette) ([]Span, int) {
	n := len(text)
	escFG := pal.Warning
	if escFG == tcell.ColorDefault || escFG == pal.String {
		escFG = pal.Type
	}
	canHighlightEsc := escFG != tcell.ColorDefault && escFG != pal.String
	segStart := start
	j := start + 1
	for j < n {
		c := text[j]
		if c == '"' {
			j++
			break
		}
		if c == '\\' && j+1 < n {
			b := text[j+1]
			if b == '$' || b == '`' || b == '"' || b == '\\' {
				if canHighlightEsc {
					if j > segStart {
						spans = appendSpan(spans, n, Span{Start: segStart, End: j, FG: pal.String})
					}
					spans = appendSpan(spans, n, Span{Start: j, End: j + 2, FG: escFG})
					segStart = j + 2
				}
				j += 2
				continue
			}
			_, w := utf8.DecodeRuneInString(text[j+1:])
			j += 1 + w
			continue
		}
		if c == '$' {
			if endExp := scanShellDollarExpansion(text, j); endExp > j {
				if j > segStart {
					spans = appendSpan(spans, n, Span{Start: segStart, End: j, FG: pal.String})
				}
				spans = appendSpan(spans, n, Span{Start: j, End: endExp, FG: pal.Accent})
				j = endExp
				segStart = j
				continue
			}
		}
		j++
	}
	if j > n {
		j = n
	}
	if j > segStart {
		spans = appendSpan(spans, n, Span{Start: segStart, End: j, FG: pal.String})
	}
	return spans, j
}

// ---------------- Shell Heredocs ----------------

func packHeredocState(id uint32, stripTabs bool) LexState {
	base := stateShellHeredoc
	if stripTabs {
		base = stateShellHeredocDash
	}
	return base | LexState(id<<8)
}

func unpackHeredocID(s LexState) (id uint32, stripTabs bool, ok bool) {
	b := s.base()
	if b != stateShellHeredoc && b != stateShellHeredocDash {
		return 0, false, false
	}
	return uint32(s >> 8), b == stateShellHeredocDash, true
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
	case "RB", "RUBY":
		return "heredoc.rb"
	case "JAVA":
		return "heredoc.java"
	case "SWIFT":
		return "heredoc.swift"
	case "KT", "KOTLIN":
		return "heredoc.kt"
	case "SCALA", "SBT":
		return "heredoc.scala"
	case "TF", "HCL", "TERRAFORM":
		return "heredoc.tf"
	case "PROTO", "PROTOBUF":
		return "heredoc.proto"
	case "ZIG":
		return "heredoc.zig"
	case "BLOOD":
		return "heredoc.blood"
	case "NIX":
		return "heredoc.nix"
	case "DOCKER", "DOCKERFILE":
		return "Dockerfile"
	}

	// Scan only unquoted `>` redirects before any unquoted `#` comment (skipping fd dups like `2>&1`).
	for si := 0; si < len(openerLine); si++ {
		c := openerLine[si]
		if c == '\\' && si+1 < len(openerLine) {
			si++
			continue
		}
		if c == '$' && si+1 < len(openerLine) && openerLine[si+1] == '\'' {
			si += 2
			for si < len(openerLine) && openerLine[si] != '\'' {
				if openerLine[si] == '\\' && si+1 < len(openerLine) {
					si++
				}
				si++
			}
			continue
		}
		if c == '\'' {
			si++
			for si < len(openerLine) && openerLine[si] != '\'' {
				si++
			}
			continue
		}
		if c == '"' {
			si++
			for si < len(openerLine) && openerLine[si] != '"' {
				if openerLine[si] == '\\' && si+1 < len(openerLine) {
					si += 2
					continue
				}
				if openerLine[si] == '$' && si+1 < len(openerLine) && (openerLine[si+1] == '{' || openerLine[si+1] == '(') {
					if endExp := scanShellDollarExpansion(openerLine, si); endExp > si {
						si = endExp
						continue
					}
				}
				si++
			}
			continue
		}
		if c == '#' && (si == 0 || openerLine[si-1] == ' ' || openerLine[si-1] == '\t' || openerLine[si-1] == ';' || openerLine[si-1] == '|' || openerLine[si-1] == '&' || openerLine[si-1] == '(') {
			break
		}
		if c != '>' {
			continue
		}
		rest := openerLine[si+1:]
		if strings.HasPrefix(rest, "&") {
			si++
			continue
		}
		for len(rest) > 0 && rest[0] == '>' {
			rest = rest[1:]
			si++
		}
		rest = strings.TrimLeft(rest, " \t")
		if rest == "" {
			break
		}
		tok := rest
		if tok[0] == '"' || tok[0] == '\'' {
			q := tok[0]
			if end := strings.IndexByte(tok[1:], q); end >= 0 {
				tok = tok[1 : 1+end]
			}
		} else if sp := strings.IndexAny(tok, " \t;|)&"); sp >= 0 {
			tok = tok[:sp]
		}
		ext := strings.ToLower(filepath.Ext(tok))
		switch ext {
		case ".c", ".h", ".cc", ".cpp", ".cxx", ".hpp", ".cu", ".cuh",
			".go", ".py", ".js", ".ts", ".rs", ".sh", ".bash",
			".json", ".yaml", ".yml", ".toml", ".sql", ".html", ".xml", ".css", ".md",
			".rb", ".java", ".swift", ".kt", ".scala", ".sc", ".sbt", ".mill", ".tf", ".hcl", ".proto", ".zig", ".blood", ".nix":
			return "heredoc" + ext
		}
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
	inAnsiSingle := false
	inDouble := false
	parenDepth := 0
	var arithStack [32]int
	arithTop := 0
	for i := 0; i < n; i++ {
		ch := line[i]
		if inAnsiSingle {
			if ch == '\\' && i+1 < n {
				i++
				continue
			}
			if ch == '\'' {
				inAnsiSingle = false
			}
			continue
		}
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
			if ch == '$' && i+1 < n && (line[i+1] == '{' || line[i+1] == '(') {
				if endExp := scanShellDollarExpansion(line, i); endExp > i {
					i = endExp - 1
					continue
				}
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
		if ch == '$' && i+1 < n && line[i+1] == '\'' {
			inAnsiSingle = true
			i++
			continue
		}
		if ch == '$' && i+1 < n && line[i+1] == '{' {
			if endExp := scanShellDollarExpansion(line, i); endExp > i {
				i = endExp - 1
				continue
			}
		}
		if ch == '#' && (i == 0 || line[i-1] == ' ' || line[i-1] == '\t' || line[i-1] == ';' || line[i-1] == '|' || line[i-1] == '&' || line[i-1] == '(') {
			return shellHeredocSpec{}, false
		}
		if ch == '(' {
			if i+1 < n && line[i+1] == '(' {
				if arithTop < len(arithStack) {
					arithStack[arithTop] = parenDepth
					arithTop++
				}
				parenDepth += 2
				i++
				continue
			}
			parenDepth++
			continue
		}
		if ch == ')' {
			if i+1 < n && line[i+1] == ')' && arithTop > 0 && parenDepth-2 == arithStack[arithTop-1] {
				arithTop--
				parenDepth -= 2
				i++
				continue
			}
			if parenDepth > 0 {
				parenDepth--
			}
			continue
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
		// Reject arithmetic shift expressions like `(( a << b ))` when unquoted.
		if !quoted && arithTop > 0 {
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
		return appendSpan(nil, len(text), Span{Start: 0, End: len(text), FG: pal.String}), StateNormal
	}
	if spec.embedFile != "" {
		spans, _ := h.lineStateEmbeddedLocked(spec.embedFile, text)
		return spans, in
	}
	return appendSpan(nil, len(text), Span{Start: 0, End: len(text), FG: pal.String}), in
}

func (h *Highlighter) lineStateEmbeddedLocked(embedFile, text string) ([]Span, LexState) {
	ext := fastExtLower(embedFile)
	lang := detectLangPath(embedFile, ext)
	pal := h.effectivePalette()
	switch {
	case lang == langMarkdown:
		return highlightMarkdownLine(text, pal), StateNormal
	case lang != langNone:
		return highlightLangLineState(lang, text, pal, StateNormal)
	default:
		return h.chromaLineStateLocked(embedFile, ext, text, ext == ".ex" || ext == ".exs")
	}
}
