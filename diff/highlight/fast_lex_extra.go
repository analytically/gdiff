package highlight

import (
	"strings"
	"unicode/utf8"

	"github.com/gdamore/tcell/v2"
)

var (
	sqlKeywords = map[string]bool{
		"select": true, "from": true, "where": true, "join": true, "left": true,
		"right": true, "inner": true, "outer": true, "full": true, "cross": true,
		"natural": true, "on": true, "using": true, "as": true, "and": true,
		"or": true, "not": true, "in": true, "exists": true, "is": true,
		"null": true, "true": true, "false": true, "between": true, "like": true,
		"ilike": true, "group": true, "by": true, "order": true, "having": true,
		"limit": true, "offset": true, "fetch": true, "union": true, "intersect": true,
		"except": true, "all": true, "distinct": true, "insert": true, "into": true,
		"values": true, "update": true, "set": true, "delete": true, "truncate": true,
		"merge": true, "create": true, "alter": true, "drop": true, "replace": true,
		"table": true, "view": true, "materialized": true, "index": true, "schema": true,
		"database": true, "sequence": true, "trigger": true, "function": true, "procedure": true,
		"primary": true, "key": true, "foreign": true, "references": true, "constraint": true,
		"default": true, "unique": true, "check": true, "cascade": true, "restrict": true,
		"case": true, "when": true, "then": true, "else": true, "end": true,
		"with": true, "recursive": true, "returning": true, "begin": true, "commit": true,
		"rollback": true, "transaction": true, "asc": true, "desc": true, "nulls": true,
		"first": true, "last": true, "over": true, "partition": true, "window": true,
		"rows": true, "range": true, "filter": true, "within": true, "lateral": true,
		"conflict": true, "do": true, "nothing": true, "grant": true, "revoke": true,
		"explain": true, "analyze": true, "vacuum": true, "if": true, "for": true,
	}
	sqlTypes = map[string]bool{
		"int": true, "integer": true, "bigint": true, "smallint": true, "tinyint": true,
		"serial": true, "bigserial": true, "numeric": true, "decimal": true, "real": true,
		"float": true, "double": true, "precision": true, "boolean": true, "bool": true,
		"char": true, "varchar": true, "character": true, "varying": true, "text": true,
		"bytea": true, "blob": true, "binary": true, "varbinary": true, "date": true,
		"time": true, "timestamp": true, "timestamptz": true, "interval": true, "uuid": true,
		"json": true, "jsonb": true, "xml": true, "array": true, "int2": true,
		"int4": true, "int8": true, "float4": true, "float8": true,
	}

	javaKeywords = map[string]bool{
		"abstract": true, "assert": true, "break": true, "case": true, "catch": true,
		"class": true, "const": true, "continue": true, "default": true, "do": true,
		"else": true, "enum": true, "exports": true, "extends": true, "false": true,
		"final": true, "finally": true, "for": true, "goto": true, "if": true,
		"implements": true, "import": true, "instanceof": true, "interface": true, "module": true,
		"native": true, "new": true, "non-sealed": true, "null": true, "open": true,
		"opens": true, "package": true, "permits": true, "private": true, "protected": true,
		"provides": true, "public": true, "record": true, "requires": true, "return": true,
		"sealed": true, "static": true, "strictfp": true, "super": true, "switch": true,
		"synchronized": true, "this": true, "throw": true, "throws": true, "to": true,
		"transient": true, "true": true, "try": true, "uses": true, "var": true,
		"volatile": true, "when": true, "while": true, "with": true, "yield": true,
	}
	javaTypes = map[string]bool{
		"boolean": true, "byte": true, "char": true, "double": true, "float": true,
		"int": true, "long": true, "short": true, "void": true,
	}

	kotlinKeywords = map[string]bool{
		"abstract": true, "actual": true, "annotation": true, "as": true, "break": true,
		"by": true, "catch": true, "class": true, "companion": true, "const": true,
		"constructor": true, "continue": true, "crossinline": true, "data": true, "delegate": true,
		"do": true, "dynamic": true, "else": true, "enum": true, "expect": true,
		"external": true, "false": true, "final": true, "finally": true, "for": true,
		"fun": true, "get": true, "if": true, "import": true, "in": true,
		"infix": true, "init": true, "inline": true, "inner": true, "interface": true,
		"internal": true, "is": true, "it": true, "lateinit": true, "noinline": true,
		"null": true, "object": true, "open": true, "operator": true, "out": true,
		"override": true, "package": true, "private": true, "protected": true, "public": true,
		"reified": true, "return": true, "sealed": true, "set": true, "super": true,
		"suspend": true, "tailrec": true, "this": true, "throw": true, "true": true,
		"try": true, "typealias": true, "val": true, "var": true, "vararg": true,
		"value": true, "when": true, "where": true, "while": true,
	}

	swiftKeywords = map[string]bool{
		"actor": true, "any": true, "as": true, "associatedtype": true, "async": true,
		"await": true, "borrowing": true, "break": true, "case": true, "catch": true,
		"class": true, "consuming": true, "continue": true, "convenience": true, "default": true,
		"defer": true, "deinit": true, "distributed": true, "do": true, "dynamic": true,
		"else": true, "enum": true, "extension": true, "fallthrough": true, "false": true,
		"fileprivate": true, "final": true, "for": true, "func": true, "get": true,
		"guard": true, "if": true, "import": true, "in": true, "indirect": true,
		"infix": true, "init": true, "inout": true, "internal": true, "is": true,
		"isolated": true, "lazy": true, "let": true, "macro": true, "mutating": true,
		"nil": true, "nonisolated": true, "nonmutating": true, "open": true, "operator": true,
		"optional": true, "override": true, "package": true, "postfix": true, "precedencegroup": true,
		"prefix": true, "private": true, "protocol": true, "public": true, "repeat": true,
		"required": true, "rethrows": true, "return": true, "self": true, "Self": true,
		"sending": true, "set": true, "some": true, "static": true, "struct": true,
		"subscript": true, "super": true, "switch": true, "throw": true, "throws": true,
		"true": true, "try": true, "typealias": true, "unowned": true, "var": true,
		"weak": true, "where": true, "while": true, "willSet": true, "didSet": true,
	}

	zigKeywords = map[string]bool{
		"addrspace": true, "align": true, "allowzero": true, "and": true, "anyframe": true,
		"asm": true, "async": true, "await": true, "break": true, "callconv": true,
		"catch": true, "comptime": true, "const": true, "continue": true, "defer": true,
		"else": true, "enum": true, "errdefer": true, "error": true, "export": true,
		"extern": true, "false": true, "fn": true, "for": true, "if": true,
		"inline": true, "linksection": true, "noalias": true, "noinline": true, "nosuspend": true,
		"null": true, "opaque": true, "or": true, "orelse": true, "packed": true,
		"pub": true, "resume": true, "return": true, "struct": true, "suspend": true,
		"switch": true, "test": true, "threadlocal": true, "true": true, "try": true,
		"undefined": true, "union": true, "unreachable": true, "usingnamespace": true, "var": true,
		"volatile": true, "while": true,
	}
	zigTypes = map[string]bool{
		"isize": true, "usize": true,
		"c_char": true, "c_short": true, "c_ushort": true, "c_int": true, "c_uint": true,
		"c_long": true, "c_ulong": true, "c_longlong": true, "c_ulonglong": true, "c_void": true,
		"f16": true, "f32": true, "f64": true, "f80": true, "f128": true,
		"bool": true, "anyopaque": true, "void": true, "noreturn": true, "type": true,
		"anyerror": true, "comptime_int": true, "comptime_float": true, "anytype": true,
	}

	rubyKeywords = map[string]bool{
		"BEGIN": true, "END": true, "alias": true, "and": true, "attr_accessor": true,
		"attr_reader": true, "attr_writer": true, "begin": true, "break": true, "case": true,
		"class": true, "def": true, "defined?": true, "do": true, "else": true,
		"elsif": true, "end": true, "ensure": true, "extend": true, "false": true,
		"for": true, "if": true, "in": true, "include": true, "lambda": true,
		"module": true, "next": true, "nil": true, "not": true, "or": true,
		"prepend": true, "private": true, "proc": true, "protected": true, "public": true,
		"raise": true, "redo": true, "require": true, "require_relative": true, "rescue": true,
		"retry": true, "return": true, "self": true, "super": true, "then": true,
		"true": true, "undef": true, "unless": true, "until": true, "when": true,
		"while": true, "yield": true,
	}

	hclKeywords = map[string]bool{
		"resource": true, "data": true, "variable": true, "output": true, "locals": true,
		"module": true, "provider": true, "terraform": true, "moved": true, "import": true,
		"check": true, "removed": true, "dynamic": true, "content": true, "for_each": true,
		"count": true, "for": true, "in": true, "if": true, "else": true,
		"endif": true, "endfor": true, "true": true, "false": true, "null": true,
		"provisioner": true, "connection": true, "lifecycle": true, "precondition": true, "postcondition": true,
	}
	hclTypes = map[string]bool{
		"string": true, "number": true, "bool": true, "list": true, "map": true,
		"set": true, "object": true, "tuple": true, "any": true,
	}

	protoKeywords = map[string]bool{
		"syntax": true, "edition": true, "package": true, "import": true, "public": true,
		"weak": true, "option": true, "message": true, "enum": true, "service": true,
		"rpc": true, "returns": true, "stream": true, "oneof": true, "repeated": true,
		"optional": true, "required": true, "reserved": true, "extensions": true, "to": true,
		"max": true, "extend": true, "group": true, "true": true, "false": true,
	}
	protoTypes = map[string]bool{
		"double": true, "float": true, "int32": true, "int64": true, "uint32": true,
		"uint64": true, "sint32": true, "sint64": true, "fixed32": true, "fixed64": true,
		"sfixed32": true, "sfixed64": true, "bool": true, "string": true, "bytes": true,
		"map": true, "any": true,
	}

	sqlFuncs = map[string]bool{
		"abs": true, "array_agg": true, "avg": true, "btrim": true, "ceil": true,
		"ceiling": true, "char_length": true, "coalesce": true, "concat": true, "concat_ws": true,
		"count": true, "current_date": true, "current_time": true, "current_timestamp": true,
		"current_user": true, "date_part": true, "date_trunc": true, "dense_rank": true,
		"extract": true, "first_value": true, "floor": true, "gen_random_uuid": true,
		"generate_series": true, "greatest": true, "json_agg": true, "json_build_object": true,
		"jsonb_agg": true, "jsonb_build_object": true, "lag": true, "last_value": true,
		"lead": true, "least": true, "length": true, "lower": true, "ltrim": true,
		"max": true, "min": true, "mod": true, "now": true, "nth_value": true,
		"ntile": true, "nullif": true, "octet_length": true, "power": true, "random": true,
		"rank": true, "round": true, "row_number": true, "rtrim": true,
		"session_user": true, "sign": true, "sqrt": true, "string_agg": true, "substr": true,
		"substring": true, "sum": true, "to_char": true, "to_date": true, "to_timestamp": true,
		"trim": true, "unnest": true, "upper": true,
	}

	rubyRegexPrefixKeywords = map[string]bool{
		"and": true, "case": true, "else": true, "elsif": true, "if": true,
		"in": true, "not": true, "or": true, "rescue": true, "return": true,
		"then": true, "unless": true, "until": true, "when": true, "while": true,
		"yield": true,
	}

	dockerfileInstructions = map[string]bool{
		"from": true, "run": true, "cmd": true, "label": true, "maintainer": true,
		"expose": true, "env": true, "add": true, "copy": true, "entrypoint": true,
		"volume": true, "user": true, "workdir": true, "arg": true, "onbuild": true,
		"stopsignal": true, "healthcheck": true, "shell": true,
	}

	cssValueKeywords = map[string]bool{
		"auto": true, "none": true, "inherit": true, "initial": true, "unset": true,
		"revert": true, "solid": true, "dashed": true, "dotted": true, "flex": true,
		"inline-flex": true, "grid": true, "inline-grid": true, "block": true, "inline": true,
		"inline-block": true, "contents": true, "relative": true, "absolute": true, "fixed": true,
		"sticky": true, "static": true, "hidden": true, "visible": true, "scroll": true,
		"clip": true, "pointer": true, "default": true, "transparent": true, "currentcolor": true,
		"bold": true, "normal": true, "italic": true, "nowrap": true, "wrap": true,
		"center": true, "left": true, "right": true, "top": true, "bottom": true,
		"row": true, "column": true, "space-between": true, "space-around": true, "stretch": true,
		"ease": true, "ease-in": true, "ease-out": true, "ease-in-out": true, "linear": true,
		"infinite": true, "both": true, "forwards": true, "backwards": true, "border-box": true,
		"content-box": true, "cover": true, "contain": true,
	}
)

const (
	exTokKindMask uint8 = 0x07
	exTokNone     uint8 = 0
	exTokKeyword  uint8 = 1
	exTokConst    uint8 = 2
	exTokType     uint8 = 3
	exTokFunc     uint8 = 4
	exFlagRegex   uint8 = 1 << 4
)

