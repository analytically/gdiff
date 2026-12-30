package highlight

import "github.com/gdamore/tcell/v2"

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
		"returns": true, "language": true,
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
)

func scanSQLBracketIdent(text string, i int) (int, bool) {
	n := len(text)
	if i+2 < n && text[i] == '[' && isFastIdentStart(text[i+1]) && (i == 0 || (!isFastIdentPart(text[i-1]) && text[i-1] != ']')) {
		j := i + 2
		for j < n && text[j] != ']' {
			j++
		}
		if j < n {
			return j + 1, false
		}
		return i, true
	}
	return i, false
}

func sqlDollarStateForTag(tag string) LexState {
	if tag == "$$" {
		return stateSQLDollarQuote
	}
	// 24-bit FNV-1a hash of the named $tag$ (guaranteed non-zero to distinguish from bare $$).
	var h uint32 = 2166136261
	for i := 0; i < len(tag); i++ {
		h ^= uint32(tag[i])
		h *= 16777619
	}
	h &= 0xffffff
	if h == 0 {
		h = 1
	}
	return stateSQLDollarQuote | LexState(h<<8)
}

func scanSQLDollarClose(text string, in LexState) (end int, closed bool) {
	n := len(text)
	if in == stateSQLDollarQuote {
		for j := 0; j+1 < n; j++ {
			if text[j] == '$' && text[j+1] == '$' {
				return j + 2, true
			}
		}
		return n, false
	}
	for j := 0; j < n; j++ {
		if text[j] != '$' {
			continue
		}
		if tagEnd, ok := matchSQLDollarTag(text, j); ok {
			if sqlDollarStateForTag(text[j:tagEnd]) == in {
				return tagEnd, true
			}
		}
	}
	return n, false
}

func nextSQLLexState(text string, in LexState) LexState {
	n := len(text)
	i := 0
	if in == stateBlockComment {
		j := 0
		for j+1 < n && (text[j] != '*' || text[j+1] != '/') {
			j++
		}
		if j+1 >= n {
			return stateBlockComment
		}
		i = j + 2
	} else if in.base() == stateSQLDollarQuote {
		end, closed := scanSQLDollarClose(text, in)
		if !closed {
			return in
		}
		i = end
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
			return stateBlockComment
		}
		if ch == '$' {
			if tagEnd, ok := matchSQLDollarTag(text, i); ok {
				tag := text[i:tagEnd]
				closeIdx := indexSubstr(text[tagEnd:], tag)
				if closeIdx >= 0 {
					i = tagEnd + closeIdx + len(tag)
					continue
				}
				return sqlDollarStateForTag(tag)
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
			brEnd, noMore := scanSQLBracketIdent(text, i)
			if brEnd > i {
				i = brEnd
				continue
			}
			if noMore {
				noBracketClose = true
			}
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
	if in == stateBlockComment {
		var open bool
		spans, i, open = consumeBlockCommentPrefix(text, pal)
		if open {
			return spans, stateBlockComment
		}
	} else if in.base() == stateSQLDollarQuote {
		end, closed := scanSQLDollarClose(text, in)
		spans = appendSpan(spans, n, Span{Start: 0, End: end, FG: pal.String})
		if !closed {
			return spans, in
		}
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
				out = stateBlockComment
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
				return spans, sqlDollarStateForTag(tag)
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
			brEnd, noMore := scanSQLBracketIdent(text, i)
			if brEnd > i {
				spans = appendSpan(spans, n, Span{Start: i, End: brEnd, FG: pal.Type})
				i = brEnd
				continue
			}
			if noMore {
				noBracketClose = true
			}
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
		if (ch >= '0' && ch <= '9' && (i == 0 || !isFastIdentPart(text[i-1]))) ||
			(ch == '.' && i+1 < n && text[i+1] >= '0' && text[i+1] <= '9' && (i == 0 || (!isFastIdentPart(text[i-1]) && text[i-1] != '.'))) {
			isHex := ch == '0' && i+1 < n && (text[i+1] == 'x' || text[i+1] == 'X')
			seenDot := ch == '.'
			j := i + 1
			for j < n {
				c := text[j]
				if isFastIdentPart(c) {
					j++
					continue
				}
				if c == '.' && !seenDot && !isHex && j+1 < n && text[j+1] >= '0' && text[j+1] <= '9' {
					seenDot = true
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
