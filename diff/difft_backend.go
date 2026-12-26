package diff

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/analytically/gdiff/core/changeset"
)

const difftCacheMax = 128

// DifftOptions configures optional difft CLI flags.
type DifftOptions struct {
	TabWidth       int
	IgnoreComments bool
}

type difftCacheKey struct {
	ext            string
	status         changeset.ChangeStatus
	tabWidth       int
	ignoreComments bool
	oldHash        [32]byte
	newHash        [32]byte
}

type difftCacheEntry struct {
	fd changeset.FileDiff
	ok bool
}

var (
	difftOnce sync.Once
	difftPath string

	difftCacheMu    sync.Mutex
	difftCache      = make(map[difftCacheKey]difftCacheEntry, 32)
	difftCacheOrder []difftCacheKey
)

func difftCacheGet(k difftCacheKey) (changeset.FileDiff, bool, bool) {
	difftCacheMu.Lock()
	defer difftCacheMu.Unlock()
	ent, hit := difftCache[k]
	if !hit {
		return changeset.FileDiff{}, false, false
	}
	// Move to back (MRU).
	for i := len(difftCacheOrder) - 1; i >= 0; i-- {
		if difftCacheOrder[i] == k {
			copy(difftCacheOrder[i:], difftCacheOrder[i+1:])
			difftCacheOrder[len(difftCacheOrder)-1] = k
			break
		}
	}
	return cloneFileDiff(ent.fd), ent.ok, true
}

func difftCachePut(k difftCacheKey, fd changeset.FileDiff, ok bool) {
	difftCacheMu.Lock()
	defer difftCacheMu.Unlock()
	if _, exists := difftCache[k]; exists {
		difftCache[k] = difftCacheEntry{fd: cloneFileDiff(fd), ok: ok}
		return
	}
	if len(difftCacheOrder) >= difftCacheMax {
		oldest := difftCacheOrder[0]
		difftCacheOrder = difftCacheOrder[1:]
		delete(difftCache, oldest)
	}
	difftCache[k] = difftCacheEntry{fd: cloneFileDiff(fd), ok: ok}
	difftCacheOrder = append(difftCacheOrder, k)
}

func cloneFileDiff(fd changeset.FileDiff) changeset.FileDiff {
	out := fd
	if len(fd.Hunks) == 0 {
		return out
	}
	out.Hunks = make([]changeset.Hunk, len(fd.Hunks))
	for i, hk := range fd.Hunks {
		ch := hk
		if len(hk.Lines) > 0 {
			ch.Lines = make([]changeset.DiffLine, len(hk.Lines))
			for j, ln := range hk.Lines {
				cl := ln
				if len(ln.ASTSpans) > 0 {
					cl.ASTSpans = append([]changeset.Span(nil), ln.ASTSpans...)
				}
				ch.Lines[j] = cl
			}
		}
		if len(hk.SplitRows) > 0 {
			ch.SplitRows = make([]changeset.SplitRow, len(hk.SplitRows))
			for j, sr := range hk.SplitRows {
				csr := sr
				if len(sr.OldASTSpans) > 0 {
					csr.OldASTSpans = append([]changeset.Span(nil), sr.OldASTSpans...)
				}
				if len(sr.NewASTSpans) > 0 {
					csr.NewASTSpans = append([]changeset.Span(nil), sr.NewASTSpans...)
				}
				ch.SplitRows[j] = csr
			}
		}
		out.Hunks[i] = ch
	}
	return out
}

// HasDifft reports whether `difft` (difftastic) is available on PATH or bundled alongside gdiff.
func HasDifft() bool {
	difftOnce.Do(func() {
		if p, ok := FindDifft(); ok {
			difftPath = p
		}
	})
	return difftPath != ""
}

func isDifftLanguageExt(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".c", ".h", ".cc", ".cpp", ".cxx", ".hh", ".hpp", ".hxx",
		".cu", ".cuh", ".cl", ".metal",
		".rs", ".py", ".pyi", ".js", ".jsx", ".mjs", ".cjs", ".ts", ".tsx",
		".nix", ".sh", ".bash", ".zsh", ".toml", ".yaml", ".yml":
		return true
	default:
		return false
	}
}

func difftLanguageName(ext string) string {
	switch ext {
	case ".c", ".h", ".cl":
		return "C"
	case ".cc", ".cpp", ".cxx", ".hh", ".hpp", ".hxx", ".cu", ".cuh", ".metal":
		return "C++"
	case ".rs":
		return "Rust"
	case ".py", ".pyi":
		return "Python"
	case ".js", ".mjs", ".cjs":
		return "JavaScript"
	case ".jsx":
		return "JavaScript JSX"
	case ".ts":
		return "TypeScript"
	case ".tsx":
		return "TypeScript TSX"
	case ".nix":
		return "Nix"
	case ".sh", ".bash", ".zsh":
		return "Bash"
	case ".toml":
		return "TOML"
	case ".yaml", ".yml":
		return "YAML"
	default:
		return ""
	}
}

func difftOverrideForPath(path string) string {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".cl":
		return "*.cl:C"
	case ".metal":
		return "*.metal:C++"
	case ".cuh":
		return "*.cuh:C++"
	default:
		return ""
	}
}

type difftReport struct {
	Language     string        `json:"language"`
	Status       string        `json:"status"`
	AlignedLines [][]*int      `json:"aligned_lines"`
	Chunks       [][]difftLine `json:"chunks"`
}

type difftLine struct {
	LHS *difftSide `json:"lhs"`
	RHS *difftSide `json:"rhs"`
}