var (
	sqlIdentMap = func() map[string]uint8 {
		m := make(map[string]uint8, len(sqlKeywords)+len(sqlFuncs)+len(sqlTypes))
		for k := range sqlKeywords {
			m[k] = exTokKeyword
		}
		for k := range sqlFuncs {
			m[k] = exTokFunc
		}
		for k := range sqlTypes {
			m[k] = exTokType
		}
		m["true"] = exTokConst
		m["false"] = exTokConst
		m["null"] = exTokConst
		return m
	}()

	javaIdentMap = func() map[string]uint8 {
		m := make(map[string]uint8, len(javaKeywords)+len(javaTypes))
		for k := range javaTypes {
			m[k] = exTokType
		}
		for k := range javaKeywords {
			switch k {
			case "true", "false", "null":
				m[k] = exTokConst
			default:
				m[k] = exTokKeyword
			}
		}
		return m
	}()

	kotlinIdentMap = func() map[string]uint8 {
		m := make(map[string]uint8, len(kotlinKeywords))
		for k := range kotlinKeywords {
			switch k {
			case "true", "false", "null":
				m[k] = exTokConst
			default:
				m[k] = exTokKeyword
			}
		}
		return m
	}()

	swiftIdentMap = func() map[string]uint8 {
		m := make(map[string]uint8, len(swiftKeywords))
		for k := range swiftKeywords {
			switch k {
			case "true", "false", "nil":
				m[k] = exTokConst
			case "Self":
				m[k] = exTokType
			default:
				m[k] = exTokKeyword
			}
		}
		return m
	}()

	zigIdentMap = func() map[string]uint8 {
		m := make(map[string]uint8, len(zigKeywords)+len(zigTypes))
		for k := range zigTypes {
			m[k] = exTokType
		}
		for k := range zigKeywords {
			switch k {
			case "true", "false", "null", "undefined":
				m[k] = exTokConst
			default:
				m[k] = exTokKeyword
			}
		}
		return m
	}()

	rubyIdentMap = func() map[string]uint8 {
		m := make(map[string]uint8, len(rubyKeywords)+len(rubyRegexPrefixKeywords))
		for k := range rubyKeywords {
			switch k {
			case "true", "false", "nil":
				m[k] = exTokConst
			default:
				m[k] = exTokKeyword
			}
		}
		for k := range rubyRegexPrefixKeywords {
			m[k] |= exFlagRegex
		}
		return m
	}()

	hclIdentMap = func() map[string]uint8 {
		m := make(map[string]uint8, len(hclKeywords)+len(hclTypes))
		for k := range hclTypes {
			m[k] = exTokType
		}
		for k := range hclKeywords {
			switch k {
			case "true", "false", "null":
				m[k] = exTokConst
			default:
				m[k] = exTokKeyword
			}
		}
		return m
	}()

	protoIdentMap = func() map[string]uint8 {
		m := make(map[string]uint8, len(protoKeywords)+len(protoTypes)+2)
		for k := range protoKeywords {
			switch k {
			case "true", "false":
				m[k] = exTokConst
			default:
				m[k] = exTokKeyword
			}
		}
		for k := range protoTypes {
			m[k] = exTokType
		}
		m["inf"] = exTokConst
		m["nan"] = exTokConst
		return m
	}()
)

func highlightExtraFastLineState(lang fastLang, text string, pal Palette, in LexState) ([]Span, LexState) {
	switch lang {
	case langSQL:
		return highlightSQLLineState(text, pal, in)
	case langJava, langSwift, langKotlin, langZig:
		return highlightJVMOrSwiftLineState(lang, text, pal, in)
	case langRuby:
		return highlightRubyLine(text, pal), StateNormal
	case langHTML:
		return highlightHTMLLineState(text, pal, in)
	case langCSS:
		return highlightCSSLineState(text, pal, in)
	case langHCL:
		return highlightHCLLineState(text, pal, in)
	case langProto:
		return highlightProtoLineState(text, pal, in)
	case langDockerfile:
		return highlightDockerfileLineState(text, pal, in)
	default:
		return nil, StateNormal
	}
}

func consumeBlockCommentPrefix(text string, pal Palette) (spans []Span, nextIdx int, stillOpen bool) {
	n := len(text)
	j := 0
	for j+1 < n && (text[j] != '*' || text[j+1] != '/') {
		j++
	}
	if j+1 >= n {
		return appendSpan(nil, n, Span{Start: 0, End: n, FG: pal.Comment, Italic: pal.commentItalic()}), n, true
	}
	end := j + 2
	return appendSpan(nil, n, Span{Start: 0, End: end, FG: pal.Comment, Italic: pal.commentItalic()}), end, false
}

// ---------------- SQL ----------------

func scanSQLBracketIdent(text string, i int) int {
	n := len(text)
	if i+2 < n && text[i] == '[' && isFastIdentStart(text[i+1]) && (i == 0 || (!isFastIdentPart(text[i-1]) && text[i-1] != ']')) {
		j := i + 2
		for j < n && text[j] != ']' {
			j++
		}
		if j < n {
			return j + 1
		}
	}
	return i
}

func nextSQLLexState(text string, in LexState) LexState {
	n := len(text)
	i := 0
	if in == StateBlockComment {
		j := 0
		for j+1 < n && (text[j] != '*' || text[j+1] != '/') {
			j++
		}
		if j+1 >= n {
			return StateBlockComment
		}
		i = j + 2
	} else if in == StateSQLDollarQuote {
		j := 0
		for j+1 < n && (text[j] != '$' || text[j+1] != '$') {
			j++
		}
		if j+1 >= n {
			return StateSQLDollarQuote
		}
		i = j + 2
	}
	noBracketClose := false
	for i < n {
		ch := text[i]
		if ch == '-' && i+1 < n && text[i+1] == '-' {
			return StateNormal
		}
		if ch == '/' && i+1 < n && text[i+1] == '*' {
			j := i + 2
			for j+1 < n && (text[j] != '*' || text[j+1] != '/') {
				j++
			}
			if j+1 < n {
				i = j + 2
				continue
			}
			return StateBlockComment
		}
		if ch == '$' {
			if tagEnd, ok := matchSQLDollarTag(text, i); ok {
				tag := text[i:tagEnd]
				closeIdx := indexSubstr(text[tagEnd:], tag)
				if closeIdx >= 0 {
					i = tagEnd + closeIdx + len(tag)
					continue
				}
				if tag == "$$" {
					return StateSQLDollarQuote
				}
				return StateNormal
			}
		}
		if ch == '\'' {
			escaped := i > 0 && (text[i-1] == 'E' || text[i-1] == 'e') && (i == 1 || !isFastIdentPart(text[i-2]))
			i++
			for i < n {
				if escaped && text[i] == '\\' && i+1 < n {
					i += 2
					continue
				}
				if text[i] == '\'' {
					if i+1 < n && text[i+1] == '\'' {
						i += 2
						continue
					}
					i++
					break
				}
				i++
			}
			continue
		}
		if ch == '"' || ch == '`' {
			q := ch
			i++
			for i < n && text[i] != q {
				i++
			}
			if i < n {
				i++
			}
			continue
		}
		if ch == '[' && !noBracketClose {
			if brEnd := scanSQLBracketIdent(text, i); brEnd > i {
				i = brEnd
				continue
			}
			noBracketClose = strings.IndexByte(text[i+1:], ']') < 0
		}
		if isFastIdentStart(ch) {
			if (ch == 'E' || ch == 'e') && i+1 < n && text[i+1] == '\'' && (i == 0 || !isFastIdentPart(text[i-1])) {
				i++
				continue
			}
			i++
			for i < n && isFastIdentPart(text[i]) {
				i++
			}
			continue
		}
		i++
	}
	return StateNormal
}

func matchSQLDollarTag(text string, i int) (int, bool) {
	n := len(text)
	if i+1 >= n || text[i] != '$' {
		return 0, false
	}
	if text[i+1] == '$' {
		return i + 2, true
	}
	if !isFastIdentStart(text[i+1]) {
		return 0, false
	}
	j := i + 2
	for j < n && isFastIdentPart(text[j]) {
		j++
	}
	if j < n && text[j] == '$' {
		return j + 1, true
	}
	return 0, false
}

func indexSubstr(s, sub string) int {
	if len(sub) == 0 {
		return 0
	}
	if len(sub) > len(s) {
		return -1
	}
	first := sub[0]
	limit := len(s) - len(sub)
	for i := 0; i <= limit; i++ {
		if s[i] == first && s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}

func highlightSQLLineState(text string, pal Palette, in LexState) ([]Span, LexState) {
	n := len(text)
	var spans []Span
	i := 0
	out := StateNormal
	if in == StateBlockComment {
		var open bool
		spans, i, open = consumeBlockCommentPrefix(text, pal)
		if open {
			return spans, StateBlockComment
		}
	} else if in == StateSQLDollarQuote {
		j := 0
		for j+1 < n && (text[j] != '$' || text[j+1] != '$') {
			j++
		}
		if j+1 >= n {
			return appendSpan(nil, n, Span{Start: 0, End: n, FG: pal.String}), StateSQLDollarQuote
		}
		end := j + 2
		spans = appendSpan(spans, n, Span{Start: 0, End: end, FG: pal.String})
		i = end
	}
	escFG := pal.Warning
	if escFG == tcell.ColorDefault || escFG == pal.String {
		escFG = pal.Type
	}
	canHighlightEsc := escFG != tcell.ColorDefault && escFG != pal.String
	noBracketClose := false
	var lowBuf [32]byte
	for i < n {
		ch := text[i]
		if ch == ' ' || ch == '\t' {
			i++
			continue
		}
		if ch == '-' && i+1 < n && text[i+1] == '-' {
			spans = appendSpan(spans, n, Span{Start: i, End: n, FG: pal.Comment, Italic: pal.commentItalic()})
			break
		}
		if ch == '/' && i+1 < n && text[i+1] == '*' {
			j := i + 2
			for j+1 < n && (text[j] != '*' || text[j+1] != '/') {
				j++
			}
			end := n
			if j+1 < n {
				end = j + 2
			} else {
				out = StateBlockComment
			}
			spans = appendSpan(spans, n, Span{Start: i, End: end, FG: pal.Comment, Italic: pal.commentItalic()})
			i = end
			continue
		}
		if ch == '$' {
			if tagEnd, ok := matchSQLDollarTag(text, i); ok {
				tag := text[i:tagEnd]
				closeIdx := indexSubstr(text[tagEnd:], tag)
				if closeIdx >= 0 {
					end := tagEnd + closeIdx + len(tag)
					spans = appendSpan(spans, n, Span{Start: i, End: end, FG: pal.String})
					i = end
					continue
				}
				spans = appendSpan(spans, n, Span{Start: i, End: n, FG: pal.String})
				if tag == "$$" {
					return spans, StateSQLDollarQuote
				}
				return spans, StateNormal
			}
		}
		if ch == '\'' {
			escaped := i > 0 && (text[i-1] == 'E' || text[i-1] == 'e') && (i == 1 || !isFastIdentPart(text[i-2]))
			segStart := i
			j := i + 1
			for j < n {
				if escaped && text[j] == '\\' && j+1 < n {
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
				if text[j] == '\'' {
					if j+1 < n && text[j+1] == '\'' {
						j += 2
						continue
					}
					j++
					break
				}
				j++
			}
			if j > segStart {
				spans = appendSpan(spans, n, Span{Start: segStart, End: j, FG: pal.String})
			}
			i = j
			continue
		}
		if ch == '"' || ch == '`' {
			q := ch
			j := i + 1
			for j < n && text[j] != q {
				j++
			}
			if j < n {
				j++
			}
			spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Type})
			i = j
			continue
		}
		if ch == '[' && !noBracketClose {
			if brEnd := scanSQLBracketIdent(text, i); brEnd > i {
				spans = appendSpan(spans, n, Span{Start: i, End: brEnd, FG: pal.Type})
				i = brEnd
				continue
			}
			noBracketClose = strings.IndexByte(text[i+1:], ']') < 0
		}
		if ch == ':' && i+1 < n && text[i+1] == ':' {
			spans = appendSpan(spans, n, Span{Start: i, End: i + 2, FG: pal.Keyword})
			i += 2
			continue
		}
		if (ch == '$' || ch == ':' || ch == '@') && i+1 < n && isFastIdentPart(text[i+1]) {
			j := i + 1
			for j < n && isFastIdentPart(text[j]) {
				j++
			}
			spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Accent})
			i = j
			continue
		}
		if ch >= '0' && ch <= '9' && (i == 0 || !isFastIdentPart(text[i-1])) {
			isHex := ch == '0' && i+1 < n && (text[i+1] == 'x' || text[i+1] == 'X')
			j := i + 1
			for j < n {
				c := text[j]
				if isFastIdentPart(c) || c == '.' {
					j++
					continue
				}
				if !isHex && (c == '+' || c == '-') && (text[j-1] == 'e' || text[j-1] == 'E') && j+1 < n && text[j+1] >= '0' && text[j+1] <= '9' {
					j++
					continue
				}
				break
			}
			spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Number})
			i = j
			continue
		}
		if isFastIdentStart(ch) {
			if (ch == 'E' || ch == 'e') && i+1 < n && text[i+1] == '\'' && (i == 0 || !isFastIdentPart(text[i-1])) {
				spans = appendSpan(spans, n, Span{Start: i, End: i + 1, FG: pal.Keyword})
				i++
				continue
			}
			j := i + 1
			for j < n && isFastIdentPart(text[j]) {
				j++
			}
			word := text[i:j]
			if i >= 2 && text[i-1] == ':' && text[i-2] == ':' {
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Type})
				i = j
				continue
			}
			var sqlTok uint8
			if len(word) >= 2 && len(word) <= 20 {
				if !hasASCIIUpper(word) {
					sqlTok = sqlIdentMap[word]
				} else {
					low := lowerASCIIBytes(word, lowBuf[:])
					sqlTok = sqlIdentMap[string(low)]
				}
			}
			switch sqlTok {
			case exTokConst:
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Number})
			case exTokType:
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Type})
			case exTokFunc:
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Func})
			case exTokKeyword:
				fg := pal.Keyword
				if j < n && text[j] == '(' && asciiEqualFold(word, "replace") {
					fg = pal.Func
				}
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: fg})
			default:
				if j < n && text[j] == '(' {
					spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Func})
				}
			}
			i = j
			continue
		}
		i++
	}
	return spans, out
}

