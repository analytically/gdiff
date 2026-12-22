package diff

import (
	"unicode"
	"unicode/utf8"

	"github.com/analytically/gdiff/core/changeset"
)

const (
	maxWordDiffBytes  = 4096
	maxWordDiffTokens = 192
)

type token struct {
	start int
	end   int
	text  string
}

// ComputeWordDiff returns byte spans inside oldText and newText that differ.
// Designed for viewport-only use; skips pathological/minified lines safely.
func ComputeWordDiff(oldText, newText string) (oldSpans, newSpans []changeset.Span) {
	return computeWordDiff(oldText, newText, false)
}

// ComputeWordDiffProse is like ComputeWordDiff but keeps full-line highlights
// for heavily rewritten prose/markdown lines instead of suppressing them.
func ComputeWordDiffProse(oldText, newText string) (oldSpans, newSpans []changeset.Span) {
	return computeWordDiff(oldText, newText, true)
}

func computeWordDiff(oldText, newText string, isProse bool) (oldSpans, newSpans []changeset.Span) {
	if oldText == newText {
		return nil, nil
	}
	if len(oldText) > maxWordDiffBytes || len(newText) > maxWordDiffBytes {
		return nil, nil
	}
	if oldText == "" {
		if sp, ok := trimSpanSpaces(newText, changeset.Span{Start: 0, End: len(newText)}); ok {
			return nil, []changeset.Span{sp}
		}
		return nil, nil
	}
	if newText == "" {
		if sp, ok := trimSpanSpaces(oldText, changeset.Span{Start: 0, End: len(oldText)}); ok {
			return []changeset.Span{sp}, nil
		}
		return nil, nil
	}

	// Fast common prefix / suffix trim on UTF-8 rune boundaries.
	prefix := 0
	for prefix < len(oldText) && prefix < len(newText) {
		r1, s1 := utf8.DecodeRuneInString(oldText[prefix:])
		r2, s2 := utf8.DecodeRuneInString(newText[prefix:])
		if r1 != r2 || s1 != s2 || (r1 == utf8.RuneError && s1 == 1 && oldText[prefix] != newText[prefix]) {
			break
		}
		prefix += s1
	}

	oldEnd := len(oldText)
	newEnd := len(newText)
	for oldEnd > prefix && newEnd > prefix {
		r1, s1 := utf8.DecodeLastRuneInString(oldText[prefix:oldEnd])
		r2, s2 := utf8.DecodeLastRuneInString(newText[prefix:newEnd])
		if r1 != r2 || s1 != s2 || (r1 == utf8.RuneError && s1 == 1 && oldText[oldEnd-1] != newText[newEnd-1]) {
			break
		}
		oldEnd -= s1
		newEnd -= s2
	}

	// Snap trimmed boundaries outward to full word tokens (e.g. "25" vs "27" instead
	// of "2"+"5" vs "2"+"7") when the diff starts or ends inside a word.
	if startsInWord(oldText, prefix, oldEnd) || startsInWord(newText, prefix, newEnd) {
		for prefix > 0 {
			r, sz := utf8.DecodeLastRuneInString(oldText[:prefix])
			if !isWordRune(r) {
				break
			}
			prefix -= sz
		}
	}
	if endsInWord(oldText, prefix, oldEnd) || endsInWord(newText, prefix, newEnd) {
		for oldEnd < len(oldText) && newEnd < len(newText) {
			r1, s1 := utf8.DecodeRuneInString(oldText[oldEnd:])
			r2, s2 := utf8.DecodeRuneInString(newText[newEnd:])
			if !isWordRune(r1) || !isWordRune(r2) {
				break
			}
			oldEnd += s1
			newEnd += s2
		}
	}
	// Also snap out of split 2-char operators (e.g. "!=" vs "==" trimmed trailing "=").
	if splitsOperator(oldText, oldEnd) || splitsOperator(newText, newEnd) {
		if oldEnd < len(oldText) && newEnd < len(newText) && oldText[oldEnd] == newText[newEnd] {
			oldEnd++
			newEnd++
		}
	}

	oldMid := oldText[prefix:oldEnd]
	newMid := newText[prefix:newEnd]
	if oldMid == "" {
		if sp, ok := trimSpanSpaces(newText, changeset.Span{Start: prefix, End: newEnd}); ok {
			return nil, []changeset.Span{sp}
		}
		if len(newMid) > 0 && isAllSpace(newMid) {
			return nil, []changeset.Span{{Start: prefix, End: newEnd}}
		}
		return nil, nil
	}
	if newMid == "" {
		if sp, ok := trimSpanSpaces(oldText, changeset.Span{Start: prefix, End: oldEnd}); ok {
			return []changeset.Span{sp}, nil
		}
		if len(oldMid) > 0 && isAllSpace(oldMid) {
			return []changeset.Span{{Start: prefix, End: oldEnd}}, nil
		}
		return nil, nil
	}
	if isAllSpace(oldMid) && isAllSpace(newMid) {
		return []changeset.Span{{Start: prefix, End: oldEnd}}, []changeset.Span{{Start: prefix, End: newEnd}}
	}

	var stackOT [32]token
	var stackNT [32]token
	ot := tokenizeInto(oldMid, prefix, stackOT[:0])
	nt := tokenizeInto(newMid, prefix, stackNT[:0])
	if len(ot) > maxWordDiffTokens || len(nt) > maxWordDiffTokens {
		var os, ns []changeset.Span
		if sp, ok := trimSpanSpaces(oldText, changeset.Span{Start: prefix, End: oldEnd}); ok {
			os = []changeset.Span{sp}
		}
		if sp, ok := trimSpanSpaces(newText, changeset.Span{Start: prefix, End: newEnd}); ok {
			ns = []changeset.Span{sp}
		}
		return os, ns
	}

	// Standard bounded LCS over tokens (stack-backed fast path avoids heap allocs on typical lines).
	m, n := len(ot), len(nt)
	stride := n + 1
	need := (m + 1) * stride
	var stackDP [625]int
	var dp []int
	if need <= len(stackDP) {
		dp = stackDP[:need]
	} else {
		dp = make([]int, need)
	}
	for i := m - 1; i >= 0; i-- {
		row := i * stride
		nextRow := (i + 1) * stride
		oi := ot[i].text
		for j := n - 1; j >= 0; j-- {
			if oi == nt[j].text {
				dp[row+j] = dp[nextRow+j+1] + 1
			} else {
				a := dp[nextRow+j]
				b := dp[row+j+1]
				if a >= b {
					dp[row+j] = a
				} else {
					dp[row+j] = b
				}
			}
		}
	}

	var stackOld [32]bool
	var stackNew [32]bool
	var oldMatched, newMatched []bool
	if m <= len(stackOld) {
		oldMatched = stackOld[:m]
	} else {
		oldMatched = make([]bool, m)
	}
	if n <= len(stackNew) {
		newMatched = stackNew[:n]
	} else {
		newMatched = make([]bool, n)
	}
	i, j := 0, 0
	for i < m && j < n {
		if ot[i].text == nt[j].text {
			oldMatched[i] = true
			newMatched[j] = true
			i++
			j++
		} else if dp[(i+1)*stride+j] >= dp[i*stride+(j+1)] {
			i++
		} else {
			j++
		}
	}

	oldSpans = unmatchedSpans(oldMid, prefix, ot, oldMatched)
	newSpans = unmatchedSpans(newMid, prefix, nt, newMatched)
	// Suppress noisy full-line red/green blocks when two paired lines are mostly
	// unrelated (e.g. rewritten blocks in split diff). Keep pills whenever the
	// lines share a meaningful prefix/suffix anchor (>= 12 non-space bytes) or
	// at least 25% matching content.
	if !isProse && tooDissimilar(oldText, newText, prefix, oldEnd, oldSpans, newSpans) {
		return nil, nil
	}
	return oldSpans, newSpans
}