type difftSide struct {
	LineNumber int           `json:"line_number"`
	Changes    []difftChange `json:"changes"`
}

type difftChange struct {
	Start     int    `json:"start"`
	End       int    `json:"end"`
	Highlight string `json:"highlight"`
}

const difftContextLines = 2

// BuildDifftStructuralDiff invokes the installed `difft` CLI in JSON mode and
// converts its tree-sitter AST diff into a changeset.FileDiff. Returns (zero, false)
// when difft is unavailable, times out, fails, or falls back to plain Text mode.
func BuildDifftStructuralDiff(ctx context.Context, entry changeset.FileEntry, oldSrc, newSrc []byte) (changeset.FileDiff, bool) {
	return BuildDifftStructuralDiffWithOptions(ctx, entry, oldSrc, newSrc, DifftOptions{})
}

// BuildDifftStructuralDiffWithOptions invokes `difft` in JSON mode with optional
// CLI flags (such as --tab-width) and converts its tree-sitter AST diff into a FileDiff.
func BuildDifftStructuralDiffWithOptions(ctx context.Context, entry changeset.FileEntry, oldSrc, newSrc []byte, dopts DifftOptions) (changeset.FileDiff, bool) {
	if !HasDifft() || !isDifftLanguageExt(entry.Path) {
		return changeset.FileDiff{}, false
	}
	if entry.Status == changeset.StatusAdded || entry.Status == changeset.StatusDeleted || entry.Status == changeset.StatusUntracked {
		return changeset.FileDiff{}, false
	}
	if len(oldSrc) > 1<<20 || len(newSrc) > 1<<20 {
		return changeset.FileDiff{}, false
	}
	// Exact-equal fast path avoids spawning difft altogether.
	if bytes.Equal(oldSrc, newSrc) {
		return changeset.FileDiff{Entry: entry, Loaded: true}, true
	}

	ext := strings.ToLower(filepath.Ext(entry.Path))
	ck := difftCacheKey{
		ext:            ext,
		status:         entry.Status,
		tabWidth:       dopts.TabWidth,
		ignoreComments: dopts.IgnoreComments,
		oldHash:        sha256.Sum256(oldSrc),
		newHash:        sha256.Sum256(newSrc),
	}
	if cached, ok, hit := difftCacheGet(ck); hit {
		cached.Entry.Path = entry.Path
		cached.Entry.OldPath = entry.OldPath
		cached.Entry.Index = entry.Index
		return cached, ok
	}

	if ctx == nil {
		ctx = context.Background()
	}
	tctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	// Scope large C-family/OpenCL files to the enclosing top-level changed block so
	// difft skips parsing thousands of unchanged lines (3x+ faster on large kernels).
	runOld, runNew, lineOffset := scopeCFamilyDiff(oldSrc, newSrc, ext)
	isCL := ext == ".cl"
	tmpOld, tmpNew := runOld, runNew
	if isCL {
		// Mask OpenCL-only address-space/kernel qualifiers with spaces so
		// tree-sitter's C grammar parses full .cl kernels cleanly while
		// preserving 100% of byte offsets and line numbers. Output lines are
		// always reconstructed from the original unsanitized oldSrc/newSrc.
		tmpOld = maskOpenCLQualifiers(runOld)
		tmpNew = maskOpenCLQualifiers(runNew)
	}

	baseArgs := []string{"--display=json", "--color=never", "--syntax-highlight=off"}
	if dopts.IgnoreComments {
		baseArgs = append(baseArgs, "--ignore-comments")
	}
	if dopts.TabWidth > 0 {
		baseArgs = append(baseArgs, "--tab-width="+strconv.Itoa(dopts.TabWidth))
	}
	if !bytes.ContainsRune(oldSrc, '\r') && !bytes.ContainsRune(newSrc, '\r') {
		baseArgs = append(baseArgs, "--strip-cr=off")
	}

	langName := difftLanguageName(ext)
	rawJSON, ranMemfd := runDifftMemfd(tctx, difftPath, langName, baseArgs, tmpOld, tmpNew)
	var dir string
	if !ranMemfd {
		var err error
		dir, err = os.MkdirTemp("", "gdiff-difft-*")
		if err != nil {
			return changeset.FileDiff{}, false
		}
		defer func() { _ = os.RemoveAll(dir) }()

		oldFile := filepath.Join(dir, "old"+ext)
		newFile := filepath.Join(dir, "new"+ext)
		if err := os.WriteFile(oldFile, tmpOld, 0o600); err != nil {
			return changeset.FileDiff{}, false
		}
		if err := os.WriteFile(newFile, tmpNew, 0o600); err != nil {
			return changeset.FileDiff{}, false
		}
		args := append([]string(nil), baseArgs...)
		if ov := difftOverrideForPath(entry.Path); ov != "" {
			args = append(args, "--override="+ov)
		}
		args = append(args, "--", oldFile, newFile)
		cmd := exec.CommandContext(tctx, difftPath, args...)
		cmd.Env = append(os.Environ(), "DFT_UNSTABLE=yes", "DFT_PARSE_ERROR_LIMIT=5000")
		var stdout bytes.Buffer
		cmd.Stdout = &stdout
		if err := cmd.Run(); err != nil {
			return changeset.FileDiff{}, false
		}
		rawJSON = stdout.Bytes()
	}

	fd, ok := parseDifftJSONWithOffset(entry, oldSrc, newSrc, rawJSON, lineOffset)
	// Fallback to full file if a sliced invocation failed to parse cleanly.
	if !ok && lineOffset > 0 {
		return buildDifftFull(tctx, dir, entry, ext, isCL, langName, baseArgs, ck, oldSrc, newSrc)
	}
	difftCachePut(ck, fd, ok)
	return fd, ok
}