// ---------------- Java / Kotlin / Swift / Zig ----------------

func jvmBlockCommentDepth(in LexState, nested bool) int {
	if !nested {
		if in == StateBlockComment {
			return 1
		}
		return 0
	}
	if in.base() == StateBlockComment {
		return 1 + int(in>>8)
	}
	return 0
}

func jvmBlockCommentState(depth int, nested bool) LexState {
	if depth <= 0 {
		return StateNormal
	}
	if !nested || depth == 1 {
		return StateBlockComment
	}
	return StateBlockComment | LexState(uint32(min(depth-1, 255))<<8)
}

func scanBlockCommentDepth(text string, start, depth int, nested bool) (end, remDepth int) {
	n := len(text)
	j := start
	for j+1 < n {
		if nested && text[j] == '/' && text[j+1] == '*' {
			depth++
			j += 2
			continue
		}
		if text[j] == '*' && text[j+1] == '/' {
			depth--
			j += 2
			if depth == 0 {
				return j, 0
			}
			continue
		}
		j++
	}
	return n, depth
}

func scanKotlinInterpExprEnd(text string, exprStart, limit int) int {
	return scanKotlinInterpExprEndDepth(text, exprStart, limit, 0)
}

func scanKotlinInterpExprEndDepth(text string, exprStart, limit, depth int) int {
	if depth > 24 {
		return limit
	}
	k := exprStart
	b := 1
	for k < limit && b > 0 {
		c := text[k]
		if c == '"' {
			if k+2 < limit && text[k+1] == '"' && text[k+2] == '"' {
				endTri, _ := scanTripleQuote(text[:limit], k+3, '"', true)
				k = endTri
				continue
			}
			k = scanKotlinDoubleStringEndDepth(text[:limit], k, depth+1)
			continue
		}
		if c == '\'' {
			k++
			for k < limit {
				if text[k] == '\\' && k+1 < limit {
					k += 2
					continue
				}
				if text[k] == '\'' {
					k++
					break
				}
				k++
			}
			continue
		}
		if c == '{' {
			b++
		} else if c == '}' {
			b--
			if b == 0 {
				return k
			}
		}
		k++
	}
	return limit
}

func scanKotlinDoubleStringEnd(text string, start int) int {
	return scanKotlinDoubleStringEndDepth(text, start, 0)
}

func scanKotlinDoubleStringEndDepth(text string, start, depth int) int {
	n := len(text)
	j := start + 1
	for j < n {
		c := text[j]
		if c == '\\' && j+1 < n {
			j += 2
			continue
		}
		if c == '"' {
			return j + 1
		}
		if c == '$' && j+1 < n && text[j+1] == '{' {
			closeBrace := scanKotlinInterpExprEndDepth(text, j+2, n, depth+1)
			if closeBrace >= n {
				return n
			}
			j = closeBrace + 1
			continue
		}
		j++
	}
	return n
}

func scanSwiftInterpExprEnd(text string, exprStart int) int {
	return scanSwiftInterpExprEndDepth(text, exprStart, 0)
}

func scanSwiftInterpExprEndDepth(text string, exprStart, depth int) int {
	n := len(text)
	if depth > 24 {
		return n
	}
	k := exprStart
	p := 1
	for k < n && p > 0 {
		c := text[k]
		if c == '#' {
			if bodyStart, hashes, ok := matchSwiftRawPrefix(text, k); ok {
				end, _ := scanRustRawStringBody(text, bodyStart, hashes)
				k = end
				continue
			}
		}
		if c == '"' {
			if k+2 < n && text[k+1] == '"' && text[k+2] == '"' {
				endTri, _ := scanPyTripleQuote(text, k+3, '"')
				k = endTri
				continue
			}
			k = scanSwiftDoubleStringEndDepth(text, k, depth+1)
			continue
		}
		if c == '(' {
			p++
		} else if c == ')' {
			p--
			if p == 0 {
				return k
			}
		}
		k++
	}
	return n
}

func scanSwiftDoubleStringEnd(text string, start int) int {
	return scanSwiftDoubleStringEndDepth(text, start, 0)
}

func scanSwiftDoubleStringEndDepth(text string, start, depth int) int {
	n := len(text)
	j := start + 1
	for j < n {
		c := text[j]
		if c == '"' {
			return j + 1
		}
		if c == '\\' && j+1 < n {
			if text[j+1] == '(' {
				closeParen := scanSwiftInterpExprEndDepth(text, j+2, depth+1)
				if closeParen >= n {
					return n
				}
				j = closeParen + 1
				continue
			}
			j += 2
			continue
		}
		j++
	}
	return n
}

func nextJVMOrSwiftLexState(lang fastLang, text string, in LexState) LexState {
	n := len(text)
	i := 0
	rawTriple := lang == langKotlin
	nestedBlock := lang == langKotlin || lang == langSwift
	if initDepth := jvmBlockCommentDepth(in, nestedBlock); initDepth > 0 && lang != langZig {
		end, rem := scanBlockCommentDepth(text, 0, initDepth, nestedBlock)
		if rem > 0 {
			return jvmBlockCommentState(rem, nestedBlock)
		}
		i = end
	} else if (in == StatePyTripleDouble || in == StatePyRawTripleDouble) && lang != langZig {
		end, closed := scanTripleQuote(text, 0, '"', rawTriple || in == StatePyRawTripleDouble)
		if !closed {
			return in
		}
		i = end
	}
	for i < n {
		ch := text[i]
		if ch == '/' && i+1 < n && text[i+1] == '/' {
			return StateNormal
		}
		if ch == '/' && i+1 < n && text[i+1] == '*' && lang != langZig {
			end, rem := scanBlockCommentDepth(text, i+2, 1, nestedBlock)
			if rem > 0 {
				return jvmBlockCommentState(rem, nestedBlock)
			}
			i = end
			continue
		}
		if lang == langZig && ch == '\\' && i+1 < n && text[i+1] == '\\' {
			return StateNormal
		}
		if lang == langZig && ch == '@' && i+1 < n && text[i+1] == '"' {
			j := i + 2
			for j < n {
				if text[j] == '\\' && j+1 < n {
					j += 2
					continue
				}
				if text[j] == '"' {
					j++
					break
				}
				j++
			}
			i = j
			continue
		}
		if lang == langSwift && ch == '#' {
			if bodyStart, hashes, ok := matchSwiftRawPrefix(text, i); ok {
				end, _ := scanRustRawStringBody(text, bodyStart, hashes)
				i = end
				continue
			}
		}
		if ch == '"' && lang != langZig && i+2 < n && text[i+1] == '"' && text[i+2] == '"' {
			end, closed := scanTripleQuote(text, i+3, '"', rawTriple)
			if !closed {
				if rawTriple {
					return StatePyRawTripleDouble
				}
				return StatePyTripleDouble
			}
			i = end
			continue
		}
		if ch == '"' {
			switch lang {
			case langKotlin:
				i = scanKotlinDoubleStringEnd(text, i)
			case langSwift:
				i = scanSwiftDoubleStringEnd(text, i)
			default:
				i++
				for i < n {
					if text[i] == '\\' && i+1 < n {
						i += 2
						continue
					}
					if text[i] == '"' {
						i++
						break
					}
					i++
				}
			}
			continue
		}
		if ch == '\'' || (lang == langKotlin && ch == '`') {
			q := ch
			i++
			for i < n {
				if text[i] == '\\' && q != '`' && i+1 < n {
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

func matchSwiftRawPrefix(text string, i int) (bodyStart, hashes int, ok bool) {
	n := len(text)
	j := i
	for j < n && text[j] == '#' && j-i <= 8 {
		j++
	}
	if j > i && j < n && text[j] == '"' {
		return j + 1, j - i, true
	}
	return 0, 0, false
}

func highlightJVMOrSwiftLineState(lang fastLang, text string, pal Palette, in LexState) ([]Span, LexState) {
	return highlightJVMOrSwiftLineStateInto(nil, lang, text, pal, in, 0)
}

func highlightJVMOrSwiftLineStateInto(spans []Span, lang fastLang, text string, pal Palette, in LexState, depth int) ([]Span, LexState) {
	n := len(text)
	i := 0
	out := StateNormal
	rawTriple := lang == langKotlin
	nestedBlock := lang == langKotlin || lang == langSwift
	if initDepth := jvmBlockCommentDepth(in, nestedBlock); initDepth > 0 && lang != langZig {
		end, rem := scanBlockCommentDepth(text, 0, initDepth, nestedBlock)
		spans = appendSpan(spans, n, Span{Start: 0, End: end, FG: pal.Comment, Italic: pal.commentItalic()})
		if rem > 0 {
			return spans, jvmBlockCommentState(rem, nestedBlock)
		}
		i = end
	} else if (in == StatePyTripleDouble || in == StatePyRawTripleDouble) && lang != langZig {
		end, closed := scanTripleQuote(text, 0, '"', rawTriple || in == StatePyRawTripleDouble)
		if lang == langKotlin {
			spans = appendKotlinTemplateRange(spans, text, 0, end, pal, true, depth)
		} else {
			spans = appendSpan(spans, n, Span{Start: 0, End: end, FG: pal.String})
		}
		if !closed {
			return spans, in
		}
		i = end
	}

	var identMap map[string]uint8
	switch lang {
	case langJava:
		identMap = javaIdentMap
	case langKotlin:
		identMap = kotlinIdentMap
	case langSwift:
		identMap = swiftIdentMap
	case langZig:
		identMap = zigIdentMap
	}
	afterFuncKw := false
	funAngleDepth := 0

	for i < n {
		ch := text[i]
		if ch == ' ' || ch == '\t' {
			i++
			continue
		}
		if ch == '/' && i+1 < n && text[i+1] == '/' {
			spans = appendSpan(spans, n, Span{Start: i, End: n, FG: pal.Comment, Italic: pal.commentItalic()})
			break
		}
		if ch == '/' && i+1 < n && text[i+1] == '*' && lang != langZig {
			end, rem := scanBlockCommentDepth(text, i+2, 1, nestedBlock)
			if rem > 0 {
				out = jvmBlockCommentState(rem, nestedBlock)
			}
			spans = appendSpan(spans, n, Span{Start: i, End: end, FG: pal.Comment, Italic: pal.commentItalic()})
			i = end
			continue
		}
		if lang == langZig && ch == '\\' && i+1 < n && text[i+1] == '\\' {
			spans = appendSpan(spans, n, Span{Start: i, End: n, FG: pal.String})
			break
		}
		if lang == langZig && ch == '@' && i+1 < n && text[i+1] == '"' {
			j := i + 2
			for j < n {
				if text[j] == '\\' && j+1 < n {
					j += 2
					continue
				}
				if text[j] == '"' {
					j++
					break
				}
				j++
			}
			spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Func})
			i = j
			continue
		}
		if ch == '@' && i+1 < n && isFastIdentStart(text[i+1]) {
			j := i + 2
			for j < n && (isFastIdentPart(text[j]) || (lang == langJava && text[j] == '.')) {
				j++
			}
			fg := pal.Accent
			if lang == langZig {
				fg = pal.Func
			}
			spans = appendSpan(spans, n, Span{Start: i, End: j, FG: fg})
			i = j
			continue
		}
		if lang == langSwift && ch == '$' && i+1 < n && isFastIdentPart(text[i+1]) {
			j := i + 2
			for j < n && isFastIdentPart(text[j]) {
				j++
			}
			spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Accent})
			i = j
			continue
		}
		if lang == langSwift && ch == '#' {
			if bodyStart, hashes, ok := matchSwiftRawPrefix(text, i); ok {
				end, _ := scanRustRawStringBody(text, bodyStart, hashes)
				spans = appendSpan(spans, n, Span{Start: i, End: end, FG: pal.String})
				i = end
				continue
			}
			if i+1 < n && isFastIdentStart(text[i+1]) {
				j := i + 2
				for j < n && isFastIdentPart(text[j]) {
					j++
				}
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Keyword})
				i = j
				continue
			}
		}
		if ch == '"' && lang != langZig && i+2 < n && text[i+1] == '"' && text[i+2] == '"' {
			end, closed := scanTripleQuote(text, i+3, '"', rawTriple)
			if lang == langKotlin {
				spans = appendKotlinTemplateRange(spans, text, i, end, pal, true, depth)
			} else {
				spans = appendSpan(spans, n, Span{Start: i, End: end, FG: pal.String})
			}
			if !closed {
				if rawTriple {
					out = StatePyRawTripleDouble
				} else {
					out = StatePyTripleDouble
				}
				break
			}
			i = end
			continue
		}
		if ch == '"' {
			switch lang {
			case langKotlin:
				var end int
				spans, end = appendKotlinDoubleString(spans, text, i, pal, depth)
				i = end
			case langSwift:
				var end int
				spans, end = appendSwiftDoubleString(spans, text, i, pal, depth)
				i = end
			case langJava:
				var end int
				spans, end = appendCInterpretedString(spans, text, i, pal)
				i = end
			default:
				var end int
				spans, end = appendEscapedDoubleString(spans, text, i, pal, false)
				i = end
			}
			if funAngleDepth == 0 {
				afterFuncKw = false
			}
			continue
		}
		if ch == '\'' || (lang == langKotlin && ch == '`') {
			q := ch
			j := i + 1
			for j < n {
				if text[j] == '\\' && q != '`' {
					j += 2
					continue
				}
				if text[j] == q {
					j++
					break
				}
				j++
			}
			if j > n {
				j = n
			}
			fg := pal.String
			if lang == langKotlin && q == '`' && afterFuncKw && funAngleDepth == 0 && (j >= n || text[j] != '.') {
				fg = pal.Func
				afterFuncKw = false
			}
			spans = appendSpan(spans, n, Span{Start: i, End: j, FG: fg})
			i = j
			continue
		}
		if (ch >= '0' && ch <= '9' && (i == 0 || !isFastIdentPart(text[i-1]))) ||
			(lang == langJava && ch == '.' && i+1 < n && text[i+1] >= '0' && text[i+1] <= '9' && (i == 0 || !isFastIdentPart(text[i-1]))) {
			isHex := ch == '0' && i+1 < n && (text[i+1] == 'x' || text[i+1] == 'X')
			j := i + 1
			for j < n {
				c := text[j]
				if isFastIdentPart(c) {
					j++
					continue
				}
				if c == '.' && j+1 < n && ((text[j+1] >= '0' && text[j+1] <= '9') || (isHex && isCSSHexDigit(text[j+1])) || lang == langJava) {
					j++
					continue
				}
				if !isHex && (c == '+' || c == '-') && (text[j-1] == 'e' || text[j-1] == 'E') && j+1 < n && text[j+1] >= '0' && text[j+1] <= '9' {
					j++
					continue
				}
				if isHex && (c == '+' || c == '-') && (text[j-1] == 'p' || text[j-1] == 'P') && j+1 < n && text[j+1] >= '0' && text[j+1] <= '9' {
					j++
					continue
				}
				break
			}
			spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Number})
			i = j
			continue
		}
		if isFastIdentStart(ch) {
			j := i + 1
			for j < n && isFastIdentPart(text[j]) {
				j++
			}
			word := text[i:j]
			if lang == langJava && word == "non" && j+7 <= n && text[j:j+7] == "-sealed" && (j+7 == n || !isFastIdentPart(text[j+7])) {
				j += 7
				word = text[i:j]
			}
			if (lang == langJava || lang == langKotlin) && (word == "package" || word == "import") {
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Keyword})
				k := j
				for k < n && (text[k] == ' ' || text[k] == '\t') {
					k++
				}
				if lang == langJava && k+6 <= n && text[k:k+6] == "static" && (k+6 == n || !isFastIdentPart(text[k+6])) {
					spans = appendSpan(spans, n, Span{Start: k, End: k + 6, FG: pal.Keyword})
					k += 6
					for k < n && (text[k] == ' ' || text[k] == '\t') {
						k++
					}
				}
				qStart := k
				for k < n && (isFastIdentPart(text[k]) || text[k] == '.' || text[k] == '*') {
					k++
				}
				if k > qStart && pal.FG != tcell.ColorDefault {
					spans = appendSpan(spans, n, Span{Start: qStart, End: k, FG: pal.FG})
				}
				i = k
				continue
			}
			var tok uint8
			if len(word) >= 2 && len(word) <= 16 {
				tok = identMap[word]
			}
			switch tok {
			case exTokKeyword, exTokConst:
				fg := pal.Keyword
				if tok == exTokConst {
					fg = pal.Number
				}
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: fg})
				if funAngleDepth == 0 {
					afterFuncKw = (lang == langSwift && word == "func") || (lang == langKotlin && word == "fun") || (lang == langZig && word == "fn")
				}
				i = j
				continue
			case exTokType:
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Type})
				i = j
				continue
			}
			if lang == langZig && isZigIntType(word) {
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Type})
				i = j
				continue
			}
			// Keep Kotlin receiver types (`fun User.toSlug()`) colored as Type while preserving `afterFuncKw` for `toSlug`.
			isKotlinReceiver := afterFuncKw && funAngleDepth == 0 && lang == langKotlin && j < n && (text[j] == '.' || text[j] == '?' || text[j] == '<')
			if (afterFuncKw && funAngleDepth == 0 && !isKotlinReceiver) || (j < n && text[j] == '(') {
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Func})
				afterFuncKw = false
				i = j
				continue
			}
			if len(word) > 1 && word[0] >= 'A' && word[0] <= 'Z' {
				fg := pal.Type
				if isAllCapsMacro(word) {
					fg = pal.Number
				}
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: fg})
				i = j
				continue
			}
			i = j
			continue
		}
		if afterFuncKw && lang == langKotlin {
			if ch == '<' {
				funAngleDepth++
				i++
				continue
			}
			if ch == '>' && funAngleDepth > 0 {
				funAngleDepth--
				i++
				continue
			}
			if funAngleDepth > 0 || ch == '.' || ch == '?' {
				i++
				continue
			}
		}
		afterFuncKw = false
		funAngleDepth = 0
		i++
	}
	return spans, out
}

