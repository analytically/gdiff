package highlight

import (
	"unicode"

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
		"when": true, "where": true, "while": true,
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
		"i8": true, "u8": true, "i16": true, "u16": true, "i32": true, "u32": true,
		"i64": true, "u64": true, "i128": true, "u128": true, "isize": true, "usize": true,
		"c_char": true, "c_short": true, "c_ushort": true, "c_int": true, "c_uint": true,
		"c_long": true, "c_ulong": true, "c_longlong": true, "c_ulonglong": true,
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
		return highlightDockerfileLine(text, pal), StateNormal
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
	}
	var lowBuf [32]byte
	for i < n {
		ch := text[i]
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
		if ch == '\'' {
			escaped := i > 0 && (text[i-1] == 'E' || text[i-1] == 'e') && (i == 1 || !isFastIdentPart(text[i-2]))
			j := i + 1
			for j < n {
				if escaped && text[j] == '\\' && j+1 < n {
					j += 2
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
			spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.String})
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
		if (ch == '$' || ch == ':' || ch == '@') && i+1 < n && (isFastIdentPart(text[i+1]) && !(ch == ':' && text[i+1] == ':')) {
			if ch == ':' && i > 0 && text[i-1] == ':' {
				i++
				continue
			}
			j := i + 1
			for j < n && isFastIdentPart(text[j]) {
				j++
			}
			spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Accent})
			i = j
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
			if (ch == 'E' || ch == 'e') && i+1 < n && text[i+1] == '\'' {
				i++
				continue
			}
			j := i + 1
			for j < n && isFastIdentPart(text[j]) {
				j++
			}
			low := lowerASCIIBytes(text[i:j], lowBuf[:])
			if bytesEqual(low, "true") || bytesEqual(low, "false") || bytesEqual(low, "null") {
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Number})
			} else if sqlTypes[string(low)] {
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Type})
			} else if sqlKeywords[string(low)] {
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Keyword})
			} else if j < n && text[j] == '(' {
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Func})
			}
			i = j
			continue
		}
		i++
	}
	return spans, out
}

func highlightJVMOrSwiftLineState(lang fastLang, text string, pal Palette, in LexState) ([]Span, LexState) {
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
	} else if in == StatePyTripleDouble && lang != langZig {
		end, closed := scanPyTripleQuote(text, 0, '"')
		spans = appendSpan(spans, n, Span{Start: 0, End: end, FG: pal.String})
		if !closed {
			return spans, StatePyTripleDouble
		}
		i = end
	}

	var kw, types map[string]bool
	switch lang {
	case langJava:
		kw, types = javaKeywords, javaTypes
	case langKotlin:
		kw = kotlinKeywords
	case langSwift:
		kw = swiftKeywords
	case langZig:
		kw, types = zigKeywords, zigTypes
	}

	for i < n {
		ch := text[i]
		if ch == '/' && i+1 < n && text[i+1] == '/' {
			spans = appendSpan(spans, n, Span{Start: i, End: n, FG: pal.Comment, Italic: pal.commentItalic()})
			break
		}
		if ch == '/' && i+1 < n && text[i+1] == '*' && lang != langZig {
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
		if lang == langZig && ch == '\\' && i+1 < n && text[i+1] == '\\' {
			spans = appendSpan(spans, n, Span{Start: i, End: n, FG: pal.String})
			break
		}
		if ch == '@' && i+1 < n && isFastIdentStart(text[i+1]) {
			j := i + 2
			for j < n && isFastIdentPart(text[j]) {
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
		if lang == langSwift && ch == '#' && i+1 < n && isFastIdentStart(text[i+1]) {
			j := i + 2
			for j < n && isFastIdentPart(text[j]) {
				j++
			}
			spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Keyword})
			i = j
			continue
		}
		if ch == '"' && lang != langZig && i+2 < n && text[i+1] == '"' && text[i+2] == '"' {
			end, closed := scanPyTripleQuote(text, i+3, '"')
			spans = appendSpan(spans, n, Span{Start: i, End: end, FG: pal.String})
			if !closed {
				out = StatePyTripleDouble
				break
			}
			i = end
			continue
		}
		if ch == '"' || ch == '\'' || (lang == langKotlin && ch == '`') {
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
			spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.String})
			i = j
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
			for j < n && isFastIdentPart(text[j]) {
				j++
			}
			word := text[i:j]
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
			if kw[word] {
				fg := pal.Keyword
				if word == "true" || word == "false" || word == "null" || word == "nil" || word == "undefined" {
					fg = pal.Number
				}
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: fg})
				i = j
				continue
			}
			if types != nil && types[word] {
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Type})
				i = j
				continue
			}
			if j < n && text[j] == '(' {
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Func})
				i = j
				continue
			}
			if len(word) > 1 && unicode.IsUpper(rune(word[0])) {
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
		i++
	}
	return spans, out
}