func buildDifftFull(tctx context.Context, dir string, entry changeset.FileEntry, ext string, isCL bool, langName string, baseArgs []string, ck difftCacheKey, oldSrc, newSrc []byte) (changeset.FileDiff, bool) {
	tmpOld, tmpNew := oldSrc, newSrc
	if isCL {
		tmpOld = maskOpenCLQualifiers(oldSrc)
		tmpNew = maskOpenCLQualifiers(newSrc)
	}
	rawJSON, okMem := runDifftMemfd(tctx, difftPath, langName, baseArgs, tmpOld, tmpNew)
	if !okMem {
		if dir == "" {
			var err error
			dir, err = os.MkdirTemp("", "gdiff-difft-*")
			if err != nil {
				return changeset.FileDiff{}, false
			}
			defer func() { _ = os.RemoveAll(dir) }()
		}
		oldFile := filepath.Join(dir, "old-full"+ext)
		newFile := filepath.Join(dir, "new-full"+ext)
		if err := os.WriteFile(oldFile, tmpOld, 0o600); err != nil {
			return changeset.FileDiff{}, false
		}
		if err := os.WriteFile(newFile, tmpNew, 0o600); err != nil {
			return changeset.FileDiff{}, false
		}
		args := append([]string(nil), baseArgs...)
		if ov := difftOverrideForPath(entry.Path); ov != "" {
			args = append(args, "--override="+ov)
		}
		args = append(args, "--", oldFile, newFile)
		cmd := exec.CommandContext(tctx, difftPath, args...)
		cmd.Env = append(os.Environ(), "DFT_UNSTABLE=yes", "DFT_PARSE_ERROR_LIMIT=5000")
		var stdout bytes.Buffer
		cmd.Stdout = &stdout
		if err := cmd.Run(); err != nil {
			return changeset.FileDiff{}, false
		}
		rawJSON = stdout.Bytes()
	}
	fd, ok := parseDifftJSONWithOffset(entry, oldSrc, newSrc, rawJSON, 0)
	difftCachePut(ck, fd, ok)
	return fd, ok
}

func isCFamilyExt(ext string) bool {
	switch ext {
	case ".c", ".h", ".cc", ".cpp", ".cxx", ".hh", ".hpp", ".hxx", ".cu", ".cuh", ".cl", ".metal":
		return true
	}
	return false
}

// scopeCFamilyDiff trims unchanged top-level prefix/suffix declarations from large
// C-family/OpenCL files so difft only parses the changed top-level block(s),
// returning the byte slices and 0-based starting line offset.
func scopeCFamilyDiff(oldSrc, newSrc []byte, ext string) ([]byte, []byte, int) {
	if !isCFamilyExt(ext) || len(oldSrc) < 16*1024 || len(newSrc) < 16*1024 {
		return oldSrc, newSrc, 0
	}
	oldL := bytes.SplitAfter(oldSrc, []byte("\n"))
	newL := bytes.SplitAfter(newSrc, []byte("\n"))
	if len(oldL) < 80 || len(newL) < 80 {
		return oldSrc, newSrc, 0
	}
	prefix := 0
	for prefix < len(oldL) && prefix < len(newL) && bytes.Equal(oldL[prefix], newL[prefix]) {
		prefix++
	}
	if prefix >= len(oldL) || prefix >= len(newL) {
		return oldSrc, newSrc, 0
	}
	oldEnd, newEnd := len(oldL), len(newL)
	for oldEnd > prefix && newEnd > prefix && bytes.Equal(oldL[oldEnd-1], newL[newEnd-1]) {
		oldEnd--
		newEnd--
	}
	// Expand backward to a top-level boundary line right after a col-0 '}' or blank-preceded col-0 decl.
	start := prefix
	for start > 0 {
		line := oldL[start]
		if len(line) > 0 && line[0] != ' ' && line[0] != '\t' && line[0] != '\n' && line[0] != '}' && line[0] != '/' && line[0] != '*' && line[0] != '#' {
			if start == 0 || len(bytes.TrimSpace(oldL[start-1])) == 0 || (len(oldL[start-1]) > 0 && oldL[start-1][0] == '}') {
				break
			}
		}
		start--
	}
	// Ensure we stop at a matching line before the diff.
	if start >= prefix {
		return oldSrc, newSrc, 0
	}
	// Expand forward to the closing col-0 '}' line (inclusive) on both sides.
	endO := oldEnd
	for endO < len(oldL) && (len(oldL[endO]) == 0 || oldL[endO][0] != '}') {
		endO++
	}
	if endO < len(oldL) {
		endO++
	}
	endN := newEnd
	for endN < len(newL) && (len(newL[endN]) == 0 || newL[endN][0] != '}') {
		endN++
	}
	if endN < len(newL) {
		endN++
	}
	// Only slice when it meaningfully shrinks the input (< 75% of original lines).
	if endO-start > (len(oldL)*3)/4 || endN-start > (len(newL)*3)/4 {
		return oldSrc, newSrc, 0
	}
	// Verify prefix/suffix still stay aligned around the slice and net brace depth is 0
	// so declarations inside unindented namespace / extern "C" blocks are not sliced bare.
	if start > 0 && !bytes.Equal(oldL[start], newL[start]) {
		return oldSrc, newSrc, 0
	}
	if netBraceDepth(oldL[:start]) != 0 {
		return oldSrc, newSrc, 0
	}
	return joinByteSlices(oldL[start:endO]), joinByteSlices(newL[start:endN]), start
}