func appendKotlinDoubleString(spans []Span, text string, start int, pal Palette, depth int) ([]Span, int) {
	end := scanKotlinDoubleStringEnd(text, start)
	return appendKotlinTemplateRange(spans, text, start, end, pal, false, depth), end
}

func appendKotlinTemplateRange(spans []Span, text string, start, end int, pal Palette, isRaw bool, depth int) []Span {
	n := len(text)
	escFG := pal.Warning
	if escFG == tcell.ColorDefault || escFG == pal.String {
		escFG = pal.Type
	}
	canHighlightEsc := escFG != tcell.ColorDefault && escFG != pal.String
	segStart := start
	j := start
	if !isRaw && j < end && text[j] == '"' {
		j++
	}
	for j < end {
		c := text[j]
		if !isRaw && c == '\\' {
			escEnd := min(scanGoStringEscape(text, j), end)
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
		if c == '$' && j+1 < end {
			if text[j+1] == '{' {
				if j > segStart {
					spans = appendSpan(spans, n, Span{Start: segStart, End: j, FG: pal.String})
				}
				spans = appendSpan(spans, n, Span{Start: j, End: j + 2, FG: pal.Accent})
				exprStart := j + 2
				k := scanKotlinInterpExprEnd(text, exprStart, end)
				if k > exprStart && depth+1 < maxInterpDepth {
					mark := len(spans)
					spans, _ = highlightJVMOrSwiftLineStateInto(spans, langKotlin, text[exprStart:k], pal, StateNormal, depth+1)
					shiftSpansFrom(spans, mark, exprStart)
				}
				if k < end && text[k] == '}' {
					spans = appendSpan(spans, n, Span{Start: k, End: k + 1, FG: pal.Accent})
					j = k + 1
					segStart = j
					continue
				}
				j = k
				segStart = j
				continue
			}
			if isFastIdentStart(text[j+1]) {
				if j > segStart {
					spans = appendSpan(spans, n, Span{Start: segStart, End: j, FG: pal.String})
				}
				k := j + 2
				for k < end && isFastIdentPart(text[k]) {
					k++
				}
				spans = appendSpan(spans, n, Span{Start: j, End: k, FG: pal.Accent})
				j = k
				segStart = j
				continue
			}
		}
		j++
	}
	if end > segStart {
		spans = appendSpan(spans, n, Span{Start: segStart, End: end, FG: pal.String})
	}
	return spans
}

func appendSwiftDoubleString(spans []Span, text string, start int, pal Palette, depth int) ([]Span, int) {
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
			if text[j+1] == '(' {
				if j > segStart {
					spans = appendSpan(spans, n, Span{Start: segStart, End: j, FG: pal.String})
				}
				spans = appendSpan(spans, n, Span{Start: j, End: j + 2, FG: pal.Accent})
				exprStart := j + 2
				k := scanSwiftInterpExprEnd(text, exprStart)
				if k > exprStart && depth+1 < maxInterpDepth {
					mark := len(spans)
					spans, _ = highlightJVMOrSwiftLineStateInto(spans, langSwift, text[exprStart:k], pal, StateNormal, depth+1)
					shiftSpansFrom(spans, mark, exprStart)
				}
				if k < n && text[k] == ')' {
					spans = appendSpan(spans, n, Span{Start: k, End: k + 1, FG: pal.Accent})
					j = k + 1
					segStart = j
					continue
				}
				j = k
				segStart = j
				continue
			}
			escEnd := scanUnicodeBraceOrHexEscape(text, j)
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
	if j > n {
		j = n
	}
	if j > segStart {
		spans = appendSpan(spans, n, Span{Start: segStart, End: j, FG: pal.String})
	}
	return spans, j
}

// ---------------- Ruby ----------------

func highlightRubyLine(text string, pal Palette) []Span {
	return highlightRubyLineInto(nil, text, pal, 0)
}

func isRubyExplicitPercentKind(text string, i int) bool {
	if i+2 >= len(text) || text[i] != '%' {
		return false
	}
	switch text[i+1] {
	case 'q', 'Q', 'w', 'W', 'i', 'I', 'r', 's', 'x':
		return true
	}
	return false
}

func highlightRubyLineInto(spans []Span, text string, pal Palette, depth int) []Span {
	n := len(text)
	escFG := pal.Warning
	if escFG == tcell.ColorDefault || escFG == pal.String {
		escFG = pal.Type
	}
	regexFG := escFG
	if regexFG == tcell.ColorDefault {
		regexFG = pal.String
	}
	afterDef := false
	canRegex := true
	noRegexSlashFrom := n
	noRegexBracketFrom := n
	noPctClose := false

	for i := 0; i < n; {
		ch := text[i]
		if ch == ' ' || ch == '\t' {
			i++
			continue
		}
		if ch == '#' {
			spans = appendSpan(spans, n, Span{Start: i, End: n, FG: pal.Comment, Italic: pal.commentItalic()})
			break
		}
		if ch == '/' && canRegex {
			var endRe int
			var ok bool
			endRe, ok, noRegexSlashFrom, noRegexBracketFrom = scanJSRegexLiteralBounded(text, i, noRegexSlashFrom, noRegexBracketFrom)
			if ok {
				spans = appendSpan(spans, n, Span{Start: i, End: endRe, FG: regexFG})
				i = endRe
				canRegex = false
				afterDef = false
				continue
			}
		}
		// Ruby percent literals: %w[...], %i[...], %q(...), %Q{...}, %r{...} (also after method name + space like `puts %w[a b]`).
		if !noPctClose && ch == '%' && (canRegex || (i > 0 && (text[i-1] == ' ' || text[i-1] == '\t') && isRubyExplicitPercentKind(text, i))) {
			if endPct, fg, ok := scanRubyPercentLiteral(text, i, pal, regexFG); ok {
				spans = appendSpan(spans, n, Span{Start: i, End: endPct, FG: fg})
				i = endPct
				canRegex = false
				afterDef = false
				continue
			} else if i+2 < n {
				// If a valid percent-literal delimiter scanned to EOL without closing, avoid O(N^2) rescanning when < 8 closers remain.
				noPctClose = strings.IndexAny(text[i+2:], ")]}>|/!#^~-") < 0
			}
		}
		if ch == '"' || ch == '`' {
			var end int
			spans, end = appendRubyInterpolatedString(spans, text, i, ch, pal, depth)
			i = end
			afterDef = false
			canRegex = false
			continue
		}
		if ch == '\'' {
			j := i + 1
			for j < n {
				if text[j] == '\\' && j+1 < n && (text[j+1] == '\\' || text[j+1] == '\'') {
					j += 2
					continue
				}
				if text[j] == '\'' {
					j++
					break
				}
				j++
			}
			spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.String})
			i = j
			afterDef = false
			canRegex = false
			continue
		}
		if (ch == '@' || ch == '$') && i+1 < n {
			j := i + 1
			if ch == '@' && j < n && text[j] == '@' {
				j++
			}
			if j < n && isFastIdentPart(text[j]) {
				for j < n && isFastIdentPart(text[j]) {
					j++
				}
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Accent})
				i = j
				afterDef = false
				canRegex = false
				continue
			}
			if ch == '$' && j < n && isRubySpecialGlobal(text[j]) {
				spans = appendSpan(spans, n, Span{Start: i, End: j + 1, FG: pal.Accent})
				i = j + 1
				afterDef = false
				canRegex = false
				continue
			}
		}
		if ch == ':' && i+1 < n && isFastIdentStart(text[i+1]) && (i == 0 || (text[i-1] != ':' && !isFastIdentPart(text[i-1]))) {
			j := i + 2
			for j < n && isFastIdentPart(text[j]) {
				j++
			}
			if j < n && (text[j] == '?' || text[j] == '!' || text[j] == '=') {
				j++
			}
			spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Number})
			i = j
			afterDef = false
			canRegex = false
			continue
		}
		if ch >= '0' && ch <= '9' && (i == 0 || !isFastIdentPart(text[i-1])) {
			isHex := ch == '0' && i+1 < n && (text[i+1] == 'x' || text[i+1] == 'X')
			j := i + 1
			for j < n {
				c := text[j]
				if isFastIdentPart(c) {
					j++
					continue
				}
				if c == '.' && j+1 < n && text[j+1] >= '0' && text[j+1] <= '9' {
					j++
					continue
				}
				if !isHex && (c == '+' || c == '-') && (text[j-1] == 'e' || text[j-1] == 'E') && j+1 < n && text[j+1] >= '0' && text[j+1] <= '9' {
					j++
					continue
				}
				break
			}
			spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Number})
			i = j
			afterDef = false
			canRegex = false
			continue
		}
		if isFastIdentStart(ch) {
			j := i + 1
			for j < n && isFastIdentPart(text[j]) {
				j++
			}
			if j < n && (text[j] == '?' || text[j] == '!') && (j+1 >= n || text[j+1] != '=') {
				j++
			}
			word := text[i:j]
			if j < n && text[j] == ':' && (j+1 >= n || text[j+1] != ':') {
				spans = appendSpan(spans, n, Span{Start: i, End: j + 1, FG: pal.Func})
				i = j + 1
				afterDef = false
				canRegex = true
				continue
			}
			if afterDef && word == "self" && j < n && text[j] == '.' {
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Keyword})
				i = j
				canRegex = false
				continue
			}
			if afterDef {
				if j < n && text[j] == '=' && (j+1 >= n || text[j+1] != '=') {
					j++
				}
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Func})
				afterDef = false
				canRegex = false
				i = j
				continue
			}
			if len(word) >= 2 && len(word) <= 18 {
				if rbTok := rubyIdentMap[word]; rbTok&exTokKindMask != 0 {
					fg := pal.Keyword
					if rbTok&exTokKindMask == exTokConst {
						fg = pal.Number
					}
					spans = appendSpan(spans, n, Span{Start: i, End: j, FG: fg})
					afterDef = word == "def"
					canRegex = rbTok&exFlagRegex != 0
					i = j
					continue
				}
			}
			canRegex = false
			if word[0] >= 'A' && word[0] <= 'Z' {
				fg := pal.Type
				if len(word) > 1 && isAllCapsMacro(word) {
					fg = pal.Number
				}
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: fg})
				i = j
				continue
			}
			if j < n && text[j] == '(' {
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Func})
				i = j
				continue
			}
			i = j
			continue
		}
		if ch != '.' {
			afterDef = false
		}
		switch ch {
		case ')', ']', '}':
			canRegex = false
		default:
			canRegex = true
		}
		i++
	}
	return spans
}

