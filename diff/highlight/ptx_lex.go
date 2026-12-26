package highlight

import "strings"

var ptxTypes = map[string]bool{
	"s4": true, "u4": true,
	"u8": true, "u16": true, "u32": true, "u64": true,
	"s8": true, "s16": true, "s32": true, "s64": true,
	"b8": true, "b16": true, "b32": true, "b64": true, "b128": true,
	"f16": true, "f16x2": true, "bf16": true, "bf16x2": true,
	"e4m3": true, "e5m2": true, "e4m3x2": true, "e5m2x2": true,
	"e2m1": true, "e2m1x2": true, "e2m1x4": true, "e2m3": true, "e3m2": true, "ue8m0": true,
	"f32": true, "f32x2": true, "f64": true, "pred": true,
	"v2": true, "v4": true, "v8": true, "tf32": true,
}

func isSASSRegister(tok string) bool {
	if len(tok) < 2 {
		return false
	}
	if tok == "RZ" || tok == "URZ" || tok == "PT" || tok == "UPT" || strings.HasPrefix(tok, "SR_") {
		return true
	}
	rest := tok
	if rest[0] == 'U' {
		rest = rest[1:]
	}
	if len(rest) < 2 || (rest[0] != 'R' && rest[0] != 'P' && rest[0] != 'B') {
		return false
	}
	for i := 1; i < len(rest); i++ {
		if rest[i] < '0' || rest[i] > '9' {
			return false
		}
	}
	return len(rest) <= 4
}

func isPTXIdentByte(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') ||
		(b >= '0' && b <= '9') || b == '_' || b == '.' || b == '$'
}

func scanPTXNumberEnd(text string, start int) int {
	n := len(text)
	j := start
	if j < n && (text[j] == '+' || text[j] == '-') {
		j++
	}
	if j >= n || text[j] < '0' || text[j] > '9' {
		return start
	}
	// Handle PTX exact hex float literals (0fXXXXXXXX / 0dXXXXXXXXXXXXXXXX).
	if text[j] == '0' && j+1 < n && (text[j+1] == 'f' || text[j+1] == 'F' || text[j+1] == 'd' || text[j+1] == 'D') {
		j += 2
		for j < n {
			b := text[j]
			if (b >= '0' && b <= '9') || (b >= 'a' && b <= 'f') || (b >= 'A' && b <= 'F') {
				j++
				continue
			}
			break
		}
		return j
	}
	return scanAsmNumberEnd(text, start)
}

// highlightPTXLine lexes NVIDIA CUDA PTX (.ptx) and SASS (.sass) assembly.
// Unlike GAS/NASM, ';' is a statement terminator (not a comment), predicates use
// @%pN / @!%pN before mnemonics, registers use %r/%rd/%f/%p/%tid.x with arbitrary
// indices, and hex floats use 0fXXXXXXXX / 0dXXXXXXXXXXXXXXXX.
func highlightPTXLine(text string, pal Palette) []Span {
	spans, _ := highlightPTXLineState(text, pal, StateNormal)
	return spans
}

func nextPTXLexState(text string, in LexState) LexState {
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
		if ch == '/' && i+1 < n && text[i+1] == '/' {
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
			continue
		}
		i++
	}
	return StateNormal
}