func netBraceDepth(lines [][]byte) int {
	depth := 0
	inBlockComment := false
	for _, ln := range lines {
		n := len(ln)
		for i := 0; i < n; i++ {
			b := ln[i]
			if inBlockComment {
				if b == '*' && i+1 < n && ln[i+1] == '/' {
					inBlockComment = false
					i++
				}
				continue
			}
			if b == '/' && i+1 < n {
				if ln[i+1] == '/' {
					break
				}
				if ln[i+1] == '*' {
					inBlockComment = true
					i++
					continue
				}
			}
			if b == '"' || b == '\'' {
				quote := b
				i++
				for i < n {
					if ln[i] == '\\' {
						i += 2
						continue
					}
					if ln[i] == quote {
						break
					}
					i++
				}
				continue
			}
			if b == '{' {
				depth++
			} else if b == '}' && depth > 0 {
				depth--
			}
		}
	}
	return depth
}

func joinByteSlices(parts [][]byte) []byte {
	n := 0
	for _, p := range parts {
		n += len(p)
	}
	out := make([]byte, 0, n)
	for _, p := range parts {
		out = append(out, p...)
	}
	return out
}

var openCLMaskKeywords = map[string]bool{
	"kernel": true, "__kernel": true,
	"global": true, "__global": true,
	"local": true, "__local": true,
	"constant": true, "__constant": true,
	"private": true, "__private": true,
	"restrict": true, "__restrict__": true,
}

func maskOpenCLQualifiers(src []byte) []byte {
	out := make([]byte, len(src))
	copy(out, src)
	n := len(out)
	for i := 0; i < n; {
		b := out[i]
		// Skip line comments (// ... \n) so qualifiers in comments stay intact.
		if b == '/' && i+1 < n && out[i+1] == '/' {
			i += 2
			for i < n && out[i] != '\n' {
				i++
			}
			continue
		}
		// Skip block comments (/* ... */).
		if b == '/' && i+1 < n && out[i+1] == '*' {
			i += 2
			for i+1 < n && (out[i] != '*' || out[i+1] != '/') {
				i++
			}
			if i+1 < n {
				i += 2
			} else {
				i = n
			}
			continue
		}
		// Skip double-quoted string literals and single-quoted char literals.
		if b == '"' || b == '\'' {
			quote := b
			i++
			for i < n {
				if out[i] == '\\' && i+1 < n {
					i += 2
					continue
				}
				if out[i] == quote {
					i++
					break
				}
				i++
			}
			continue
		}
		if (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || b == '_' {
			j := i + 1
			for j < n {
				c := out[j]
				if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_' {
					j++
					continue
				}
				break
			}
			if openCLMaskKeywords[string(out[i:j])] {
				for k := i; k < j; k++ {
					out[k] = ' '
				}
			}
			i = j
			continue
		}
		i++
	}
	return out
}

func parseDifftJSON(entry changeset.FileEntry, oldSrc, newSrc, raw []byte) (changeset.FileDiff, bool) {
	return parseDifftJSONWithOffset(entry, oldSrc, newSrc, raw, 0)
}