func isRubySpecialGlobal(b byte) bool {
	switch b {
	case '!', '?', '@', '~', '&', '`', '\'', '+', '$', '/', '\\', ',', ';', '.', '<', '>', '_', '*', ':':
		return true
	}
	return false
}

func scanRubyPercentLiteral(text string, i int, pal Palette, regexFG tcell.Color) (int, tcell.Color, bool) {
	n := len(text)
	if i+2 >= n || text[i] != '%' {
		return 0, 0, false
	}
	j := i + 1
	kind := byte('Q')
	switch text[j] {
	case 'q', 'Q', 'w', 'W', 'i', 'I', 'r', 's', 'x':
		kind = text[j]
		j++
	}
	if j >= n {
		return 0, 0, false
	}
	open := text[j]
	var closeCh byte
	paired := true
	switch open {
	case '(':
		closeCh = ')'
	case '[':
		closeCh = ']'
	case '{':
		closeCh = '}'
	case '<':
		closeCh = '>'
	case '|', '/', '!', '#', '^', '~', '-':
		closeCh = open
		paired = false
	default:
		return 0, 0, false
	}
	j++
	depth := 1
	for j < n && depth > 0 {
		if text[j] == '\\' && j+1 < n {
			j += 2
			continue
		}
		if paired && text[j] == open {
			depth++
		} else if text[j] == closeCh {
			depth--
			if depth == 0 {
				j++
				if kind == 'r' {
					for j < n && text[j] >= 'a' && text[j] <= 'z' {
						j++
					}
				}
				fg := pal.String
				if kind == 'r' {
					fg = regexFG
				} else if kind == 'i' || kind == 'I' || kind == 's' {
					fg = pal.Number
				}
				return j, fg, true
			}
		}
		j++
	}
	return 0, 0, false
}

func scanRubyInterpExprEnd(text string, exprStart, depth int) int {
	n := len(text)
	if depth > 24 {
		return n
	}
	k := exprStart
	b := 1
	for k < n && b > 0 {
		c := text[k]
		if c == '"' || c == '`' || c == '\'' {
			k = scanRubyStringEnd(text, k, c, depth+1)
			continue
		}
		if c == '#' && (k+1 >= n || text[k+1] != '{') {
			return n
		}
		if c == '{' {
			b++
		} else if c == '}' {
			b--
			if b == 0 {
				return k
			}
		}
		k++
	}
	return n
}

func scanRubyStringEnd(text string, start int, quote byte, depth int) int {
	n := len(text)
	j := start + 1
	for j < n {
		c := text[j]
		if c == quote {
			return j + 1
		}
		if c == '\\' && j+1 < n {
			if quote != '\'' || text[j+1] == '\\' || text[j+1] == '\'' {
				j += 2
				continue
			}
		}
		if quote != '\'' && c == '#' && j+1 < n && text[j+1] == '{' {
			closeBrace := scanRubyInterpExprEnd(text, j+2, depth+1)
			if closeBrace >= n {
				return n
			}
			j = closeBrace + 1
			continue
		}
		j++
	}
	return n
}

func appendRubyInterpolatedString(spans []Span, text string, start int, quote byte, pal Palette, depth int) ([]Span, int) {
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
		if c == quote {
			j++
			break
		}
		if c == '\\' {
			escEnd := scanUnicodeBraceOrHexEscape(text, j)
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
		if c == '#' && j+1 < n && text[j+1] == '{' {
			if j > segStart {
				spans = appendSpan(spans, n, Span{Start: segStart, End: j, FG: pal.String})
			}
			spans = appendSpan(spans, n, Span{Start: j, End: j + 2, FG: pal.Accent})
			exprStart := j + 2
			k := scanRubyInterpExprEnd(text, exprStart, depth+1)
			if k > exprStart && depth+1 < maxInterpDepth {
				mark := len(spans)
				spans = highlightRubyLineInto(spans, text[exprStart:k], pal, depth+1)
				shiftSpansFrom(spans, mark, exprStart)
			}
			if k < n && text[k] == '}' {
				spans = appendSpan(spans, n, Span{Start: k, End: k + 1, FG: pal.Accent})
				j = k + 1
				segStart = j
				continue
			}
			j = k
			segStart = j
			continue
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

// ---------------- HCL / Terraform ----------------

func scanHCLInterpExprEnd(text string, exprStart int) int {
	n := len(text)
	k := exprStart
	b := 1
	for k < n && b > 0 {
		if text[k] == '"' {
			k = scanHCLDoubleStringEnd(text, k)
			continue
		}
		if text[k] == '{' {
			b++
		} else if text[k] == '}' {
			b--
			if b == 0 {
				return k
			}
		}
		k++
	}
	return n
}

func scanHCLDoubleStringEnd(text string, start int) int {
	n := len(text)
	j := start + 1
	for j < n {
		c := text[j]
		if c == '"' {
			return j + 1
		}
		if c == '\\' && j+1 < n {
			j += 2
			continue
		}
		if c == '$' || c == '%' {
			if j+2 < n && text[j+1] == c && text[j+2] == '{' {
				j += 3
				continue
			}
			if j+1 < n && text[j+1] == '{' {
				closeBrace := scanHCLInterpExprEnd(text, j+2)
				if closeBrace >= n {
					return n
				}
				j = closeBrace + 1
				continue
			}
		}
		j++
	}
	return n
}

func nextHCLLexState(text string, in LexState) LexState {
	n := len(text)
	i := 0
	if in == StateBlockComment {
		idx := strings.Index(text, "*/")
		if idx < 0 {
			return StateBlockComment
		}
		i = idx + 2
	}
	for i < n {
		ch := text[i]
		if ch == '#' || (ch == '/' && i+1 < n && text[i+1] == '/') {
			return StateNormal
		}
		if ch == '/' && i+1 < n && text[i+1] == '*' {
			j := i + 2
			for j+1 < n && (text[j] != '*' || text[j+1] != '/') {
				j++
			}
			if j+1 < n {
				i = j + 2
				continue
			}
			return StateBlockComment
		}
		if ch == '"' {
			i = scanHCLDoubleStringEnd(text, i)
			continue
		}
		i++
	}
	return StateNormal
}

func highlightHCLLineState(text string, pal Palette, in LexState) ([]Span, LexState) {
	return highlightHCLLineStateInto(nil, text, pal, in, 0)
}

func highlightHCLLineStateInto(spans []Span, text string, pal Palette, in LexState, depth int) ([]Span, LexState) {
	n := len(text)
	i := 0
	out := StateNormal
	if in == StateBlockComment {
		var open bool
		var cSpans []Span
		cSpans, i, open = consumeBlockCommentPrefix(text, pal)
		if len(cSpans) > 0 {
			spans = appendSpan(spans, n, cSpans[0])
		}
		if open {
			return spans, StateBlockComment
		}
	}
	for i < n {
		ch := text[i]
		if ch == ' ' || ch == '\t' {
			i++
			continue
		}
		if ch == '#' || (ch == '/' && i+1 < n && text[i+1] == '/') {
			spans = appendSpan(spans, n, Span{Start: i, End: n, FG: pal.Comment, Italic: pal.commentItalic()})
			break
		}
		if ch == '/' && i+1 < n && text[i+1] == '*' {
			j := i + 2
			for j+1 < n && (text[j] != '*' || text[j+1] != '/') {
				j++
			}
			end := n
			if j+1 < n {
				end = j + 2
			} else {
				out = StateBlockComment
			}
			spans = appendSpan(spans, n, Span{Start: i, End: end, FG: pal.Comment, Italic: pal.commentItalic()})
			i = end
			continue
		}
		if ch == '"' {
			var end int
			spans, end = appendHCLDoubleString(spans, text, i, pal, depth)
			i = end
			continue
		}
		if ch >= '0' && ch <= '9' && (i == 0 || !isFastIdentPart(text[i-1])) {
			j := i + 1
			for j < n && (isFastIdentPart(text[j]) || text[j] == '.') {
				j++
			}
			spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Number})
			i = j
			continue
		}
		if isFastIdentStart(ch) {
			j := i + 1
			for j < n && (isFastIdentPart(text[j]) || (text[j] == '-' && j+1 < n && isFastIdentPart(text[j+1]))) {
				j++
			}
			word := text[i:j]
			afterDot := i > 0 && text[i-1] == '.'
			k := j
			for k < n && (text[k] == ' ' || text[k] == '\t') {
				k++
			}
			if !afterDot && k < n && text[k] == '=' && (k+1 >= n || (text[k+1] != '=' && text[k+1] != '>')) {
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Func})
				i = j
				continue
			}
			if !afterDot && j < n && text[j] == '.' && isHCLNamespace(word) {
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Type})
				i = j
				continue
			}
			var hTok uint8
			if !afterDot && len(word) >= 2 && len(word) <= 15 {
				hTok = hclIdentMap[word]
			}
			switch hTok {
			case exTokKeyword:
				fg := pal.Keyword
				if j < n && text[j] == '(' && asciiEqualFold(word, "replace") {
					fg = pal.Func
				}
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: fg})
			case exTokConst:
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Number})
			case exTokType:
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Type})
			default:
				if j < n && text[j] == '(' {
					spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Func})
				}
			}
			i = j
			continue
		}
		i++
	}
	return spans, out
}

func isHCLNamespace(word string) bool {
	switch word {
	case "var", "local", "module", "data", "each", "self", "path", "terraform":
		return true
	}
	return false
}