func highlightRubyLine(text string, pal Palette) []Span {
	n := len(text)
	var spans []Span
	afterDef := false
	for i := 0; i < n; {
		ch := text[i]
		if ch == '#' {
			spans = appendSpan(spans, n, Span{Start: i, End: n, FG: pal.Comment, Italic: pal.commentItalic()})
			break
		}
		if ch == '"' || ch == '\'' || ch == '`' {
			q := ch
			j := i + 1
			for j < n {
				if text[j] == '\\' {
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
			spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.String})
			i = j
			afterDef = false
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
				continue
			}
		}
		if ch == ':' && i+1 < n && isFastIdentStart(text[i+1]) && (i == 0 || (text[i-1] != ':' && !isFastIdentPart(text[i-1]))) {
			j := i + 2
			for j < n && isFastIdentPart(text[j]) {
				j++
			}
			if j < n && (text[j] == '?' || text[j] == '!') {
				j++
			}
			spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Number})
			i = j
			afterDef = false
			continue
		}
		if ch >= '0' && ch <= '9' && (i == 0 || !isFastIdentPart(text[i-1])) {
			j := i + 1
			for j < n && (isFastIdentPart(text[j]) || text[j] == '.') {
				j++
			}
			spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Number})
			i = j
			afterDef = false
			continue
		}
		if isFastIdentStart(ch) {
			j := i + 1
			for j < n && isFastIdentPart(text[j]) {
				j++
			}
			if j < n && (text[j] == '?' || text[j] == '!') {
				j++
			}
			word := text[i:j]
			if j < n && text[j] == ':' && (j+1 >= n || text[j+1] != ':') {
				spans = appendSpan(spans, n, Span{Start: i, End: j + 1, FG: pal.Func})
				i = j + 1
				afterDef = false
				continue
			}
			if afterDef {
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Func})
				afterDef = false
				i = j
				continue
			}
			if rubyKeywords[word] {
				fg := pal.Keyword
				if word == "true" || word == "false" || word == "nil" {
					fg = pal.Number
				}
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: fg})
				afterDef = word == "def"
				i = j
				continue
			}
			if unicode.IsUpper(rune(word[0])) {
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
		if ch != ' ' && ch != '\t' && ch != '.' {
			afterDef = false
		}
		i++
	}
	return spans
}