func parseDifftJSONWithOffset(entry changeset.FileEntry, oldSrc, newSrc, raw []byte, lineOffset int) (changeset.FileDiff, bool) {
	if len(raw) == 0 {
		return changeset.FileDiff{}, false
	}
	var rep difftReport
	if err := json.Unmarshal(raw, &rep); err != nil {
		return changeset.FileDiff{}, false
	}
	if lineOffset > 0 {
		for i := range rep.AlignedLines {
			for j := range rep.AlignedLines[i] {
				if rep.AlignedLines[i][j] != nil {
					*rep.AlignedLines[i][j] += lineOffset
				}
			}
		}
		for i := range rep.Chunks {
			for j := range rep.Chunks[i] {
				if rep.Chunks[i][j].LHS != nil {
					rep.Chunks[i][j].LHS.LineNumber += lineOffset
				}
				if rep.Chunks[i][j].RHS != nil {
					rep.Chunks[i][j].RHS.LineNumber += lineOffset
				}
			}
		}
	}
	// If difftastic fell back to plain Text (e.g. severe parse errors), let gdiff use line diff.
	if strings.HasPrefix(strings.ToLower(rep.Language), "text") {
		return changeset.FileDiff{}, false
	}

	out := changeset.FileDiff{Entry: entry, Loaded: true}
	if rep.Status == "unchanged" || len(rep.Chunks) == 0 {
		out.Entry.Added = 0
		out.Entry.Deleted = 0
		return out, true
	}

	oldLines := splitSourceLines(oldSrc)
	newLines := splitSourceLines(newSrc)
	ext := strings.ToLower(filepath.Ext(entry.Path))
	isCL := ext == ".cl"

	// Map aligned lines so injected context lines carry exact old/new line numbers.
	oldToNew := make(map[int]int, len(rep.AlignedLines))
	newToOld := make(map[int]int, len(rep.AlignedLines))
	for _, pair := range rep.AlignedLines {
		if len(pair) == 2 && pair[0] != nil && pair[1] != nil {
			oldToNew[*pair[0]] = *pair[1]
			newToOld[*pair[1]] = *pair[0]
		}
	}

	// Split chunks with non-contiguous line jumps (e.g. 422 -> 426) so skipped
	// unchanged lines reappear with accurate context instead of vanishing.
	rep.Chunks = splitDisjointChunks(rep.Chunks)

	// Track per-chunk first/last changed lines so leading/trailing context never duplicates across chunks.
	type chunkBounds struct {
		firstOld, lastOld int
		firstNew, lastNew int
	}
	changedOld := make(map[int]struct{})
	changedNew := make(map[int]struct{})
	bounds := make([]chunkBounds, len(rep.Chunks))
	for ci, chunk := range rep.Chunks {
		b := chunkBounds{firstOld: -1, lastOld: -1, firstNew: -1, lastNew: -1}
		for _, dl := range chunk {
			if dl.LHS != nil {
				oi := dl.LHS.LineNumber
				changedOld[oi] = struct{}{}
				if b.firstOld < 0 || oi < b.firstOld {
					b.firstOld = oi
				}
				if oi > b.lastOld {
					b.lastOld = oi
				}
			}
			if dl.RHS != nil {
				ni := dl.RHS.LineNumber
				changedNew[ni] = struct{}{}
				if b.firstNew < 0 || ni < b.firstNew {
					b.firstNew = ni
				}
				if ni > b.lastNew {
					b.lastNew = ni
				}
			}
		}
		bounds[ci] = b
	}

	totalAdded, totalDeleted := 0, 0
	seenOld := make(map[int]struct{}, len(changedOld))
	seenNew := make(map[int]struct{}, len(changedNew))
	prevEndNew := -1
	for ci, chunk := range rep.Chunks {
		if len(chunk) == 0 {
			continue
		}
		var (
			delLines []changeset.DiffLine
			addLines []changeset.DiffLine
			minOld   = -1
			minNew   = -1
			oldCnt   = 0
			newCnt   = 0
			maxOld   = 0
			maxNew   = 0
		)
		for _, dl := range chunk {
			if dl.LHS != nil {
				oi := dl.LHS.LineNumber
				if oi >= 0 && oi < len(oldLines) {
					if _, dup := seenOld[oi]; !dup {
						seenOld[oi] = struct{}{}
						if minOld < 0 || oi < minOld {
							minOld = oi
						}
						if oi+1 > maxOld {
							maxOld = oi + 1
						}
						text := oldLines[oi]
						var spans []changeset.Span
						var suppressed bool
						if dl.RHS != nil {
							spans, suppressed = convertDifftChanges(dl.LHS.Changes, text, isCL)
						}
						delLines = append(delLines, changeset.DiffLine{
							Kind:          changeset.LineDelete,
							OldNum:        oi + 1,
							Text:          text,
							ASTSpans:      spans,
							ASTSuppressed: suppressed,
						})
						oldCnt++
						totalDeleted++
					}
				}
			}
			if dl.RHS != nil {
				ni := dl.RHS.LineNumber
				if ni >= 0 && ni < len(newLines) {
					if _, dup := seenNew[ni]; !dup {
						seenNew[ni] = struct{}{}
						if minNew < 0 || ni < minNew {
							minNew = ni
						}
						if ni+1 > maxNew {
							maxNew = ni + 1
						}
						text := newLines[ni]
						var spans []changeset.Span
						var suppressed bool
						if dl.LHS != nil {
							spans, suppressed = convertDifftChanges(dl.RHS.Changes, text, isCL)
						}
						addLines = append(addLines, changeset.DiffLine{
							Kind:          changeset.LineAdd,
							NewNum:        ni + 1,
							Text:          text,
							ASTSpans:      spans,
							ASTSuppressed: suppressed,
						})
						newCnt++
						totalAdded++
					}
				}
			}
		}
		if len(delLines) == 0 && len(addLines) == 0 {
			continue
		}

		sortDifftLineSlice(delLines, true)
		sortDifftLineSlice(addLines, false)
		// Build up to difftContextLines of aligned unchanged context above and below.
		// Handle pure-delete chunks by anchoring via oldLines/oldToNew when firstNew/lastNew == -1.
		var leadCtx, trailCtx []changeset.DiffLine
		if anchorNew := bounds[ci].firstNew; anchorNew >= 0 {
			startCtx := anchorNew - difftContextLines
			if startCtx < 0 {
				startCtx = 0
			}
			if prevEndNew >= 0 && startCtx <= prevEndNew {
				startCtx = prevEndNew + 1
			}
			hasExpectedOld := false
			expectedOld := 0
			if len(delLines) > 0 {
				hasExpectedOld = true
				expectedOld = delLines[0].OldNum - 2 // 0-based line immediately before first delete
			}
			for ni := anchorNew - 1; ni >= startCtx && ni < len(newLines); ni-- {
				oi, ok := newToOld[ni]
				if !ok || oi < 0 || oi >= len(oldLines) {
					break
				}
				if hasExpectedOld && oi != expectedOld {
					break
				}
				if _, ch := changedOld[oi]; ch {
					break
				}
				if _, ch := changedNew[ni]; ch {
					break
				}
				hasExpectedOld = true
				expectedOld = oi - 1
				leadCtx = append(leadCtx, changeset.DiffLine{
					Kind:   changeset.LineContext,
					OldNum: oi + 1,
					NewNum: ni + 1,
					Text:   newLines[ni],
				})
			}
			for l, r := 0, len(leadCtx)-1; l < r; l, r = l+1, r-1 {
				leadCtx[l], leadCtx[r] = leadCtx[r], leadCtx[l]
			}
		} else if firstOld := bounds[ci].firstOld; firstOld >= 0 {
			startOld := firstOld - difftContextLines
			if startOld < 0 {
				startOld = 0
			}
			expectedNew := -1
			for oi := firstOld - 1; oi >= startOld && oi < len(oldLines); oi-- {
				ni, ok := oldToNew[oi]
				if !ok || ni <= prevEndNew || ni < 0 || ni >= len(newLines) {
					break
				}
				if expectedNew >= 0 && ni != expectedNew {
					break
				}
				if _, ch := changedOld[oi]; ch {
					break
				}
				if _, ch := changedNew[ni]; ch {
					break
				}
				expectedNew = ni - 1
				leadCtx = append(leadCtx, changeset.DiffLine{
					Kind:   changeset.LineContext,
					OldNum: oi + 1,
					NewNum: ni + 1,
					Text:   oldLines[oi],
				})
			}
			for l, r := 0, len(leadCtx)-1; l < r; l, r = l+1, r-1 {
				leadCtx[l], leadCtx[r] = leadCtx[r], leadCtx[l]
			}
		}
		if endNew := bounds[ci].lastNew; endNew >= 0 {
			stopCtx := endNew + difftContextLines
			if stopCtx >= len(newLines) {
				stopCtx = len(newLines) - 1
			}
			// Never overlap into the next chunk's changed lines.
			for next := ci + 1; next < len(bounds); next++ {
				if bounds[next].firstNew >= 0 {
					if stopCtx >= bounds[next].firstNew {
						stopCtx = bounds[next].firstNew - 1
					}
					break
				}
			}
			expectedOld := -1
			if len(delLines) > 0 {
				expectedOld = delLines[len(delLines)-1].OldNum // 0-based line immediately after last delete
			} else if len(leadCtx) > 0 {
				expectedOld = leadCtx[len(leadCtx)-1].OldNum // 0-based line immediately after leadCtx
			}
			for ni := endNew + 1; ni <= stopCtx && ni < len(newLines); ni++ {
				oi, ok := newToOld[ni]
				if !ok || oi < 0 || oi >= len(oldLines) {
					break
				}
				if expectedOld >= 0 && oi != expectedOld {
					break
				}
				if _, ch := changedOld[oi]; ch {
					break
				}
				if _, ch := changedNew[ni]; ch {
					break
				}
				expectedOld = oi + 1
				trailCtx = append(trailCtx, changeset.DiffLine{
					Kind:   changeset.LineContext,
					OldNum: oi + 1,
					NewNum: ni + 1,
					Text:   newLines[ni],
				})
			}
			if len(trailCtx) > 0 {
				prevEndNew = trailCtx[len(trailCtx)-1].NewNum - 1
			} else if endNew > prevEndNew {
				prevEndNew = endNew
			}
		} else if lastOld := bounds[ci].lastOld; lastOld >= 0 {
			stopOld := lastOld + difftContextLines
			if stopOld >= len(oldLines) {
				stopOld = len(oldLines) - 1
			}
			for next := ci + 1; next < len(bounds); next++ {
				if bounds[next].firstOld >= 0 && stopOld >= bounds[next].firstOld {
					stopOld = bounds[next].firstOld - 1
					break
				}
			}
			expectedNew := -1
			if len(leadCtx) > 0 {
				expectedNew = leadCtx[len(leadCtx)-1].NewNum // 0-based line immediately after leadCtx
			}
			for oi := lastOld + 1; oi <= stopOld && oi < len(oldLines); oi++ {
				ni, ok := oldToNew[oi]
				if !ok || ni < 0 || ni >= len(newLines) {
					break
				}
				if expectedNew >= 0 && ni != expectedNew {
					break
				}
				if _, ch := changedOld[oi]; ch {
					break
				}
				if _, ch := changedNew[ni]; ch {
					break
				}
				expectedNew = ni + 1
				trailCtx = append(trailCtx, changeset.DiffLine{
					Kind:   changeset.LineContext,
					OldNum: oi + 1,
					NewNum: ni + 1,
					Text:   oldLines[oi],
				})
			}
			if len(trailCtx) > 0 {
				prevEndNew = trailCtx[len(trailCtx)-1].NewNum - 1
			}
		}

		lines := make([]changeset.DiffLine, 0, len(leadCtx)+len(delLines)+len(addLines)+len(trailCtx))
		lines = append(lines, leadCtx...)
		lines = append(lines, delLines...)
		lines = append(lines, addLines...)
		lines = append(lines, trailCtx...)

		// Compute display range including context lines.
		oldStart := 1
		if len(leadCtx) > 0 {
			oldStart = leadCtx[0].OldNum
		} else if minOld >= 0 {
			oldStart = minOld + 1
		} else if len(trailCtx) > 0 {
			oldStart = trailCtx[0].OldNum
		} else if maxOld > 0 {
			oldStart = maxOld
		}
		newStart := 1
		if len(leadCtx) > 0 {
			newStart = leadCtx[0].NewNum
		} else if minNew >= 0 {
			newStart = minNew + 1
		} else if len(trailCtx) > 0 {
			newStart = trailCtx[0].NewNum
		} else if maxNew > 0 {
			newStart = maxNew
		}
		ctxCnt := len(leadCtx) + len(trailCtx)
		oldCnt += ctxCnt
		newCnt += ctxCnt

		sym := ""
		if minNew >= 0 {
			sym = findEnclosingSymbol(newLines, minNew, ext)
		} else if minOld >= 0 {
			sym = findEnclosingSymbol(oldLines, minOld, ext)
		}
		// When sym is the enclosing declaration, a partial add/delete inside it is a modification,
		// NOT removal or creation of the entire kernel/function.
		verb := "~ modified"
		if sym == "" {
			switch {
			case len(addLines) > 0 && len(delLines) == 0:
				verb = "✦ added"
			case len(delLines) > 0 && len(addLines) == 0:
				verb = "✕ removed"
			}
		}
		hdr := "@@ " + formatRangeSummary(oldStart, oldCnt, newStart, newCnt) + " @@ " + verb
		if sym != "" {
			hdr += " " + sym
		}
		out.Hunks = append(out.Hunks, changeset.Hunk{
			Header:    hdr,
			OldStart:  oldStart,
			OldCount:  oldCnt,
			NewStart:  newStart,
			NewCount:  newCnt,
			Lines:     lines,
			SplitRows: BuildSplitRows(lines),
		})
	}
	out.Hunks = mergeAdjacentDifftHunks(out.Hunks)
	out.Entry.Added = totalAdded
	out.Entry.Deleted = totalDeleted
	return out, true
}