func appendHCLDoubleString(spans []Span, text string, start int, pal Palette, depth int) ([]Span, int) {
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
		if c == '\\' {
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
		if c == '$' || c == '%' {
			if j+2 < n && text[j+1] == c && text[j+2] == '{' {
				j += 3
				continue
			}
			if j+1 < n && text[j+1] == '{' {
				if j > segStart {
					spans = appendSpan(spans, n, Span{Start: segStart, End: j, FG: pal.String})
				}
				spans = appendSpan(spans, n, Span{Start: j, End: j + 2, FG: pal.Accent})
				exprStart := j + 2
				k := scanHCLInterpExprEnd(text, exprStart)
				if k > exprStart && depth+1 < maxInterpDepth {
					mark := len(spans)
					spans, _ = highlightHCLLineStateInto(spans, text[exprStart:k], pal, StateNormal, depth+1)
					shiftSpansFrom(spans, mark, exprStart)
				}
				if k < n && text[k] == '}' {
					spans = appendSpan(spans, n, Span{Start: k, End: k + 1, FG: pal.Accent})
					j = k + 1
					segStart = j
					continue
				}
				j = k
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

// ---------------- Protocol Buffers ----------------

func nextProtoLexState(text string, in LexState) LexState {
	return nextJSONLexState(text, in)
}

func highlightProtoLineState(text string, pal Palette, in LexState) ([]Span, LexState) {
	n := len(text)
	var spans []Span
	i := 0
	out := StateNormal
	if in == StateBlockComment {
		var open bool
		spans, i, open = consumeBlockCommentPrefix(text, pal)
		if open {
			return spans, StateBlockComment
		}
	}
	afterDecl := byte(0) // 't' after message/enum/service/oneof, 'f' after rpc
	bracketDepth := 0
	inOption := false
	for i < n {
		ch := text[i]
		if ch == ' ' || ch == '\t' {
			i++
			continue
		}
		if ch == '/' && i+1 < n && text[i+1] == '/' {
			spans = appendSpan(spans, n, Span{Start: i, End: n, FG: pal.Comment, Italic: pal.commentItalic()})
			break
		}
		if ch == '/' && i+1 < n && text[i+1] == '*' {
			j := i + 2
			for j+1 < n && (text[j] != '*' || text[j+1] != '/') {
				j++
			}
			end := n
			if j+1 < n {
				end = j + 2
			} else {
				out = StateBlockComment
			}
			spans = appendSpan(spans, n, Span{Start: i, End: end, FG: pal.Comment, Italic: pal.commentItalic()})
			i = end
			continue
		}
		if ch == '[' {
			bracketDepth++
			i++
			continue
		}
		if ch == ']' && bracketDepth > 0 {
			bracketDepth--
			i++
			continue
		}
		if ch == ';' {
			inOption = false
			afterDecl = 0
			i++
			continue
		}
		if ch == '"' || ch == '\'' {
			if ch == '"' {
				var end int
				spans, end = appendEscapedDoubleString(spans, text, i, pal, false)
				i = end
			} else {
				j := i + 1
				for j < n {
					if text[j] == '\\' && j+1 < n {
						j += 2
						continue
					}
					if text[j] == '\'' {
						j++
						break
					}
					j++
				}
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.String})
				i = j
			}
			continue
		}
		if ((ch >= '0' && ch <= '9') || (ch == '-' && i+1 < n && text[i+1] >= '0' && text[i+1] <= '9')) && (i == 0 || !isFastIdentPart(text[i-1])) {
			j := i + 1
			for j < n && (isFastIdentPart(text[j]) || text[j] == '.') {
				j++
			}
			spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Number})
			i = j
			continue
		}
		if isFastIdentStart(ch) {
			j := i + 1
			for j < n && isFastIdentPart(text[j]) {
				j++
			}
			word := text[i:j]
			if afterDecl != 0 {
				fg := pal.Type
				if afterDecl == 'f' {
					fg = pal.Func
				}
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: fg})
				afterDecl = 0
				i = j
				continue
			}
			k := j
			for k < n && (text[k] == ' ' || text[k] == '\t' || text[k] == ')') {
				k++
			}
			// Field or option name before '=' (e.g. `string message = 1;`, `[deprecated = true]`):
			// never highlight `message` or `max` as a keyword when used as a field name.
			if k < n && text[k] == '=' && word != "syntax" && word != "edition" {
				if bracketDepth > 0 || inOption {
					spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Func})
				}
				i = j
				continue
			}
			var pTok uint8
			if len(word) >= 2 && len(word) <= 12 {
				pTok = protoIdentMap[word]
			}
			if (bracketDepth > 0 || inOption) && pTok != exTokKeyword && k < n && text[k] == '.' {
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Func})
				i = j
				continue
			}
			switch pTok {
			case exTokType:
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Type})
			case exTokConst:
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Number})
			case exTokKeyword:
				switch word {
				case "message", "enum", "service", "oneof":
					afterDecl = 't'
				case "rpc":
					afterDecl = 'f'
				case "option":
					inOption = true
				}
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Keyword})
			default:
				if word[0] >= 'A' && word[0] <= 'Z' {
					fg := pal.Type
					if len(word) > 1 && isAllCapsMacro(word) {
						fg = pal.Number
					}
					spans = appendSpan(spans, n, Span{Start: i, End: j, FG: fg})
				}
			}
			i = j
			continue
		}
		if ch != ' ' && ch != '\t' {
			afterDecl = 0
		}
		i++
	}
	return spans, out
}

// ---------------- HTML / XML / Vue / Svelte / Jinja / CSHTML ----------------

func matchHTMLTagStart(text string, i int) (brEnd, nameEnd int, isClose, ok bool) {
	n := len(text)
	if i+1 >= n || text[i] != '<' {
		return 0, 0, false, false
	}
	isClose = text[i+1] == '/'
	brEnd = i + 1
	if isClose {
		brEnd++
	}
	if brEnd >= n || !isFastIdentStart(text[brEnd]) {
		return 0, 0, false, false
	}
	j := brEnd + 1
	for j < n && (isFastIdentPart(text[j]) || text[j] == '-' || text[j] == ':' || text[j] == '.') {
		j++
	}
	// Require a valid tag delimiter after tag name so `<string,` or `i<len(arr)` inside `<script>` isn't treated as a tag.
	if j < n && text[j] != ' ' && text[j] != '\t' && text[j] != '>' && !(text[j] == '/' && j+1 < n && text[j+1] == '>') {
		return 0, 0, false, false
	}
	return brEnd, j, isClose, true
}

func isSvelteBlockBrace(text string, i int) bool {
	// Matches Svelte `{#if ...}`, `{#each ...}`, `{#await ...}`, `{#key ...}`, `{#snippet ...}`, `{:else...}`, `{/if...}`, `{@html ...}`, `{@const ...}`, `{@render ...}`.
	rest := text[i+1:]
	if len(rest) < 2 || !isFastIdentStart(rest[1]) {
		return false
	}
	switch rest[0] {
	case ':', '/', '@':
		return true
	case '#':
		// If `#}` appears before `}`, it's a Jinja `{# comment #}`.
		closeBrace := strings.IndexByte(rest, '}')
		if closeBrace <= 0 {
			return false
		}
		return rest[closeBrace-1] != '#'
	}
	return false
}

func scanHTMLTemplateBlock(text string, i int) (end int, isComment, ok bool) {
	n := len(text)
	if i+1 >= n || text[i] != '{' {
		return 0, false, false
	}
	if isSvelteBlockBrace(text, i) {
		j := i + 2
		b := 1
		for j < n && b > 0 {
			if text[j] == '"' || text[j] == '\'' {
				q := text[j]
				j++
				for j < n && text[j] != q {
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
			if text[j] == '{' {
				b++
			} else if text[j] == '}' {
				b--
				if b == 0 {
					return j + 1, false, true
				}
			}
			j++
		}
		return n, false, true
	}
	c1 := text[i+1]
	if c1 == '{' || c1 == '%' || c1 == '#' {
		closeCh := byte('}')
		if c1 == '%' {
			closeCh = '%'
		} else if c1 == '#' {
			closeCh = '#'
		}
		j := i + 2
		for j+1 < n && (text[j] != closeCh || text[j+1] != '}') {
			j++
		}
		end = n
		if j+1 < n {
			end = j + 2
		}
		return end, c1 == '#', true
	}
	return 0, false, false
}

const (
	htmlRawNone uint8 = iota
	htmlRawScript
	htmlRawStyle
)

func classifyHTMLRawTag(tagName string, isClose bool) uint8 {
	if isClose {
		return htmlRawNone
	}
	if asciiEqualFold(tagName, "script") {
		return htmlRawScript
	}
	if asciiEqualFold(tagName, "style") {
		return htmlRawStyle
	}
	return htmlRawNone
}

func packHTMLSubState(base, sub LexState) LexState {
	return base | ((sub & 0xff) << 8)
}

func findHTMLRawTextClose(text string, start int, tag string) int {
	n := len(text)
	need := 2 + len(tag)
	for k := start; k+need <= n; k++ {
		if text[k] == '<' && text[k+1] == '/' && asciiEqualFold(text[k+2:k+need], tag) {
			endName := k + need
			if endName == n || text[endName] == '>' || text[endName] == ' ' || text[endName] == '\t' || text[endName] == '\r' ||
				(text[endName] == '/' && endName+1 < n && text[endName+1] == '>') {
				return k
			}
		}
	}
	return -1
}

func nextHTMLLexState(text string, in LexState) LexState {
	n := len(text)
	i := 0
	pendingRaw := htmlRawNone
	var pendingSub LexState

	switch in.base() {
	case StateHTMLComment:
		j := 0
		for j+2 < n && (text[j] != '-' || text[j+1] != '-' || text[j+2] != '>') {
			j++
		}
		if j+2 >= n {
			return StateHTMLComment
		}
		i = j + 3
	case StateHTMLTag, StateHTMLScriptTag, StateHTMLStyleTag:
		var closed, selfClosed bool
		i, closed, selfClosed = skipHTMLTagAttrs(text, 0)
		if !closed {
			return in
		}
		if !selfClosed {
			if in == StateHTMLScriptTag {
				pendingRaw = htmlRawScript
			} else if in == StateHTMLStyleTag {
				pendingRaw = htmlRawStyle
			}
		}
	case StateHTMLScript:
		pendingRaw = htmlRawScript
		pendingSub = LexState((in >> 8) & 0xff)
	case StateHTMLStyle:
		pendingRaw = htmlRawStyle
		pendingSub = LexState((in >> 8) & 0xff)
	}

	for {
		if pendingRaw != htmlRawNone {
			tag := "script"
			baseSt := StateHTMLScript
			if pendingRaw == htmlRawStyle {
				tag = "style"
				baseSt = StateHTMLStyle
			}
			closeAt := findHTMLRawTextClose(text, i, tag)
			if closeAt < 0 {
				subOut := pendingSub
				if i < n {
					if pendingRaw == htmlRawScript {
						subOut = nextJSLexState(text[i:], pendingSub)
					} else {
						subOut = nextCSSLexState(text[i:], pendingSub)
					}
				}
				return packHTMLSubState(baseSt, subOut)
			}
			i = closeAt
			pendingRaw = htmlRawNone
			pendingSub = StateNormal
		}
		if i >= n {
			break
		}
		ch := text[i]
		if ch == '<' {
			if i+3 < n && text[i+1] == '!' && text[i+2] == '-' && text[i+3] == '-' {
				j := i + 4
				for j+2 < n && (text[j] != '-' || text[j+1] != '-' || text[j+2] != '>') {
					j++
				}
				if j+2 >= n {
					return StateHTMLComment
				}
				i = j + 3
				continue
			}
			if i+8 < n && text[i+1:i+9] == "![CDATA[" {
				j := i + 9
				for j+2 < n && (text[j] != ']' || text[j+1] != ']' || text[j+2] != '>') {
					j++
				}
				if j+2 < n {
					i = j + 3
				} else {
					i = n
				}
				continue
			}
			if i+1 < n && (text[i+1] == '!' || text[i+1] == '?') {
				j := i + 2
				for j < n && text[j] != '>' {
					j++
				}
				if j < n {
					j++
				}
				i = j
				continue
			}
			if brEnd, nameEnd, isClose, ok := matchHTMLTagStart(text, i); ok {
				rawKind := classifyHTMLRawTag(text[brEnd:nameEnd], isClose)
				var closed, selfClosed bool
				i, closed, selfClosed = skipHTMLTagAttrs(text, nameEnd)
				if !closed && !isClose {
					switch rawKind {
					case htmlRawScript:
						return StateHTMLScriptTag
					case htmlRawStyle:
						return StateHTMLStyleTag
					default:
						return StateHTMLTag
					}
				}
				if closed && !selfClosed && rawKind != htmlRawNone {
					pendingRaw = rawKind
					pendingSub = StateNormal
				}
				continue
			}
		}
		if ch == '{' {
			if endTpl, _, ok := scanHTMLTemplateBlock(text, i); ok {
				i = endTpl
				continue
			}
		}
		i++
	}
	return StateNormal
}

func skipHTMLTagAttrs(text string, i int) (int, bool, bool) {
	n := len(text)
	for i < n {
		c := text[i]
		if c == '>' {
			return i + 1, true, false
		}
		if c == '/' && i+1 < n && text[i+1] == '>' {
			return i + 2, true, true
		}
		if c == '"' || c == '\'' {
			q := c
			k := i + 1
			for k < n && text[k] != q {
				k++
			}
			if k < n {
				k++
			}
			i = k
			continue
		}
		if c == '{' {
			k := i + 1
			b := 1
			for k < n && b > 0 {
				if text[k] == '"' || text[k] == '\'' {
					q := text[k]
					k++
					for k < n && text[k] != q {
						if text[k] == '\\' && k+1 < n {
							k++
						}
						k++
					}
					if k < n {
						k++
					}
					continue
				}
				if text[k] == '{' {
					b++
				} else if text[k] == '}' {
					b--
				}
				k++
			}
			i = k
			continue
		}
		i++
	}
	return n, false, false
}

func appendHTMLTagAttrs(spans []Span, text string, i int, pal Palette) ([]Span, int, bool, bool) {
	n := len(text)
	for i < n {
		c := text[i]
		if c == '>' {
			spans = appendSpan(spans, n, Span{Start: i, End: i + 1, FG: pal.Muted})
			return spans, i + 1, true, false
		}
		if c == '/' && i+1 < n && text[i+1] == '>' {
			spans = appendSpan(spans, n, Span{Start: i, End: i + 2, FG: pal.Muted})
			return spans, i + 2, true, true
		}
		if c == '"' || c == '\'' {
			q := c
			k := i + 1
			for k < n && text[k] != q {
				k++
			}
			if k < n {
				k++
			}
			spans = appendSpan(spans, n, Span{Start: i, End: k, FG: pal.String})
			i = k
			continue
		}
		if c == '{' {
			k := i + 1
			b := 1
			for k < n && b > 0 {
				if text[k] == '"' || text[k] == '\'' {
					q := text[k]
					k++
					for k < n && text[k] != q {
						if text[k] == '\\' && k+1 < n {
							k++
						}
						k++
					}
					if k < n {
						k++
					}
					continue
				}
				if text[k] == '{' {
					b++
				} else if text[k] == '}' {
					b--
				}
				k++
			}
			spans = appendSpan(spans, n, Span{Start: i, End: k, FG: pal.Accent})
			i = k
			continue
		}
		if isFastIdentStart(c) || c == ':' || c == '@' || c == '#' {
			k := i + 1
			for k < n && (isFastIdentPart(text[k]) || text[k] == '-' || text[k] == ':' || text[k] == '.') {
				k++
			}
			spans = appendSpan(spans, n, Span{Start: i, End: k, FG: pal.Func})
			i = k
			continue
		}
		i++
	}
	return spans, n, false, false
}

func highlightHTMLLineState(text string, pal Palette, in LexState) ([]Span, LexState) {
	n := len(text)
	var spans []Span
	i := 0
	out := StateNormal
	pendingRaw := htmlRawNone
	var pendingSub LexState

	switch in.base() {
	case StateHTMLComment:
		j := 0
		for j+2 < n && (text[j] != '-' || text[j+1] != '-' || text[j+2] != '>') {
			j++
		}
		if j+2 >= n {
			return appendSpan(nil, n, Span{Start: 0, End: n, FG: pal.Comment, Italic: pal.commentItalic()}), StateHTMLComment
		}
		end := j + 3
		spans = appendSpan(spans, n, Span{Start: 0, End: end, FG: pal.Comment, Italic: pal.commentItalic()})
		i = end
	case StateHTMLTag, StateHTMLScriptTag, StateHTMLStyleTag:
		var closed, selfClosed bool
		spans, i, closed, selfClosed = appendHTMLTagAttrs(spans, text, 0, pal)
		if !closed {
			return spans, in
		}
		if !selfClosed {
			if in == StateHTMLScriptTag {
				pendingRaw = htmlRawScript
			} else if in == StateHTMLStyleTag {
				pendingRaw = htmlRawStyle
			}
		}
	case StateHTMLScript:
		pendingRaw = htmlRawScript
		pendingSub = LexState((in >> 8) & 0xff)
	case StateHTMLStyle:
		pendingRaw = htmlRawStyle
		pendingSub = LexState((in >> 8) & 0xff)
	}

	for {
		if pendingRaw != htmlRawNone {
			tag := "script"
			baseSt := StateHTMLScript
			if pendingRaw == htmlRawStyle {
				tag = "style"
				baseSt = StateHTMLStyle
			}
			closeAt := findHTMLRawTextClose(text, i, tag)
			if closeAt < 0 {
				subOut := pendingSub
				if i < n {
					if pendingRaw == htmlRawScript {
						mark := len(spans)
						spans, subOut = highlightJSLineStateInto(spans, text[i:], pal, pendingSub, 0)
						shiftSpansFrom(spans, mark, i)
					} else {
						var cssSpans []Span
						cssSpans, subOut = highlightCSSLineState(text[i:], pal, pendingSub)
						for _, sp := range cssSpans {
							sp.Start += i
							sp.End += i
							spans = appendSpan(spans, n, sp)
						}
					}
				}
				return spans, packHTMLSubState(baseSt, subOut)
			}
			if closeAt > i {
				if pendingRaw == htmlRawScript {
					mark := len(spans)
					spans, _ = highlightJSLineStateInto(spans, text[i:closeAt], pal, pendingSub, 0)
					shiftSpansFrom(spans, mark, i)
				} else {
					cssSpans, _ := highlightCSSLineState(text[i:closeAt], pal, pendingSub)
					for _, sp := range cssSpans {
						sp.Start += i
						sp.End += i
						spans = appendSpan(spans, n, sp)
					}
				}
			}
			i = closeAt
			pendingRaw = htmlRawNone
			pendingSub = StateNormal
		}
		if i >= n {
			break
		}
		ch := text[i]
		if ch == '<' {
			if i+3 < n && text[i+1] == '!' && text[i+2] == '-' && text[i+3] == '-' {
				j := i + 4
				for j+2 < n && (text[j] != '-' || text[j+1] != '-' || text[j+2] != '>') {
					j++
				}
				end := n
				if j+2 < n {
					end = j + 3
				} else {
					out = StateHTMLComment
				}
				spans = appendSpan(spans, n, Span{Start: i, End: end, FG: pal.Comment, Italic: pal.commentItalic()})
				i = end
				continue
			}
			if i+8 < n && text[i+1:i+9] == "![CDATA[" {
				j := i + 9
				for j+2 < n && (text[j] != ']' || text[j+1] != ']' || text[j+2] != '>') {
					j++
				}
				end := n
				if j+2 < n {
					end = j + 3
				}
				spans = appendSpan(spans, n, Span{Start: i, End: end, FG: pal.String})
				i = end
				continue
			}
			if i+1 < n && (text[i+1] == '!' || text[i+1] == '?') {
				j := i + 2
				for j < n && text[j] != '>' {
					j++
				}
				if j < n {
					j++
				}
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Keyword})
				i = j
				continue
			}
			if brEnd, nameEnd, isClose, ok := matchHTMLTagStart(text, i); ok {
				rawKind := classifyHTMLRawTag(text[brEnd:nameEnd], isClose)
				spans = appendSpan(spans, n, Span{Start: i, End: brEnd, FG: pal.Muted})
				tagFG := pal.Keyword
				if text[brEnd] >= 'A' && text[brEnd] <= 'Z' {
					tagFG = pal.Type
				}
				spans = appendSpan(spans, n, Span{Start: brEnd, End: nameEnd, FG: tagFG})
				var closed, selfClosed bool
				spans, i, closed, selfClosed = appendHTMLTagAttrs(spans, text, nameEnd, pal)
				if !closed && !isClose {
					switch rawKind {
					case htmlRawScript:
						out = StateHTMLScriptTag
					case htmlRawStyle:
						out = StateHTMLStyleTag
					default:
						out = StateHTMLTag
					}
					break
				}
				if closed && !selfClosed && rawKind != htmlRawNone {
					pendingRaw = rawKind
					pendingSub = StateNormal
				}
				continue
			}
		}
		if ch == '{' {
			if endTpl, isComment, ok := scanHTMLTemplateBlock(text, i); ok {
				fg := pal.Accent
				italic := false
				if isComment {
					fg = pal.Comment
					italic = pal.commentItalic()
				}
				spans = appendSpan(spans, n, Span{Start: i, End: endTpl, FG: fg, Italic: italic})
				i = endTpl
				continue
			}
		}
		if ch == '@' && i+1 < n && isFastIdentStart(text[i+1]) {
			j := i + 2
			for j < n && (isFastIdentPart(text[j]) || text[j] == '.') {
				j++
			}
			spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Accent})
			i = j
			continue
		}
		if ch == '&' && i+2 < n && (isFastIdentStart(text[i+1]) || text[i+1] == '#') {
			j := i + 2
			for j < n && j < i+12 && (isFastIdentPart(text[j]) || text[j] == '#') {
				j++
			}
			if j < n && text[j] == ';' {
				spans = appendSpan(spans, n, Span{Start: i, End: j + 1, FG: pal.Number})
				i = j + 1
				continue
			}
		}
		i++
	}
	return spans, out
}