func highlightHCLLineState(text string, pal Palette, in LexState) ([]Span, LexState) {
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
	for i < n {
		ch := text[i]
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
			j := i + 1
			for j < n {
				if text[j] == '\\' {
					j += 2
					continue
				}
				if text[j] == '"' {
					j++
					break
				}
				j++
			}
			if j > n {
				j = n
			}
			spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.String})
			i = j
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
			k := j
			for k < n && (text[k] == ' ' || text[k] == '\t') {
				k++
			}
			if k < n && text[k] == '=' && (k+1 >= n || (text[k+1] != '=' && text[k+1] != '>')) {
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Func})
				i = j
				continue
			}
			if hclKeywords[word] {
				fg := pal.Keyword
				if word == "true" || word == "false" || word == "null" {
					fg = pal.Number
				}
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: fg})
			} else if hclTypes[word] {
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Type})
			} else if j < n && text[j] == '(' {
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Func})
			}
			i = j
			continue
		}
		i++
	}
	return spans, out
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
	for i < n {
		ch := text[i]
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
		if ch == '"' || ch == '\'' {
			q := ch
			j := i + 1
			for j < n {
				if text[j] == '\\' {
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
			spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.String})
			i = j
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
			for j < n && isFastIdentPart(text[j]) {
				j++
			}
			word := text[i:j]
			if protoTypes[word] {
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Type})
			} else if protoKeywords[word] {
				fg := pal.Keyword
				if word == "true" || word == "false" {
					fg = pal.Number
				}
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: fg})
			} else if unicode.IsUpper(rune(word[0])) {
				fg := pal.Type
				if len(word) > 1 && isAllCapsMacro(word) {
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

func nextHTMLLexState(text string, in LexState) LexState {
	n := len(text)
	i := 0
	if in == StateHTMLComment {
		j := 0
		for j+2 < n && (text[j] != '-' || text[j+1] != '-' || text[j+2] != '>') {
			j++
		}
		if j+2 >= n {
			return StateHTMLComment
		}
		i = j + 3
	}
	for i < n {
		ch := text[i]
		if ch == '<' && i+3 < n && text[i+1] == '!' && text[i+2] == '-' && text[i+3] == '-' {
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
		if ch == '<' && i+1 < n && (text[i+1] == '!' || text[i+1] == '?') {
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
		if ch == '<' && i+1 < n && (isFastIdentStart(text[i+1]) || (text[i+1] == '/' && i+2 < n && isFastIdentStart(text[i+2]))) {
			j := i + 2
			for j < n && (isFastIdentPart(text[j]) || text[j] == '-' || text[j] == ':' || text[j] == '.') {
				j++
			}
			i = j
			for i < n {
				c := text[i]
				if c == '>' {
					i++
					break
				}
				if c == '/' && i+1 < n && text[i+1] == '>' {
					i += 2
					break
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
				i++
			}
			continue
		}
		if ch == '{' && i+1 < n && (text[i+1] == '{' || text[i+1] == '%' || text[i+1] == '#') {
			kind := text[i+1]
			closeCh := byte('}')
			if kind == '%' {
				closeCh = '%'
			} else if kind == '#' {
				closeCh = '#'
			}
			j := i + 2
			for j+1 < n && (text[j] != closeCh || text[j+1] != '}') {
				j++
			}
			if j+1 < n {
				i = j + 2
			} else {
				i = n
			}
			continue
		}
		i++
	}
	return StateNormal
}

func highlightHTMLLineState(text string, pal Palette, in LexState) ([]Span, LexState) {
	n := len(text)
	var spans []Span
	i := 0
	out := StateNormal
	if in == StateHTMLComment {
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
	}

	for i < n {
		ch := text[i]
		// HTML/XML comment <!-- ... -->
		if ch == '<' && i+3 < n && text[i+1] == '!' && text[i+2] == '-' && text[i+3] == '-' {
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
		// <!DOCTYPE ...> or <![CDATA[...]]>
		if ch == '<' && i+1 < n && (text[i+1] == '!' || text[i+1] == '?') {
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
		// Tag <tag attr="val"> or </tag>
		if ch == '<' && i+1 < n && (isFastIdentStart(text[i+1]) || (text[i+1] == '/' && i+2 < n && isFastIdentStart(text[i+2]))) {
			brEnd := i + 1
			if text[brEnd] == '/' {
				brEnd++
			}
			spans = appendSpan(spans, n, Span{Start: i, End: brEnd, FG: pal.Muted})
			tStart := brEnd
			j := tStart + 1
			for j < n && (isFastIdentPart(text[j]) || text[j] == '-' || text[j] == ':' || text[j] == '.') {
				j++
			}
			spans = appendSpan(spans, n, Span{Start: tStart, End: j, FG: pal.Keyword})
			i = j
			// Scan attributes until '>'
			for i < n {
				c := text[i]
				if c == '>' {
					spans = appendSpan(spans, n, Span{Start: i, End: i + 1, FG: pal.Muted})
					i++
					break
				}
				if c == '/' && i+1 < n && text[i+1] == '>' {
					spans = appendSpan(spans, n, Span{Start: i, End: i + 2, FG: pal.Muted})
					i += 2
					break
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
				if isFastIdentStart(c) || c == ':' || c == '@' {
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
			continue
		}
		// Jinja / Vue / Handlebars {{ ... }}, {% ... %}, {# ... #}
		if ch == '{' && i+1 < n && (text[i+1] == '{' || text[i+1] == '%' || text[i+1] == '#') {
			kind := text[i+1]
			closeCh := byte('}')
			if kind == '%' {
				closeCh = '%'
			} else if kind == '#' {
				closeCh = '#'
			}
			j := i + 2
			for j+1 < n && (text[j] != closeCh || text[j+1] != '}') {
				j++
			}
			end := n
			if j+1 < n {
				end = j + 2
			}
			fg := pal.Accent
			italic := false
			if kind == '#' {
				fg = pal.Comment
				italic = pal.commentItalic()
			}
			spans = appendSpan(spans, n, Span{Start: i, End: end, FG: fg, Italic: italic})
			i = end
			continue
		}
		// Razor @ident (.cshtml)
		if ch == '@' && i+1 < n && isFastIdentStart(text[i+1]) {
			j := i + 2
			for j < n && (isFastIdentPart(text[j]) || text[j] == '.') {
				j++
			}
			spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Accent})
			i = j
			continue
		}
		// HTML entity &amp; / &#42;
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

	// Determine whether the line begins with selectors before '{'.
	inSelector := false
	for k := i; k < n; k++ {
		if text[k] == '{' {
			inSelector = true
			break
		}
		if text[k] == ';' {
			break
		}
	}
	inValue := false
	var lowBuf [32]byte

	for i < n {
		ch := text[i]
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
		if ch == ';' || ch == '}' {
			inValue = false
			i++
			continue
		}
		if ch == '"' || ch == '\'' {
			q := ch
			j := i + 1
			for j < n {
				if text[j] == '\\' {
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
		// --custom-property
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
		// Numeric values + units (0.75rem, 100%, 26, -4px).
		if (ch >= '0' && ch <= '9') || (ch == '.' && i+1 < n && text[i+1] >= '0' && text[i+1] <= '9') {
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
				i = j
				continue
			}
			low := lowerASCIIBytes(text[i:j], lowBuf[:])
			if cssValueKeywords[string(low)] {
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
	return (b >= '0' && b <= '9') || (b >= 'a' && b <= 'f') || (b >= 'A' && b <= 'F')
}

func highlightDockerfileLine(text string, pal Palette) []Span {
	n := len(text)
	i := 0
	for i < n && (text[i] == ' ' || text[i] == '\t') {
		i++
	}
	if i >= n {
		return nil
	}
	if text[i] == '#' {
		return appendSpan(nil, n, Span{Start: i, End: n, FG: pal.Comment, Italic: pal.commentItalic()})
	}
	var spans []Span
	var lowBuf [32]byte
	isFrom := false
	if isFastIdentStart(text[i]) {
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
		if ch == '#' && (i == 0 || text[i-1] == ' ' || text[i-1] == '\t') {
			spans = appendSpan(spans, n, Span{Start: i, End: n, FG: pal.Comment, Italic: pal.commentItalic()})
			break
		}
		if ch == '"' || ch == '\'' {
			q := ch
			noEsc := q == '\''
			j := i + 1
			for j < n {
				if text[j] == '\\' && !noEsc {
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
			spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.String})
			i = j
			continue
		}
		// Instruction flags like --mount=..., --from=..., --platform=...
		if ch == '-' && i+2 < n && text[i+1] == '-' && isFastIdentStart(text[i+2]) && (i == 0 || text[i-1] == ' ' || text[i-1] == '\t') {
			j := i + 3
			for j < n && (isFastIdentPart(text[j]) || text[j] == '-') {
				j++
			}
			spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Type})
			i = j
			continue
		}
		if ch == '$' && i+1 < n && (isFastIdentStart(text[i+1]) || text[i+1] == '{') {
			j := i + 1
			if text[j] == '{' {
				j++
				for j < n && text[j] != '}' {
					j++
				}
				if j < n {
					j++
				}
			} else {
				for j < n && isFastIdentPart(text[j]) {
					j++
				}
			}
			spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Accent})
			i = j
			continue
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
		if isFastIdentStart(ch) && (i == 0 || (text[i-1] != '/' && text[i-1] != '.' && text[i-1] != '-')) {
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
	return spans
}