func countNonSpace(s string) int {
	n := 0
	for i := 0; i < len(s); {
		r, sz := utf8.DecodeRuneInString(s[i:])
		if !unicode.IsSpace(r) {
			n += sz
		}
		i += sz
	}
	return n
}

func countSpansNonSpace(s string, spans []changeset.Span) int {
	n := 0
	for _, sp := range spans {
		if sp.Start >= 0 && sp.End <= len(s) && sp.End > sp.Start {
			n += countNonSpace(s[sp.Start:sp.End])
		}
	}
	return n
}

func tooDissimilar(oldText, newText string, prefix, oldEnd int, oldSpans, newSpans []changeset.Span) bool {
	if len(oldSpans) == 0 && len(newSpans) == 0 {
		return false
	}
	// If the two lines share a non-trivial exact prefix or suffix (e.g. an edited
	// sentence or register comment like "//   Y8  = old" -> "//   Y8  = new"),
	// they are clearly related.
	sharedAnchor := countNonSpace(oldText[:prefix]) + countNonSpace(oldText[oldEnd:])
	if sharedAnchor >= 4 {
		return false
	}
	oldTotal := countNonSpace(oldText)
	newTotal := countNonSpace(newText)
	if oldTotal > 0 && countSpansNonSpace(oldText, oldSpans)*4 > oldTotal*3 {
		return true
	}
	if newTotal > 0 && countSpansNonSpace(newText, newSpans)*4 > newTotal*3 {
		return true
	}
	return false
}

func isAllSpace(s string) bool {
	for _, r := range s {
		if !unicode.IsSpace(r) {
			return false
		}
	}
	return true
}