// ---------------- CSS / SCSS / Less ----------------

func cssHasBraceBeforeSemi(text string, start int) bool {
	n := len(text)
	paren := 0
	for k := start; k < n; k++ {
		c := text[k]
		if c == '/' && k+1 < n && text[k+1] == '/' {
			return false
		}
		if c == '/' && k+1 < n && text[k+1] == '*' {
			k += 2
			for k+1 < n && (text[k] != '*' || text[k+1] != '/') {
				k++
			}
			k++
			continue
		}
		if c == '"' || c == '\'' {
			q := c
			k++
			for k < n && text[k] != q {
				if text[k] == '\\' && k+1 < n {
					k++
				}
				k++
			}
			continue
		}
		if c == '}' {
			return false
		}
		if c == '(' {
			paren++
		} else if c == ')' && paren > 0 {
			paren--
		} else if paren == 0 {
			if c == '{' {
				return true
			}
			if c == ';' {
				return false
			}
		}
	}
	return false
}

func nextCSSLexState(text string, in LexState) LexState {
	n := len(text)
	i := 0
	if in == StateBlockComment {
		idx := strings.Index(text, "*/")
		if idx < 0 {
			return StateBlockComment
		}
		i = idx + 2
	}
	inSelector := cssHasBraceBeforeSemi(text, i)
	inValue := false
	var lowBuf [32]byte
	for i < n {
		ch := text[i]
		if ch == '/' && i+1 < n && text[i+1] == '*' {
			j := i + 2
			for j+1 < n && (text[j] != '*' || text[j+1] != '/') {
				j++
			}
			if j+1 < n {
				i = j + 2
				continue
			}
			return StateBlockComment
		}
		if ch == '/' && i+1 < n && text[i+1] == '/' {
			return StateNormal
		}
		if ch == '{' {
			inSelector = false
			inValue = false
			i++
			continue
		}
		if ch == ';' {
			inValue = false
			i++
			continue
		}
		if ch == '}' {
			inValue = false
			i++
			inSelector = cssHasBraceBeforeSemi(text, i)
			continue
		}
		if ch == '"' || ch == '\'' {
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
		if ch == '@' && i+1 < n && (isFastIdentStart(text[i+1]) || text[i+1] == '-') {
			i += 2
			for i < n && (isFastIdentPart(text[i]) || text[i] == '-') {
				i++
			}
			continue
		}
		if ch == '!' && i+1 < n && isFastIdentStart(text[i+1]) {
			i += 2
			for i < n && isFastIdentPart(text[i]) {
				i++
			}
			continue
		}
		if ch == '$' && i+1 < n && isFastIdentStart(text[i+1]) {
			i += 2
			for i < n && (isFastIdentPart(text[i]) || text[i] == '-') {
				i++
			}
			continue
		}
		if ch == '-' && i+2 < n && text[i+1] == '-' && isFastIdentStart(text[i+2]) {
			j := i + 3
			for j < n && (isFastIdentPart(text[j]) || text[j] == '-') {
				j++
			}
			k := j
			for k < n && (text[k] == ' ' || text[k] == '\t') {
				k++
			}
			if !inSelector && k < n && text[k] == ':' {
				inValue = true
				i = k + 1
				continue
			}
			i = j
			continue
		}
		if ch == '#' && i+1 < n {
			if text[i+1] == '{' {
				j := i + 2
				for j < n && text[j] != '}' {
					if text[j] == '"' || text[j] == '\'' {
						q := text[j]
						j++
						for j < n && text[j] != q {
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
					j++
				}
				if j < n {
					j++
				}
				i = j
				continue
			}
			if inValue {
				j := i + 1
				for j < n && isCSSHexDigit(text[j]) {
					j++
				}
				if j > i+1 {
					i = j
					continue
				}
			} else if isFastIdentStart(text[i+1]) || text[i+1] == '-' {
				i += 2
				for i < n && (isFastIdentPart(text[i]) || text[i] == '-') {
					i++
				}
				continue
			}
		}
		if inSelector && ch == '&' {
			i++
			continue
		}
		if inSelector && ch == '[' {
			j := i + 1
			stoppedAtComment := false
			for j < n && text[j] != ']' {
				if text[j] == '/' && j+1 < n && (text[j+1] == '*' || text[j+1] == '/') {
					stoppedAtComment = true
					break
				}
				if text[j] == '"' || text[j] == '\'' {
					q := text[j]
					k := j + 1
					for k < n && text[k] != q {
						if text[k] == '\\' && k+1 < n {
							k++
						}
						k++
					}
					if k < n {
						k++
					}
					j = k
					continue
				}
				if isFastIdentStart(text[j]) || text[j] == '-' {
					k := j + 1
					for k < n && (isFastIdentPart(text[k]) || text[k] == '-') {
						k++
					}
					j = k
					continue
				}
				j++
			}
			if !stoppedAtComment && j < n {
				j++
			}
			i = j
			continue
		}
		if inSelector && ch == '.' && i+1 < n && (isFastIdentStart(text[i+1]) || text[i+1] == '-') {
			i += 2
			for i < n && (isFastIdentPart(text[i]) || text[i] == '-') {
				i++
			}
			continue
		}
		if inSelector && ch == ':' && i+1 < n {
			j := i + 1
			if j < n && text[j] == ':' {
				j++
			}
			if j < n && (isFastIdentStart(text[j]) || text[j] == '-') {
				for j < n && (isFastIdentPart(text[j]) || text[j] == '-') {
					j++
				}
				i = j
				continue
			}
		}
		if (ch >= '0' && ch <= '9') ||
			(ch == '.' && i+1 < n && text[i+1] >= '0' && text[i+1] <= '9') ||
			(inValue && ch == '-' && i+1 < n && ((text[i+1] >= '0' && text[i+1] <= '9') || (text[i+1] == '.' && i+2 < n && text[i+2] >= '0' && text[i+2] <= '9'))) {
			j := i + 1
			for j < n && ((text[j] >= '0' && text[j] <= '9') || text[j] == '.') {
				j++
			}
			for j < n && (isFastIdentStart(text[j]) || text[j] == '%') {
				j++
			}
			i = j
			continue
		}
		if isFastIdentStart(ch) {
			j := i + 1
			for j < n && (isFastIdentPart(text[j]) || text[j] == '-') {
				j++
			}
			if inSelector {
				i = j
				continue
			}
			if !inValue {
				k := j
				for k < n && (text[k] == ' ' || text[k] == '\t') {
					k++
				}
				if k < n && text[k] == ':' {
					inValue = true
					i = k + 1
					continue
				}
			}
			if j < n && text[j] == '(' {
				low := lowerASCIIBytes(text[i:j], lowBuf[:])
				if bytesEqual(low, "url") && j+1 < n && text[j+1] != '"' && text[j+1] != '\'' {
					k := j + 1
					for k < n && text[k] != ')' {
						if text[k] == '/' && k+1 < n && text[k+1] == '*' {
							break
						}
						k++
					}
					i = k
					continue
				}
			}
			i = j
			continue
		}
		i++
	}
	return StateNormal
}

func highlightCSSLineState(text string, pal Palette, in LexState) ([]Span, LexState) {
	n := len(text)
	var spans []Span
	i := 0
	out := StateNormal
	if in == StateBlockComment {
		var open bool
		spans, i, open = consumeBlockCommentPrefix(text, pal)
		if open {
			return spans, StateBlockComment
		}
	}

	inSelector := cssHasBraceBeforeSemi(text, i)
	inValue := false
	var lowBuf [32]byte

	for i < n {
		ch := text[i]
		if ch == ' ' || ch == '\t' {
			i++
			continue
		}
		if ch == '/' && i+1 < n && text[i+1] == '*' {
			j := i + 2
			for j+1 < n && (text[j] != '*' || text[j+1] != '/') {
				j++
			}
			end := n
			if j+1 < n {
				end = j + 2
			} else {
				out = StateBlockComment
			}
			spans = appendSpan(spans, n, Span{Start: i, End: end, FG: pal.Comment, Italic: pal.commentItalic()})
			i = end
			continue
		}
		if ch == '/' && i+1 < n && text[i+1] == '/' {
			spans = appendSpan(spans, n, Span{Start: i, End: n, FG: pal.Comment, Italic: pal.commentItalic()})
			break
		}
		if ch == '{' {
			inSelector = false
			inValue = false
			i++
			continue
		}
		if ch == ';' {
			inValue = false
			i++
			continue
		}
		if ch == '}' {
			inValue = false
			i++
			inSelector = cssHasBraceBeforeSemi(text, i)
			continue
		}
		if ch == '"' || ch == '\'' {
			q := ch
			j := i + 1
			for j < n {
				if text[j] == '\\' && j+1 < n {
					j += 2
					continue
				}
				if text[j] == q {
					j++
					break
				}
				j++
			}
			spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.String})
			i = j
			continue
		}
		if ch == '@' && i+1 < n && (isFastIdentStart(text[i+1]) || text[i+1] == '-') {
			j := i + 2
			for j < n && (isFastIdentPart(text[j]) || text[j] == '-') {
				j++
			}
			spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Keyword})
			i = j
			continue
		}
		if ch == '!' && i+1 < n && isFastIdentStart(text[i+1]) {
			j := i + 2
			for j < n && isFastIdentPart(text[j]) {
				j++
			}
			spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Keyword})
			i = j
			continue
		}
		if ch == '$' && i+1 < n && isFastIdentStart(text[i+1]) {
			j := i + 2
			for j < n && (isFastIdentPart(text[j]) || text[j] == '-') {
				j++
			}
			spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Accent})
			i = j
			continue
		}
		if ch == '-' && i+2 < n && text[i+1] == '-' && isFastIdentStart(text[i+2]) {
			j := i + 3
			for j < n && (isFastIdentPart(text[j]) || text[j] == '-') {
				j++
			}
			spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Accent})
			k := j
			for k < n && (text[k] == ' ' || text[k] == '\t') {
				k++
			}
			if !inSelector && k < n && text[k] == ':' {
				inValue = true
				i = k + 1
				continue
			}
			i = j
			continue
		}
		if ch == '#' && i+1 < n {
			if text[i+1] == '{' {
				j := i + 2
				for j < n && text[j] != '}' {
					if text[j] == '"' || text[j] == '\'' {
						q := text[j]
						j++
						for j < n && text[j] != q {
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
					j++
				}
				if j < n {
					j++
				}
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Accent})
				i = j
				continue
			}
			if inValue {
				j := i + 1
				for j < n && isCSSHexDigit(text[j]) {
					j++
				}
				if j > i+1 {
					spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Number})
					i = j
					continue
				}
			} else if isFastIdentStart(text[i+1]) || text[i+1] == '-' {
				j := i + 2
				for j < n && (isFastIdentPart(text[j]) || text[j] == '-') {
					j++
				}
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Func})
				i = j
				continue
			}
		}
		if inSelector && ch == '&' {
			spans = appendSpan(spans, n, Span{Start: i, End: i + 1, FG: pal.Keyword})
			i++
			continue
		}
		if inSelector && ch == '[' {
			j := i + 1
			stoppedAtComment := false
			for j < n && text[j] != ']' {
				if text[j] == '/' && j+1 < n && (text[j+1] == '*' || text[j+1] == '/') {
					stoppedAtComment = true
					break
				}
				if text[j] == '"' || text[j] == '\'' {
					q := text[j]
					k := j + 1
					for k < n && text[k] != q {
						if text[k] == '\\' && k+1 < n {
							k++
						}
						k++
					}
					if k < n {
						k++
					}
					spans = appendSpan(spans, n, Span{Start: j, End: k, FG: pal.String})
					j = k
					continue
				}
				if isFastIdentStart(text[j]) || text[j] == '-' {
					k := j + 1
					for k < n && (isFastIdentPart(text[k]) || text[k] == '-') {
						k++
					}
					spans = appendSpan(spans, n, Span{Start: j, End: k, FG: pal.Func})
					j = k
					continue
				}
				j++
			}
			if !stoppedAtComment && j < n {
				j++
			}
			i = j
			continue
		}
		if inSelector && ch == '.' && i+1 < n && (isFastIdentStart(text[i+1]) || text[i+1] == '-') {
			j := i + 2
			for j < n && (isFastIdentPart(text[j]) || text[j] == '-') {
				j++
			}
			spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Type})
			i = j
			continue
		}
		if inSelector && ch == ':' && i+1 < n {
			j := i + 1
			if j < n && text[j] == ':' {
				j++
			}
			if j < n && (isFastIdentStart(text[j]) || text[j] == '-') {
				for j < n && (isFastIdentPart(text[j]) || text[j] == '-') {
					j++
				}
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Keyword})
				i = j
				continue
			}
		}
		if (ch >= '0' && ch <= '9') ||
			(ch == '.' && i+1 < n && text[i+1] >= '0' && text[i+1] <= '9') ||
			(inValue && ch == '-' && i+1 < n && ((text[i+1] >= '0' && text[i+1] <= '9') || (text[i+1] == '.' && i+2 < n && text[i+2] >= '0' && text[i+2] <= '9'))) {
			j := i + 1
			for j < n && ((text[j] >= '0' && text[j] <= '9') || text[j] == '.') {
				j++
			}
			for j < n && (isFastIdentStart(text[j]) || text[j] == '%') {
				j++
			}
			spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Number})
			i = j
			continue
		}
		if isFastIdentStart(ch) {
			j := i + 1
			for j < n && (isFastIdentPart(text[j]) || text[j] == '-') {
				j++
			}
			if inSelector {
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Keyword})
				i = j
				continue
			}
			if !inValue {
				k := j
				for k < n && (text[k] == ' ' || text[k] == '\t') {
					k++
				}
				if k < n && text[k] == ':' {
					spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Type})
					inValue = true
					i = k + 1
					continue
				}
			}
			if j < n && text[j] == '(' {
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Func})
				low := lowerASCIIBytes(text[i:j], lowBuf[:])
				if bytesEqual(low, "url") && j+1 < n && text[j+1] != '"' && text[j+1] != '\'' {
					k := j + 1
					for k < n && text[k] != ')' {
						if text[k] == '/' && k+1 < n && text[k+1] == '*' {
							break
						}
						k++
					}
					if k > j+1 {
						spans = appendSpan(spans, n, Span{Start: j + 1, End: k, FG: pal.String})
					}
					i = k
					continue
				}
				i = j
				continue
			}
			word := text[i:j]
			isValKw := false
			if len(word) >= 3 && len(word) <= 16 {
				if !hasASCIIUpper(word) {
					isValKw = cssValueKeywords[word]
				} else {
					low := lowerASCIIBytes(word, lowBuf[:])
					isValKw = cssValueKeywords[string(low)]
				}
			}
			if isValKw {
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Number})
			}
			i = j
			continue
		}
		i++
	}
	return spans, out
}