func highlightPTXLineState(text string, pal Palette, in LexState) ([]Span, LexState) {
	n := len(text)
	if n == 0 {
		return nil, in
	}
	numFG := pal.Number
	if numFG == 0 {
		numFG = pal.Accent
	}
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
	expectMnemonic := true
	afterEntryOrFunc := false
	parenDepth := 0

	for i < n {
		ch := text[i]
		if ch == ' ' || ch == '\t' {
			i++
			continue
		}
		if ch == '(' {
			parenDepth++
			i++
			continue
		}
		if ch == ')' {
			if parenDepth > 0 {
				parenDepth--
			}
			i++
			continue
		}
		// Comments: //... or /*...*/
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
		// Statement terminator ';'
		if ch == ';' {
			spans = appendSpan(spans, n, Span{Start: i, End: i + 1, FG: pal.Muted})
			i++
			expectMnemonic = true
			continue
		}
		// String literal.
		if ch == '"' {
			j := i + 1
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
			spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.String})
			i = j
			expectMnemonic = false
			continue
		}
		// Predicate prefix: @%p4, @!%p4 (PTX) or @P0, @!UP0, @!PT (SASS).
		if ch == '@' {
			j := i + 1
			if j < n && text[j] == '!' {
				j++
			}
			spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Keyword})
			i = j
			if i < n && text[i] == '%' {
				k := i + 1
				for k < n && isPTXIdentByte(text[k]) {
					k++
				}
				spans = appendSpan(spans, n, Span{Start: i, End: k, FG: pal.Type})
				i = k
			} else if i < n && (text[i] == 'P' || text[i] == 'U') {
				k := i + 1
				for k < n && isFastIdentPart(text[k]) {
					k++
				}
				if isSASSRegister(text[i:k]) {
					spans = appendSpan(spans, n, Span{Start: i, End: k, FG: pal.Type})
					i = k
				}
			}
			continue
		}
		// PTX register (%r4, %rd18, %r376, %f176, %p4, %tid.x, ...).
		if ch == '%' && i+1 < n && isPTXIdentByte(text[i+1]) {
			j := i + 1
			for j < n && isPTXIdentByte(text[j]) {
				j++
			}
			spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Type})
			i = j
			expectMnemonic = false
			continue
		}
		// PTX label ($L__BB122_18 or $L__BB122_18:).
		if ch == '$' && i+1 < n && isPTXIdentByte(text[i+1]) {
			j := i + 1
			for j < n && isPTXIdentByte(text[j]) {
				j++
			}
			bold := false
			if j < n && text[j] == ':' {
				j++
				bold = true
			}
			spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Func, Bold: bold})
			i = j
			expectMnemonic = bold
			continue
		}
		// Numeric literal (including signed integers and 0fXXXXXXXX / 0d... hex floats).
		if (ch >= '0' && ch <= '9') || ((ch == '+' || ch == '-') && i+1 < n && text[i+1] >= '0' && text[i+1] <= '9') {
			end := scanPTXNumberEnd(text, i)
			if end > i {
				spans = appendSpan(spans, n, Span{Start: i, End: end, FG: numFG})
				i = end
				expectMnemonic = false
				continue
			}
		}
		// PTX directive or type modifier (.reg, .entry, .u32, .f32, .param, .global, ...).
		if ch == '.' && i+1 < n && isPTXIdentByte(text[i+1]) {
			j := i + 1
			for j < n && isPTXIdentByte(text[j]) {
				j++
			}
			var nameBuf [16]byte
			name := lowerASCIIBytes(text[i+1:j], nameBuf[:])
			if ptxTypes[string(name)] {
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Type})
			} else {
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Keyword})
				if bytesEqual(name, "entry") || bytesEqual(name, "func") {
					afterEntryOrFunc = true
				}
			}
			i = j
			expectMnemonic = false
			continue
		}
		// Identifier: label definition, entry/func name, or opcode (with optional dotted modifiers).
		if (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || ch == '_' {
			j := i + 1
			for j < n && isPTXIdentByte(text[j]) {
				j++
			}
			if j < n && text[j] == ':' {
				spans = appendSpan(spans, n, Span{Start: i, End: j + 1, FG: pal.Func, Bold: true})
				i = j + 1
				expectMnemonic = true
				continue
			}
			if afterEntryOrFunc && parenDepth == 0 {
				afterEntryOrFunc = false
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Func, Bold: true})
				i = j
				continue
			}
			if expectMnemonic {
				expectMnemonic = false
				if dot := strings.IndexByte(text[i:j], '.'); dot > 0 {
					spans = appendSpan(spans, n, Span{Start: i, End: i + dot, FG: pal.Keyword})
					spans = appendSpan(spans, n, Span{Start: i + dot, End: j, FG: pal.Accent})
				} else {
					spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Keyword})
				}
				i = j
				continue
			}
			// SASS operand register (R0, UR4, RZ, P0, SR_TID.X).
			baseTok := text[i:j]
			if dot := strings.IndexByte(baseTok, '.'); dot > 0 {
				baseTok = baseTok[:dot]
			}
			if isSASSRegister(baseTok) {
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Type})
			}
			i = j
			continue
		}
		i++
	}
	return spans, out
}
