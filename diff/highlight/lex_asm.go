package highlight

import "strings"

var (
	asmPreprocDirs = map[string]bool{
		"include": true, "define": true, "undef": true,
		"if": true, "ifdef": true, "ifndef": true, "elif": true, "else": true, "endif": true,
		"pragma": true, "error": true, "warning": true, "line": true,
	}

	asmFlags = map[string]bool{
		"RODATA": true, "NOPTR": true, "NOSPLIT": true, "DUPOK": true,
		"WRAPPER": true, "NEEDCTXT": true, "LOCAL": true, "TLSBSS": true,
		"NOFRAME": true, "TOPFRAME": true, "ABIINTERNAL": true,
	}

	asmDirectives = map[string]bool{
		"text": true, "funcdata": true, "pcdata": true, "pcalign": true,
		"byte": true, "word": true, "long": true, "quad": true,
		"section": true, "segment": true, "global": true, "globl": true, "extern": true,
		"bits": true, "default": true, "align": true, "p2align": true, "balign": true,
		"macro": true, "endm": true, "equ": true, "set": true,
		"db": true, "dw": true, "dd": true, "dq": true, "dt": true,
		"resb": true, "resw": true, "resd": true, "resq": true,
		"struc": true, "endstruc": true, "proc": true, "endp": true,
	}

	asmPrefixes = map[string]bool{
		"lock": true, "rep": true, "repe": true, "repz": true, "repne": true, "repnz": true,
	}

	asmNamedRegs = map[string]bool{
		// Plan 9 pseudo-registers.
		"sb": true, "fp": true, "pc": true, "sp": true, "g": true,
		// x86 / x86-64 GPRs, segments, flags.
		"al": true, "bl": true, "cl": true, "dl": true, "ah": true, "bh": true, "ch": true, "dh": true,
		"sil": true, "dil": true, "bpl": true, "spl": true,
		"ax": true, "bx": true, "cx": true, "dx": true, "si": true, "di": true, "bp": true, "ip": true,
		"eax": true, "ebx": true, "ecx": true, "edx": true, "esi": true, "edi": true, "ebp": true, "esp": true, "eip": true,
		"rax": true, "rbx": true, "rcx": true, "rdx": true, "rsi": true, "rdi": true, "rbp": true, "rsp": true, "rip": true,
		"cs": true, "ds": true, "es": true, "fs": true, "gs": true, "ss": true,
		"flags": true, "eflags": true, "rflags": true,
		// ARM64 / RISC-V named registers & shift/extend modifiers.
		"zr": true, "xzr": true, "wzr": true, "lr": true, "nzcv": true, "fpsr": true, "fpcr": true,
		"zero": true, "ra": true, "gp": true, "tp": true,
	}

	asmShiftModifiers = map[string]bool{
		"lsl": true, "lsr": true, "asr": true, "ror": true,
		"uxtb": true, "uxth": true, "uxtw": true, "uxtx": true,
		"sxtb": true, "sxth": true, "sxtw": true, "sxtx": true,
	}
)

func isAsmNumberedReg(low []byte) bool {
	if len(low) < 2 {
		return false
	}
	// Strip optional ARM64 NEON/SVE lane arrangement suffix (e.g. "v0.4s" -> "v0").
	for idx, b := range low {
		if b == '.' {
			if idx > 0 {
				low = low[:idx]
			}
			break
		}
	}
	parseNum := func(s []byte, maxN int) bool {
		if len(s) == 0 || len(s) > 2 {
			return false
		}
		n := 0
		for i := 0; i < len(s); i++ {
			if s[i] < '0' || s[i] > '9' {
				return false
			}
			n = n*10 + int(s[i]-'0')
		}
		return n <= maxN
	}

	switch {
	case bytesHasPrefix(low, "xmm"), bytesHasPrefix(low, "ymm"), bytesHasPrefix(low, "zmm"):
		return parseNum(low[3:], 31)
	case bytesHasPrefix(low, "mm"), bytesHasPrefix(low, "st"), bytesHasPrefix(low, "cr"), bytesHasPrefix(low, "dr"):
		return parseNum(low[2:], 15)
	case bytesHasPrefix(low, "fa"), bytesHasPrefix(low, "ft"), bytesHasPrefix(low, "fs"):
		return parseNum(low[2:], 11)
	}

	switch low[0] {
	case 'x', 'y', 'z', 'v', 'q', 'd', 's', 'h', 'b', 'w', 'f':
		return parseNum(low[1:], 31)
	case 'r':
		// x86-64 r8..r15 with optional b/w/l/d width suffix, or ARM64 r0..r30.
		rest := low[1:]
		if len(rest) >= 2 {
			last := rest[len(rest)-1]
			if last == 'b' || last == 'w' || last == 'l' || last == 'd' {
				return parseNum(rest[:len(rest)-1], 15)
			}
		}
		return parseNum(rest, 31)
	case 'k', 'm':
		return parseNum(low[1:], 7)
	case 'p':
		return parseNum(low[1:], 15)
	case 'a':
		return parseNum(low[1:], 7)
	case 't':
		return parseNum(low[1:], 6)
	}
	return false
}