func isCSSHexDigit(b byte) bool {
	return asciiClassLUT[b]&ccHex != 0
}

// isZigIntType matches arbitrary bit-width Zig signed/unsigned integer types (i0..i65535, u0..u65535).
func isZigIntType(word string) bool {
	if len(word) < 2 || len(word) > 6 || (word[0] != 'u' && word[0] != 'i') {
		return false
	}
	val := 0
	for i := 1; i < len(word); i++ {
		c := word[i]
		if c < '0' || c > '9' {
			return false
		}
		val = val*10 + int(c-'0')
	}
	return val <= 65535
}

// ---------------- Dockerfile / Containerfile ----------------

func nextDockerfileLexState(text string, in LexState) LexState {
	n := len(text)
	i := 0
	for i < n && (text[i] == ' ' || text[i] == '\t' || text[i] == '\r') {
		i++
	}
	if i >= n {
		// Blank lines terminate Dockerfile backslash continuations.
		return StateNormal
	}
	if text[i] == '#' {
		// Comment lines inside Dockerfile backslash continuations preserve continuation state.
		return in
	}
	end := n
	for end > i && (text[end-1] == ' ' || text[end-1] == '\t' || text[end-1] == '\r') {
		end--
	}
	if end > i && text[end-1] == '\\' {
		// Count consecutive trailing backslashes (`\\` is an escaped backslash, odd count is line continuation).
		bs := 0
		for k := end - 1; k >= i && text[k] == '\\'; k-- {
			bs++
		}
		if bs&1 == 1 {
			return StateDockerCont
		}
	}
	return StateNormal
}

func highlightDockerfileLineState(text string, pal Palette, in LexState) ([]Span, LexState) {
	n := len(text)
	i := 0
	for i < n && (text[i] == ' ' || text[i] == '\t' || text[i] == '\r') {
		i++
	}
	if i >= n {
		return nil, StateNormal
	}
	if text[i] == '#' {
		j := i + 1
		for j < n && (text[j] == ' ' || text[j] == '\t') {
			j++
		}
		k := j
		for k < n && isFastIdentStart(text[k]) {
			k++
		}
		if k > j && k < n && text[k] == '=' && (asciiEqualFold(text[j:k], "syntax") || asciiEqualFold(text[j:k], "escape") || asciiEqualFold(text[j:k], "check")) {
			spans := appendSpan(nil, n, Span{Start: i, End: k + 1, FG: pal.Keyword})
			if k+1 < n {
				spans = appendSpan(spans, n, Span{Start: k + 1, End: n, FG: pal.String})
			}
			return spans, in
		}
		return appendSpan(nil, n, Span{Start: i, End: n, FG: pal.Comment, Italic: pal.commentItalic()}), in
	}

	out := nextDockerfileLexState(text, in)
	var spans []Span
	escFG := pal.Warning
	if escFG == tcell.ColorDefault || escFG == pal.String {
		escFG = pal.Type
	}
	var lowBuf [32]byte
	isFrom := false
	if in != StateDockerCont && isFastIdentStart(text[i]) {
		j := i + 1
		for j < n && isFastIdentPart(text[j]) {
			j++
		}
		low := lowerASCIIBytes(text[i:j], lowBuf[:])
		if dockerfileInstructions[string(low)] && (j == n || text[j] == ' ' || text[j] == '\t') {
			spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Keyword, Bold: true})
			isFrom = bytesEqual(low, "from")
			i = j
		}
	}

	for i < n {
		ch := text[i]
		if ch == '\\' {
			rest := i + 1
			for rest < n && (text[rest] == ' ' || text[rest] == '\t' || text[rest] == '\r') {
				rest++
			}
			if rest == n {
				spans = appendSpan(spans, n, Span{Start: i, End: i + 1, FG: pal.Muted})
				break
			}
			_, w := utf8.DecodeRuneInString(text[i+1:])
			spans = appendSpan(spans, n, Span{Start: i, End: i + 1 + w, FG: escFG})
			i += 1 + w
			continue
		}
		if ch == '#' && (i == 0 || text[i-1] == ' ' || text[i-1] == '\t') {
			spans = appendSpan(spans, n, Span{Start: i, End: n, FG: pal.Comment, Italic: pal.commentItalic()})
			break
		}
		if ch == '"' {
			var end int
			spans, end = appendShellDoubleString(spans, text, i, pal)
			i = end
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
		if ch == '-' && i+2 < n && text[i+1] == '-' && isFastIdentStart(text[i+2]) && (i == 0 || text[i-1] == ' ' || text[i-1] == '\t') {
			j := i + 3
			for j < n && (isFastIdentPart(text[j]) || text[j] == '-') {
				j++
			}
			spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Type})
			i = j
			continue
		}
		if ch == '$' && i+1 < n {
			if endExp := scanShellDollarExpansion(text, i); endExp > i {
				spans = appendSpan(spans, n, Span{Start: i, End: endExp, FG: pal.Accent})
				i = endExp
				continue
			}
		}
		if ch >= '0' && ch <= '9' && (i == 0 || !isFastIdentPart(text[i-1])) {
			j := i + 1
			for j < n && (text[j] >= '0' && text[j] <= '9') {
				j++
			}
			if j == n || (!isFastIdentPart(text[j]) && text[j] != '.' && text[j] != '/') {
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
			if j < n && text[j] == '=' {
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Func})
				i = j + 1
				continue
			}
			if isFrom && asciiEqualFold(word, "as") && (j == n || text[j] == ' ' || text[j] == '\t') {
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Keyword})
				i = j
				continue
			}
			if shKeywords[word] && (j == n || text[j] == ' ' || text[j] == '\t' || text[j] == ';') {
				fg := pal.Keyword
				if word == "true" || word == "false" {
					fg = pal.Number
				}
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: fg})
			}
			i = j
			continue
		}
		i++
	}
	return spans, out
}