// mergeAdjacentDifftHunks merges consecutive hunks that share the same header
// symbol and whose line ranges touch with zero skipped lines in between.
func mergeAdjacentDifftHunks(hunks []changeset.Hunk) []changeset.Hunk {
	if len(hunks) <= 1 {
		return hunks
	}
	out := make([]changeset.Hunk, 0, len(hunks))
	out = append(out, hunks[0])
	for _, cur := range hunks[1:] {
		prev := &out[len(out)-1]
		prevEndOld := prev.OldStart + prev.OldCount
		prevEndNew := prev.NewStart + prev.NewCount
		sameSym := hunkHeaderSuffix(prev.Header) == hunkHeaderSuffix(cur.Header)
		if sameSym && cur.OldStart == prevEndOld && cur.NewStart == prevEndNew {
			merged := make([]changeset.DiffLine, 0, len(prev.Lines)+len(cur.Lines))
			merged = append(merged, prev.Lines...)
			merged = append(merged, cur.Lines...)
			prev.Lines = merged
			prev.OldCount += cur.OldCount
			prev.NewCount += cur.NewCount
			prev.SplitRows = BuildSplitRows(merged)
			if idx := strings.LastIndex(prev.Header, "@@"); idx >= 0 {
				suffix := strings.TrimSpace(prev.Header[idx+2:])
				prev.Header = "@@ " + formatRangeSummary(prev.OldStart, prev.OldCount, prev.NewStart, prev.NewCount) + " @@ " + suffix
			}
			continue
		}
		out = append(out, cur)
	}
	return out
}