func isAsmRegister(tok string) bool {
	if len(tok) == 0 {
		return false
	}
	if tok[0] == '%' {
		tok = tok[1:]
	}
	var lowBuf [16]byte
	low := lowerASCIIBytes(tok, lowBuf[:])
	if asmNamedRegs[string(low)] {
		return true
	}
	return isAsmNumberedReg(low)
}

func isAsmIdentByte(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') ||
		(b >= '0' && b <= '9') || b == '_' || b == '.' || b == '$'
}

// plan9SymPrefixLen checks for Plan 9 middle-dot '·' (\xc2\xb7) or division slash '∕' (\xe2\x88\x95).
func plan9SymPrefixLen(s string) int {
	if strings.HasPrefix(s, "·") {
		return len("·")
	}
	if strings.HasPrefix(s, "∕") {
		return len("∕")
	}
	return 0
}

func scanAsmNumberEnd(text string, start int) int {
	n := len(text)
	j := start
	if j < n && (text[j] == '+' || text[j] == '-') {
		j++
	}
	if j >= n || text[j] < '0' || text[j] > '9' {
		return start
	}
	isHex := text[j] == '0' && j+1 < n && (text[j+1] == 'x' || text[j+1] == 'X')
	isPlan9Dollar := start > 0 && text[start-1] == '$'
	if isHex {
		j += 2
	} else if text[j] == '0' && j+1 < n && (text[j+1] == 'b' || text[j+1] == 'B' || text[j+1] == 'o' || text[j+1] == 'O') {
		j += 2
	}
	for j < n {
		b := text[j]
		if (b >= '0' && b <= '9') || b == '_' || b == '.' {
			j++
			continue
		}
		if isHex && ((b >= 'a' && b <= 'f') || (b >= 'A' && b <= 'F') || b == 'p' || b == 'P') {
			j++
			continue
		}
		if !isHex && (b == 'e' || b == 'E') {
			j++
			continue
		}
		prev := text[j-1]
		isExp := (!isHex && (prev == 'e' || prev == 'E')) || (isHex && (prev == 'p' || prev == 'P'))
		if (b == '+' || b == '-') && j+1 < n && text[j+1] >= '0' && text[j+1] <= '9' && (isExp || isPlan9Dollar) {
			j++
			continue
		}
		break
	}
	return j
}

// highlightAsmLine lexes Go / Plan 9 (.s), GNU GAS (.s / .S), ARM64, and NASM (.asm / .nasm)
// assembly without Chroma regex overhead or false Error tokens.
func highlightAsmLine(text string, pal Palette) []Span {
	spans, _ := highlightAsmLineState(text, pal, StateNormal)
	return spans
}