func tokenizeInto(s string, baseOffset int, tokens []token) []token {
	i := 0
	for i < len(s) {
		r, size := utf8.DecodeRuneInString(s[i:])
		start := i
		switch {
		case unicode.IsSpace(r):
			i += size
			for i < len(s) {
				nr, ns := utf8.DecodeRuneInString(s[i:])
				if !unicode.IsSpace(nr) {
					break
				}
				i += ns
			}
		case isWordRune(r):
			i += size
			for i < len(s) {
				nr, ns := utf8.DecodeRuneInString(s[i:])
				if !isWordRune(nr) {
					break
				}
				i += ns
			}
		default:
			if opLen := operatorLen(s[i:]); opLen > 0 {
				i += opLen
			} else {
				i += size
			}
		}
		tokens = append(tokens, token{
			start: baseOffset + start,
			end:   baseOffset + i,
			text:  s[start:i],
		})
	}
	return tokens
}

// operatorLen keeps common 2-char operators atomic so LCS never partially
// matches the '=' inside '!=' against the first '=' of '=='.
func operatorLen(s string) int {
	if len(s) < 2 {
		return 0
	}
	switch s[:2] {
	case "==", "!=", "<=", ">=", ":=", "&&", "||", "<<", ">>",
		"++", "--", "+=", "-=", "*=", "/=", "%=", "&=", "|=", "^=",
		"<-", "->", "=>":
		return 2
	}
	return 0
}

func splitsOperator(s string, pos int) bool {
	if pos <= 0 || pos >= len(s) {
		return false
	}
	return operatorLen(s[pos-1:]) == 2
}

func isWordRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_'
}

func startsInWord(s string, prefix, end int) bool {
	if prefix <= 0 || prefix >= end || prefix >= len(s) {
		return false
	}
	prev, _ := utf8.DecodeLastRuneInString(s[:prefix])
	cur, _ := utf8.DecodeRuneInString(s[prefix:])
	return isWordRune(prev) && isWordRune(cur)
}

func endsInWord(s string, prefix, end int) bool {
	if end <= prefix || end >= len(s) || end <= 0 {
		return false
	}
	prev, _ := utf8.DecodeLastRuneInString(s[prefix:end])
	cur, _ := utf8.DecodeRuneInString(s[end:])
	return isWordRune(prev) && isWordRune(cur)
}

func trimSpanSpaces(s string, sp changeset.Span) (changeset.Span, bool) {
	for sp.Start < sp.End {
		r, sz := utf8.DecodeRuneInString(s[sp.Start:sp.End])
		if !unicode.IsSpace(r) {
			break
		}
		sp.Start += sz
	}
	for sp.End > sp.Start {
		r, sz := utf8.DecodeLastRuneInString(s[sp.Start:sp.End])
		if !unicode.IsSpace(r) {
			break
		}
		sp.End -= sz
	}
	return sp, sp.End > sp.Start
}

func unmatchedSpans(mid string, baseOffset int, tokens []token, matched []bool) []changeset.Span {
	var spans []changeset.Span
	for i, tok := range tokens {
		if matched[i] {
			continue
		}
		if len(spans) > 0 && spans[len(spans)-1].End == tok.start {
			spans[len(spans)-1].End = tok.end
		} else {
			if spans == nil {
				spans = make([]changeset.Span, 0, 4)
			}
			spans = append(spans, changeset.Span{Start: tok.start, End: tok.end})
		}
	}
	// Drop spans that contain only whitespace (e.g. gofmt struct alignment padding)
	// and trim leading/trailing whitespace from each span so boundary spaces (·)
	// never get highlighted inside a word-diff pill.
	// Then coalesce adjacent non-whitespace spans separated only by spaces or a
	// single list separator (',', ';', ':', '/') so changed phrases stay continuous.
	out := spans[:0]
	for _, sp := range spans {
		local := changeset.Span{Start: sp.Start - baseOffset, End: sp.End - baseOffset}
		trimmed, ok := trimSpanSpaces(mid, local)
		if !ok {
			// Keep multi-char pure-whitespace runs (e.g. gofmt alignment padding)
			// even when the line also changes a code token, matching GitHub.
			if sp.End-sp.Start >= 2 && isAllSpace(mid[local.Start:local.End]) {
				out = append(out, sp)
			}
			continue
		}
		sp = changeset.Span{Start: trimmed.Start + baseOffset, End: trimmed.End + baseOffset}
		if len(out) > 0 && isBridgeableGap(mid[out[len(out)-1].End-baseOffset:sp.Start-baseOffset]) {
			out[len(out)-1].End = sp.End
		} else {
			out = append(out, sp)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func isBridgeableGap(s string) bool {
	seps := 0
	for i := 0; i < len(s); i++ {
		b := s[i]
		if b == ' ' || b == '\t' {
			continue
		}
		if b == ',' || b == ';' || b == ':' || b == '/' || b == '$' {
			seps++
			if seps > 1 {
				return false
			}
			continue
		}
		return false
	}
	return true
}