func hunkHeaderSuffix(hdr string) string {
	if idx := strings.LastIndex(hdr, "@@"); idx >= 0 {
		return strings.TrimSpace(hdr[idx+2:])
	}
	return hdr
}

func sortDifftLineSlice(lines []changeset.DiffLine, byOld bool) {
	if len(lines) <= 1 {
		return
	}
	for i := 1; i < len(lines); i++ {
		cur := lines[i]
		curKey := cur.NewNum
		if byOld {
			curKey = cur.OldNum
		}
		j := i - 1
		for j >= 0 {
			prevKey := lines[j].NewNum
			if byOld {
				prevKey = lines[j].OldNum
			}
			if prevKey <= curKey {
				break
			}
			lines[j+1] = lines[j]
			j--
		}
		lines[j+1] = cur
	}
}

func splitDisjointChunks(chunks [][]difftLine) [][]difftLine {
	out := make([][]difftLine, 0, len(chunks))
	for _, ch := range chunks {
		if len(ch) <= 1 {
			out = append(out, ch)
			continue
		}
		start := 0
		lastLHS, lastRHS := -1, -1
		if ch[0].LHS != nil {
			lastLHS = ch[0].LHS.LineNumber
		}
		if ch[0].RHS != nil {
			lastRHS = ch[0].RHS.LineNumber
		}
		for i := 1; i < len(ch); i++ {
			cur := ch[i]
			split := false
			if cur.LHS != nil && lastLHS >= 0 {
				d := cur.LHS.LineNumber - lastLHS
				if d > 1 || d < -1 {
					split = true
				}
			}
			if cur.RHS != nil && lastRHS >= 0 {
				d := cur.RHS.LineNumber - lastRHS
				if d > 1 || d < -1 {
					split = true
				}
			}
			if split {
				out = append(out, ch[start:i])
				start = i
				lastLHS, lastRHS = -1, -1
			}
			if cur.LHS != nil {
				lastLHS = cur.LHS.LineNumber
			}
			if cur.RHS != nil {
				lastRHS = cur.RHS.LineNumber
			}
		}
		out = append(out, ch[start:])
	}
	return out
}

// convertDifftChanges maps difft's AST token change spans into clamped, coalesced
// byte spans on the original line text. For OpenCL (.cl), it also bridges gaps
// where a masked qualifier (local/global/kernel/...) sits between changed tokens.
// Full-line spans (>=90% of trimmed text) are dropped and flagged suppressed
// so syntax highlighting remains readable without falling back to ComputeWordDiff.
func convertDifftChanges(changes []difftChange, text string, isCL bool) ([]changeset.Span, bool) {
	if len(changes) == 0 || len(text) == 0 {
		return nil, false
	}
	n := len(text)
	spans := make([]changeset.Span, 0, len(changes))
	for _, ch := range changes {
		s, e := ch.Start, ch.End
		if s < 0 {
			s = 0
		}
		if e > n {
			e = n
		}
		if s >= e {
			continue
		}
		if len(spans) > 0 {
			prev := &spans[len(spans)-1]
			if s <= prev.End {
				if e > prev.End {
					prev.End = e
				}
				continue
			}
			// Bridge whitespace or masked OpenCL qualifier directly between two AST change spans.
			gap := text[prev.End:s]
			if strings.TrimSpace(gap) == "" || (isCL && onlySpacesAndOpenCLKeywords(gap)) {
				prev.End = e
				continue
			}
		}
		spans = append(spans, changeset.Span{Start: s, End: e})
	}
	if len(spans) == 0 {
		return nil, false
	}
	// If spans cover almost the entire non-whitespace content, skip the solid pill
	// so syntax colors and whitespace dots remain calm and legible.
	trimLen := len(strings.TrimSpace(text))
	if trimLen > 0 {
		covered := 0
		for _, sp := range spans {
			covered += sp.End - sp.Start
		}
		if covered*10 >= trimLen*9 {
			return nil, true
		}
	}
	return spans, false
}