func nextAsmLexState(text string, in LexState) LexState {
	n := len(text)
	i := 0
	if in == stateBlockComment {
		idx := strings.Index(text, "*/")
		if idx < 0 {
			return stateBlockComment
		}
		i = idx + 2
	}
	for i < n && (text[i] == ' ' || text[i] == '\t') {
		i++
	}
	if i >= n {
		return StateNormal
	}
	if in == StateNormal && text[i] == '#' {
		j := i + 1
		for j < n && (text[j] == ' ' || text[j] == '\t') {
			j++
		}
		dirStart := j
		for j < n && isFastIdentPart(text[j]) {
			j++
		}
		dir := text[dirStart:j]
		if !asmPreprocDirs[dir] {
			return StateNormal
		}
		i = j
		if dir == "include" {
			for i < n && (text[i] == ' ' || text[i] == '\t') {
				i++
			}
			if i < n && (text[i] == '<' || text[i] == '"') {
				closeCh := byte('>')
				if text[i] == '"' {
					closeCh = '"'
				}
				k := i + 1
				for k < n && text[k] != closeCh {
					k++
				}
				if k < n {
					k++
				}
				i = k
			}
		}
	}
	for i < n {
		ch := text[i]
		if ch == ';' || (ch == '/' && i+1 < n && text[i+1] == '/') {
			return StateNormal
		}
		if ch == '#' && scanAsmNumberEnd(text, i+1) == i+1 && (i+1 >= n || text[i+1] != ':') {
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
		i++
	}
	return StateNormal
}

func highlightAsmLineState(text string, pal Palette, in LexState) ([]Span, LexState) {
	n := len(text)
	if n == 0 {
		return nil, in
	}
	var spans []Span
	i := 0
	out := StateNormal
	if in == stateBlockComment {
		var open bool
		spans, i, open = consumeBlockCommentPrefix(text, pal)
		if open {
			return spans, stateBlockComment
		}
	}
	for i < n && (text[i] == ' ' || text[i] == '\t') {
		i++
	}
	if i >= n {
		return spans, out
	}

	// Leading '#' is either a C preprocessor directive (#define, #include, ...) or a GAS line comment.
	if in == StateNormal && text[i] == '#' {
		j := i + 1
		for j < n && (text[j] == ' ' || text[j] == '\t') {
			j++
		}
		dirStart := j
		for j < n && isFastIdentPart(text[j]) {
			j++
		}
		dir := text[dirStart:j]
		if !asmPreprocDirs[dir] {
			return appendSpan(nil, n, Span{Start: i, End: n, FG: pal.Comment, Italic: pal.commentItalic()}), StateNormal
		}
		spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Accent})
		i = j
		switch dir {
		case "include":
			for i < n && (text[i] == ' ' || text[i] == '\t') {
				i++
			}
			if i < n && (text[i] == '<' || text[i] == '"') {
				closeCh := byte('>')
				if text[i] == '"' {
					closeCh = '"'
				}
				k := i + 1
				for k < n && text[k] != closeCh {
					k++
				}
				if k < n {
					k++
				}
				spans = appendSpan(spans, n, Span{Start: i, End: k, FG: pal.String})
				i = k
			}
		case "define", "undef", "ifdef", "ifndef":
			for i < n && (text[i] == ' ' || text[i] == '\t') {
				i++
			}
			if i < n && isFastIdentStart(text[i]) {
				k := i + 1
				for k < n && isFastIdentPart(text[k]) {
					k++
				}
				spans = appendSpan(spans, n, Span{Start: i, End: k, FG: pal.Func, Bold: true})
				i = k
			}
		}
	}

	expectMnemonic := len(spans) == 0
	afterTextDir := false

	for i < n {
		ch := text[i]
		if ch == ' ' || ch == '\t' {
			i++
			continue
		}
		// Comments: //..., /*...*/, or ;...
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
				out = stateBlockComment
			}
			spans = appendSpan(spans, n, Span{Start: i, End: end, FG: pal.Comment, Italic: pal.commentItalic()})
			i = end
			continue
		}
		// AVX-512 opmask / broadcast decorator {k1}{z}, {1to16}, {rn-sae}.
		if ch == '{' && i+2 < n {
			j := i + 1
			for j < n && text[j] != '}' && (isAsmIdentByte(text[j]) || text[j] == '-') {
				j++
			}
			if j < n && text[j] == '}' && j > i+1 {
				spans = appendSpan(spans, n, Span{Start: i, End: j + 1, FG: pal.Accent})
				i = j + 1
				continue
			}
		}
		if ch == ';' {
			spans = appendSpan(spans, n, Span{Start: i, End: n, FG: pal.Comment, Italic: pal.commentItalic()})
			break
		}
		// Macro line continuation backslash.
		if ch == '\\' {
			spans = appendSpan(spans, n, Span{Start: i, End: i + 1, FG: pal.Muted})
			i++
			continue
		}
		// String / char literal.
		if ch == '"' || ch == '\'' {
			quote := ch
			j := i + 1
			for j < n {
				if text[j] == '\\' && j+1 < n {
					j += 2
					continue
				}
				if text[j] == quote {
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

		// Plan 9 TEXT symbol name (e.g. "·gateAVX2" or "pkg·fn") immediately following TEXT.
		if afterTextDir {
			afterTextDir = false
			j := i
			for j < n {
				if plen := plan9SymPrefixLen(text[j:]); plen > 0 {
					j += plen
					continue
				}
				if isAsmIdentByte(text[j]) {
					j++
					continue
				}
				break
			}
			if j > i {
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Func, Bold: true})
				i = j
				continue
			}
		}

		// Plan 9 / AT&T '$...' immediate, ARM64 '#...' immediate, or GAS trailing '# comment'.
		if ch == '$' || ch == '#' {
			end := scanAsmNumberEnd(text, i+1)
			if end > i+1 {
				spans = appendSpan(spans, n, Span{Start: i, End: end, FG: pal.Accent})
				i = end
				expectMnemonic = false
				continue
			}
			if ch == '$' {
				// Symbolic address constant like $sym<>(SB): color '$' accent.
				spans = appendSpan(spans, n, Span{Start: i, End: i + 1, FG: pal.Accent})
				i++
				expectMnemonic = false
				continue
			}
			if i+1 >= n || text[i+1] != ':' {
				spans = appendSpan(spans, n, Span{Start: i, End: n, FG: pal.Comment, Italic: pal.commentItalic()})
				break
			}
		}

		// AT&T '%reg' register operand.
		if ch == '%' && i+1 < n && isAsmIdentByte(text[i+1]) {
			j := i + 1
			for j < n && isAsmIdentByte(text[j]) {
				j++
			}
			if isAsmRegister(text[i:j]) {
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Type})
			} else {
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Accent})
			}
			i = j
			expectMnemonic = false
			continue
		}

		// GAS numeric local label (1: movq %rax, %rbx), signed offset (+0(SB), -16(SP)), or numeric literal.
		if (ch >= '0' && ch <= '9') || ((ch == '+' || ch == '-') && i+1 < n && text[i+1] >= '0' && text[i+1] <= '9') {
			if expectMnemonic && ch >= '0' && ch <= '9' {
				k := i + 1
				for k < n && text[k] >= '0' && text[k] <= '9' {
					k++
				}
				if k < n && text[k] == ':' {
					spans = appendSpan(spans, n, Span{Start: i, End: k + 1, FG: pal.Func, Bold: true})
					i = k + 1
					continue
				}
			}
			end := scanAsmNumberEnd(text, i)
			if end > i {
				spans = appendSpan(spans, n, Span{Start: i, End: end, FG: pal.Accent})
				i = end
				expectMnemonic = false
				continue
			}
		}

		// Assembler dot-directive or local label (.globl, .p2align, .Lloop:).
		if ch == '.' && i+1 < n && isAsmIdentByte(text[i+1]) {
			j := i + 1
			for j < n && isAsmIdentByte(text[j]) {
				j++
			}
			if j < n && text[j] == ':' {
				spans = appendSpan(spans, n, Span{Start: i, End: j + 1, FG: pal.Func, Bold: true})
				i = j + 1
				continue
			}
			if expectMnemonic {
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Keyword})
				expectMnemonic = false
			}
			i = j
			continue
		}

		// Identifier: label, directive, mnemonic, register, flag, or symbol.
		if (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || ch == '_' || plan9SymPrefixLen(text[i:]) > 0 {
			j := i
			for j < n {
				if plen := plan9SymPrefixLen(text[j:]); plen > 0 {
					j += plen
					continue
				}
				if isAsmIdentByte(text[j]) {
					j++
					continue
				}
				break
			}
			tok := text[i:j]
			if j < n && text[j] == ':' {
				spans = appendSpan(spans, n, Span{Start: i, End: j + 1, FG: pal.Func, Bold: true})
				i = j + 1
				continue
			}
			if expectMnemonic {
				expectMnemonic = false
				var lowBuf [16]byte
				low := lowerASCIIBytes(tok, lowBuf[:])
				switch {
				case tok == "TEXT":
					spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Keyword, Bold: true})
					afterTextDir = true
				case tok == "DATA" || tok == "GLOBL":
					// Match GitHub's clean Plan 9 DATA/GLOBL rendering (plain code FG, no clutter).
				case asmPrefixes[string(low)]:
					spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Keyword})
					expectMnemonic = true
				case asmDirectives[string(low)]:
					spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Keyword})
				default:
					spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Keyword})
				}
				i = j
				continue
			}
			if asmFlags[tok] || isAsmRegister(tok) {
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Type})
			} else {
				var lowBuf [16]byte
				if asmShiftModifiers[string(lowerASCIIBytes(tok, lowBuf[:]))] {
					spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Accent})
				}
			}
			i = j
			continue
		}

		i++
	}
	return spans, out
}