func onlySpacesAndOpenCLKeywords(s string) bool {
	fields := strings.Fields(s)
	if len(fields) == 0 {
		return true
	}
	for _, f := range fields {
		if !openCLMaskKeywords[f] {
			return false
		}
	}
	return true
}

// findEnclosingSymbol scans backward from lineIdx to return a concise label for
// the enclosing kernel/function/struct/class in C-family, Rust, Python, or JS/TS files.
func findEnclosingSymbol(lines []string, lineIdx int, ext string) string {
	if lineIdx < 0 || lineIdx >= len(lines) {
		return ""
	}
	limit := lineIdx - 400
	if limit < 0 {
		limit = 0
	}
	for i := lineIdx; i >= limit; i-- {
		raw := lines[i]
		trim := strings.TrimSpace(raw)
		if trim == "" || strings.HasPrefix(trim, "//") || strings.HasPrefix(trim, "/*") || strings.HasPrefix(trim, "*") {
			continue
		}
		switch ext {
		case ".cl":
			if strings.HasSuffix(trim, ";") {
				continue
			}
			if strings.HasPrefix(trim, "kernel ") || strings.HasPrefix(trim, "__kernel ") {
				if name := extractCFuncName(trim); name != "" {
					return "kernel " + name
				}
			}
			if (raw[0] != ' ' && raw[0] != '\t') && (strings.Contains(trim, "(") && !strings.HasPrefix(trim, "#")) {
				if name := extractCFuncName(trim); name != "" {
					return "fn " + name
				}
			}
		case ".c", ".h", ".cc", ".cpp", ".cxx", ".hh", ".hpp", ".hxx", ".cu", ".cuh", ".metal":
			if strings.HasSuffix(trim, ";") {
				continue
			}
			if raw[0] != ' ' && raw[0] != '\t' && !strings.HasPrefix(trim, "#") {
				if strings.HasPrefix(trim, "struct ") || strings.HasPrefix(trim, "class ") || strings.HasPrefix(trim, "enum ") {
					f := strings.Fields(trim)
					if len(f) >= 2 {
						return f[0] + " " + strings.TrimRight(f[1], "{:;")
					}
				}
				if strings.Contains(trim, "(") {
					if name := extractCFuncName(trim); name != "" {
						return "fn " + name
					}
				}
			}
		case ".rs":
			if strings.HasPrefix(trim, "pub fn ") || strings.HasPrefix(trim, "fn ") || strings.HasPrefix(trim, "async fn ") || strings.HasPrefix(trim, "pub async fn ") {
				if name := extractAfterKeyword(trim, "fn"); name != "" {
					return "fn " + name
				}
			}
			if strings.HasPrefix(trim, "pub struct ") || strings.HasPrefix(trim, "struct ") {
				if name := extractAfterKeyword(trim, "struct"); name != "" {
					return "struct " + name
				}
			}
		case ".py":
			if strings.HasPrefix(trim, "def ") || strings.HasPrefix(trim, "async def ") {
				if name := extractAfterKeyword(trim, "def"); name != "" {
					return "def " + name
				}
			}
			if strings.HasPrefix(trim, "class ") {
				if name := extractAfterKeyword(trim, "class"); name != "" {
					return "class " + name
				}
			}
		case ".js", ".jsx", ".mjs", ".cjs", ".ts", ".tsx":
			if strings.Contains(trim, "function ") {
				if name := extractAfterKeyword(trim, "function"); name != "" {
					return "fn " + name
				}
			}
			if strings.HasPrefix(trim, "class ") || strings.HasPrefix(trim, "export class ") {
				if name := extractAfterKeyword(trim, "class"); name != "" {
					return "class " + name
				}
			}
		}
	}
	return ""
}

func extractCFuncName(sig string) string {
	paren := strings.IndexByte(sig, '(')
	if paren <= 0 {
		return ""
	}
	head := strings.TrimSpace(sig[:paren])
	j := len(head)
	for j > 0 {
		c := head[j-1]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_' {
			j--
			continue
		}
		break
	}
	name := head[j:]
	switch name {
	case "", "if", "for", "while", "switch", "return", "sizeof", "alignof", "__attribute__", "__declspec", "_Alignas", "_Static_assert":
		return ""
	}
	return name
}

func extractAfterKeyword(line, kw string) string {
	idx := strings.Index(line, kw+" ")
	if idx < 0 {
		return ""
	}
	rest := strings.TrimSpace(line[idx+len(kw)+1:])
	end := 0
	for end < len(rest) {
		c := rest[end]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_' {
			end++
			continue
		}
		break
	}
	return rest[:end]
}

func formatRangeSummary(oldStart, oldCnt, newStart, newCnt int) string {
	return "-" + itoaSimple(oldStart) + "," + itoaSimple(oldCnt) + " +" + itoaSimple(newStart) + "," + itoaSimple(newCnt)
}

func itoaSimple(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}

func splitSourceLines(src []byte) []string {
	if len(src) == 0 {
		return nil
	}
	s := strings.ReplaceAll(string(src), "\r\n", "\n")
	s = strings.TrimSuffix(s, "\n")
	return strings.Split(s, "\n")
}
