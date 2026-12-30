package diff

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"go/ast"
	"go/parser"
	"go/printer"
	gotoken "go/token"
	"regexp"
	"sort"
	"strings"

	"github.com/analytically/gdiff/core/changeset"
)

// MovedBlock describes a contiguous block of non-trivial lines deleted in one
// location and added verbatim (ignoring leading/trailing whitespace) elsewhere.
type MovedBlock struct {
	SrcFile   string `json:"srcFile"`
	SrcHunk   int    `json:"srcHunk"`
	SrcLine   int    `json:"srcLine"`
	DstFile   string `json:"dstFile"`
	DstHunk   int    `json:"dstHunk"`
	DstLine   int    `json:"dstLine"`
	LineCount int    `json:"lineCount"`
	Preview   string `json:"preview"`
}

// SymbolKind classifies a Go top-level declaration change.
type SymbolKind string

const (
	SymbolAdded     SymbolKind = "added"
	SymbolRemoved   SymbolKind = "removed"
	SymbolModified  SymbolKind = "modified"
	SymbolSignature SymbolKind = "signature"
	SymbolRenamed   SymbolKind = "renamed"
)

// SymbolChange records a structural change to a top-level declaration.
type SymbolChange struct {
	File      string     `json:"file"`
	Kind      SymbolKind `json:"kind"`
	Decl      string     `json:"decl"` // func, type, var, const
	Name      string     `json:"name"`
	OldName   string     `json:"oldName,omitempty"`
	Signature string     `json:"signature,omitempty"`
}

// StructuralReport summarizes pure-Go structural analysis across a changeset.
type StructuralReport struct {
	Symbols []SymbolChange `json:"symbols,omitempty"`
	Moved   []MovedBlock   `json:"moved,omitempty"`
}

type diffRun struct {
	file    string
	hunkIdx int
	lines   []changeset.DiffLine
	norms   []string
}

// DetectMovedBlocks scans deleted and added line runs across files and finds
// matching contiguous blocks of at least minLines normalized lines.
// Pure Go, linear in typical diff size via rolling window hashing.
func DetectMovedBlocks(files []changeset.FileDiff, minLines int) []MovedBlock {
	return DetectMovedBlocksOpts(files, minLines, false)
}

// DetectMovedBlocksOpts scans deleted and added line runs across files and finds
// matching contiguous blocks of at least minLines normalized lines, optionally
// ignoring comment-only lines when ignoreComments is true.
func DetectMovedBlocksOpts(files []changeset.FileDiff, minLines int, ignoreComments bool) []MovedBlock {
	if minLines < 2 {
		minLines = 3
	}
	var dels, adds []diffRun
	for _, f := range files {
		if f.Binary || f.Skipped || len(f.Hunks) == 0 {
			continue
		}
		for hi, hk := range f.Hunks {
			var curDel, curAdd []changeset.DiffLine
			var inBlockDel, inBlockAdd bool
			flushDel := func() {
				if len(curDel) >= minLines {
					dels = append(dels, makeRun(f.Entry.Path, hi, curDel))
				}
				curDel = nil
			}
			flushAdd := func() {
				if len(curAdd) >= minLines {
					adds = append(adds, makeRun(f.Entry.Path, hi, curAdd))
				}
				curAdd = nil
			}
			for _, ln := range hk.Lines {
				switch ln.Kind {
				case changeset.LineDelete:
					if ignoreComments && isCommentOnlyMovedLine(f.Entry.Path, ln.Text, &inBlockDel) {
						flushDel()
						flushAdd()
						continue
					}
					curDel = append(curDel, ln)
					flushAdd()
				case changeset.LineAdd:
					if ignoreComments && isCommentOnlyMovedLine(f.Entry.Path, ln.Text, &inBlockAdd) {
						flushAdd()
						flushDel()
						continue
					}
					curAdd = append(curAdd, ln)
					flushDel()
				default:
					if ignoreComments {
						_ = isCommentOnlyMovedLine(f.Entry.Path, ln.Text, &inBlockDel)
						_ = isCommentOnlyMovedLine(f.Entry.Path, ln.Text, &inBlockAdd)
					}
					flushDel()
					flushAdd()
				}
			}
			flushDel()
			flushAdd()
		}
	}
	if len(dels) == 0 || len(adds) == 0 {
		return nil
	}

	type anchor struct {
		runIdx int
		offset int
	}
	delIndex := make(map[uint64][]anchor)
	for ri, r := range dels {
		for i := 0; i+minLines <= len(r.norms); i++ {
			win := r.norms[i : i+minLines]
			if !isMeaningfulWindow(win) {
				continue
			}
			key := hashWindow(win)
			delIndex[key] = append(delIndex[key], anchor{runIdx: ri, offset: i})
		}
	}

	usedDel := make([][]bool, len(dels))
	for i := range dels {
		usedDel[i] = make([]bool, len(dels[i].norms))
	}
	usedAdd := make([][]bool, len(adds))
	for i := range adds {
		usedAdd[i] = make([]bool, len(adds[i].norms))
	}

	var out []MovedBlock
	for ai, ar := range adds {
		for i := 0; i+minLines <= len(ar.norms); {
			win := ar.norms[i : i+minLines]
			if usedAdd[ai][i] || !isMeaningfulWindow(win) {
				i++
				continue
			}
			key := hashWindow(win)
			cands := delIndex[key]
			bestLen := 0
			var bestA anchor
			for _, c := range cands {
				if usedDel[c.runIdx][c.offset] {
					continue
				}
				dr := dels[c.runIdx]
				n := 0
				for c.offset+n < len(dr.norms) && i+n < len(ar.norms) &&
					!usedDel[c.runIdx][c.offset+n] && !usedAdd[ai][i+n] &&
					dr.norms[c.offset+n] == ar.norms[i+n] {
					n++
				}
				if n > bestLen {
					bestLen = n
					bestA = c
				}
			}
			if bestLen < minLines {
				i++
				continue
			}
			dr := dels[bestA.runIdx]
			for k := 0; k < bestLen; k++ {
				usedDel[bestA.runIdx][bestA.offset+k] = true
				usedAdd[ai][i+k] = true
			}
			preview := ""
			for k := 0; k < bestLen; k++ {
				if ar.norms[i+k] != "" {
					preview = ar.norms[i+k]
					break
				}
			}
			if r := []rune(preview); len(r) > 72 {
				preview = string(r[:69]) + "..."
			}
			out = append(out, MovedBlock{
				SrcFile:   dr.file,
				SrcHunk:   dr.hunkIdx + 1,
				SrcLine:   dr.lines[bestA.offset].OldNum,
				DstFile:   ar.file,
				DstHunk:   ar.hunkIdx + 1,
				DstLine:   ar.lines[i].NewNum,
				LineCount: bestLen,
				Preview:   preview,
			})
			i += bestLen
		}
	}
	return out
}

func makeRun(file string, hunkIdx int, lines []changeset.DiffLine) diffRun {
	cp := make([]changeset.DiffLine, len(lines))
	copy(cp, lines)
	norms := make([]string, len(lines))
	for i, ln := range lines {
		norms[i] = strings.TrimSpace(ln.Text)
	}
	return diffRun{file: file, hunkIdx: hunkIdx, lines: cp, norms: norms}
}

func commentSyntaxForMovedPath(path string) (slashLine, hashLine, dashLine, cBlock bool) {
	low := strings.ToLower(path)
	base := low
	if idx := strings.LastIndexByte(low, '/'); idx >= 0 {
		base = low[idx+1:]
	}
	if base == "dockerfile" || strings.HasPrefix(base, "dockerfile.") || base == "makefile" || base == "gnumakefile" {
		return false, true, false, false
	}
	dot := strings.LastIndexByte(base, '.')
	if dot < 0 {
		return false, false, false, false
	}
	switch base[dot:] {
	case ".go", ".c", ".h", ".cc", ".cpp", ".cxx", ".hh", ".hpp", ".hxx",
		".cu", ".cuh", ".cl", ".metal", ".glsl", ".rs", ".js", ".jsx", ".mjs", ".cjs",
		".ts", ".tsx", ".java", ".kt", ".kts", ".scala", ".sc", ".sbt", ".mill", ".swift", ".zig", ".proto", ".jsonc":
		return true, false, false, true
	case ".blood":
		return true, false, false, false
	case ".css", ".scss":
		return true, false, false, true
	case ".hcl", ".tf", ".tfvars":
		return true, true, false, true
	case ".py", ".pyi", ".sh", ".bash", ".zsh", ".rb", ".yml", ".yaml", ".toml", ".nix",
		".gitignore", ".gitattributes":
		return false, true, false, false
	case ".sql":
		return false, false, true, true
	case ".lua":
		return false, false, true, false
	default:
		return false, false, false, false
	}
}

func isCommentOnlyMovedLine(path, text string, inBlock *bool) bool {
	slashLine, hashLine, dashLine, cBlock := commentSyntaxForMovedPath(path)
	if !slashLine && !hashLine && !dashLine && !cBlock {
		return false
	}
	hasCode := false
	hasComment := cBlock && *inBlock
	for i := 0; i < len(text); {
		if cBlock && *inBlock {
			if text[i] == '*' && i+1 < len(text) && text[i+1] == '/' {
				*inBlock = false
				i += 2
				continue
			}
			i++
			continue
		}
		ch := text[i]
		if ch == ' ' || ch == '\t' || ch == '\r' {
			i++
			continue
		}
		if slashLine && ch == '/' && i+1 < len(text) && text[i+1] == '/' {
			hasComment = true
			break
		}
		if cBlock && ch == '/' && i+1 < len(text) && text[i+1] == '*' {
			hasComment = true
			*inBlock = true
			i += 2
			continue
		}
		if hashLine && ch == '#' {
			hasComment = true
			break
		}
		if dashLine && ch == '-' && i+1 < len(text) && text[i+1] == '-' {
			hasComment = true
			break
		}
		if ch == '"' || ch == '\'' || ch == '`' {
			hasCode = true
			q := ch
			i++
			for i < len(text) {
				if q != '`' && text[i] == '\\' && i+1 < len(text) {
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
		hasCode = true
		i++
	}
	return hasComment && !hasCode
}

func isMeaningfulWindow(norms []string) bool {
	nonTrivial := 0
	for _, s := range norms {
		if s == "" || s == "{" || s == "}" || s == "});" || s == ")" || s == "]," {
			continue
		}
		nonTrivial++
	}
	return nonTrivial >= 2
}

// hashWindow computes an allocation-free 64-bit FNV-1a hash over normalized window lines.
// Callers always verify exact slice equality against candidate anchors.
func hashWindow(norms []string) uint64 {
	const (
		offset64 uint64 = 14695981039346656037
		prime64  uint64 = 1099511628211
	)
	h := offset64
	for i, s := range norms {
		if i > 0 {
			h ^= '\n'
			h *= prime64
		}
		for j := 0; j < len(s); j++ {
			h ^= uint64(s[j])
			h *= prime64
		}
	}
	return h
}

// MovedLineKey uniquely identifies one line in a diff for moved-block badges.
type MovedLineKey struct {
	File string
	Side string // "old" or "new"
	Line int
}

// IndexMovedLines expands MovedBlocks into a fast lookup set for TUI rendering.
func IndexMovedLines(blocks []MovedBlock) map[MovedLineKey]bool {
	if len(blocks) == 0 {
		return nil
	}
	m := make(map[MovedLineKey]bool, len(blocks)*8)
	for _, b := range blocks {
		for i := 0; i < b.LineCount; i++ {
			m[MovedLineKey{File: b.SrcFile, Side: "old", Line: b.SrcLine + i}] = true
			m[MovedLineKey{File: b.DstFile, Side: "new", Line: b.DstLine + i}] = true
		}
	}
	return m
}

type goDeclInfo struct {
	decl    string
	name    string
	sig     string
	sigHash string
	body    string
}

// AnalyzeGoFile compares two versions of a Go source file using go/parser + go/ast.
func AnalyzeGoFile(path string, oldSrc, newSrc []byte) []SymbolChange {
	oldDecls := extractGoDecls(path, oldSrc)
	newDecls := extractGoDecls(path, newSrc)
	if oldDecls == nil && newDecls == nil {
		return nil
	}

	var added, removed []goDeclInfo
	var changes []SymbolChange

	for k, nd := range newDecls {
		od, ok := oldDecls[k]
		if !ok {
			added = append(added, nd)
			continue
		}
		if od.sigHash != nd.sigHash {
			changes = append(changes, SymbolChange{
				File: path, Kind: SymbolSignature, Decl: nd.decl, Name: nd.name, Signature: nd.sig,
			})
		} else if od.body != nd.body {
			changes = append(changes, SymbolChange{
				File: path, Kind: SymbolModified, Decl: nd.decl, Name: nd.name, Signature: nd.sig,
			})
		}
	}
	for k, od := range oldDecls {
		if _, ok := newDecls[k]; !ok {
			removed = append(removed, od)
		}
	}

	// Detect renames: removed and added declarations with identical body hash.
	matchedRem := make(map[string]bool)
	for _, nd := range added {
		renamedFrom := ""
		if nd.body != "" {
			for _, od := range removed {
				if !matchedRem[od.decl+":"+od.name] && od.decl == nd.decl && od.body == nd.body {
					renamedFrom = od.name
					matchedRem[od.decl+":"+od.name] = true
					break
				}
			}
		}
		if renamedFrom != "" {
			changes = append(changes, SymbolChange{
				File: path, Kind: SymbolRenamed, Decl: nd.decl, Name: nd.name, OldName: renamedFrom, Signature: nd.sig,
			})
		} else {
			changes = append(changes, SymbolChange{
				File: path, Kind: SymbolAdded, Decl: nd.decl, Name: nd.name, Signature: nd.sig,
			})
		}
	}
	for _, od := range removed {
		if !matchedRem[od.decl+":"+od.name] {
			changes = append(changes, SymbolChange{
				File: path, Kind: SymbolRemoved, Decl: od.decl, Name: od.name, Signature: od.sig,
			})
		}
	}

	sort.Slice(changes, func(i, j int) bool {
		if changes[i].Kind != changes[j].Kind {
			return changes[i].Kind < changes[j].Kind
		}
		return changes[i].Name < changes[j].Name
	})
	return changes
}

func extractGoDecls(path string, src []byte) map[string]goDeclInfo {
	if len(strings.TrimSpace(string(src))) == 0 {
		return map[string]goDeclInfo{}
	}
	fset := gotoken.NewFileSet()
	file, err := parser.ParseFile(fset, path, src, parser.SkipObjectResolution)
	if err != nil {
		return nil
	}
	out := make(map[string]goDeclInfo)
	initOrd := 0
	blankOrd := 0
	for _, decl := range file.Decls {
		switch d := decl.(type) {
		case *ast.FuncDecl:
			name := d.Name.Name
			if d.Recv != nil && len(d.Recv.List) > 0 {
				var recvBuf strings.Builder
				_ = printer.Fprint(&recvBuf, fset, d.Recv.List[0].Type)
				name = recvBuf.String() + "." + name
			}
			sigNode := *d
			sigNode.Body = nil
			var sigBuf strings.Builder
			_ = printer.Fprint(&sigBuf, fset, &sigNode)
			sig := strings.TrimSpace(sigBuf.String())
			bodyHash := ""
			if d.Body != nil {
				var bBuf strings.Builder
				_ = printer.Fprint(&bBuf, fset, d.Body)
				bodyHash = hashString(bBuf.String())
			}
			key := "func:" + name
			if d.Recv == nil && d.Name.Name == "init" {
				initOrd++
				if initOrd > 1 {
					key = fmt.Sprintf("func:init#%d", initOrd)
				}
			}
			out[key] = goDeclInfo{
				decl: "func", name: name, sig: sig, sigHash: hashString(sig), body: bodyHash,
			}
		case *ast.GenDecl:
			for _, spec := range d.Specs {
				switch s := spec.(type) {
				case *ast.TypeSpec:
					var buf strings.Builder
					_ = printer.Fprint(&buf, fset, s)
					txt := buf.String()
					out["type:"+s.Name.Name] = goDeclInfo{
						decl: "type", name: s.Name.Name, sig: "type " + s.Name.Name, sigHash: hashString("type " + s.Name.Name), body: hashString(txt),
					}
				case *ast.ValueSpec:
					kind := strings.ToLower(d.Tok.String())
					var buf strings.Builder
					_ = printer.Fprint(&buf, fset, s)
					h := hashString(buf.String())
					names := make([]string, 0, len(s.Names))
					allBlank := true
					for _, id := range s.Names {
						names = append(names, id.Name)
						if id.Name != "_" {
							allBlank = false
						}
					}
					if len(names) == 0 {
						continue
					}
					joined := strings.Join(names, ", ")
					key := kind + ":" + joined
					if allBlank {
						blankOrd++
						key = fmt.Sprintf("%s:_#%d", kind, blankOrd)
					}
					out[key] = goDeclInfo{
						decl: kind, name: joined, sig: kind + " " + joined, sigHash: hashString(kind + " " + joined), body: h,
					}
				}
			}
		}
	}
	return out
}

func hashString(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:8])
}

var scopePatterns = []*regexp.Regexp{
	regexp.MustCompile(`^\s*func\s+(?:\([^)]*\)\s+)?([A-Za-z_][A-Za-z0-9_]*)\s*\(`),
	regexp.MustCompile(`^\s*(?:export\s+)?(?:async\s+)?function\s+([A-Za-z_$][A-Za-z0-9_$]*)\s*\(`),
	regexp.MustCompile(`^\s*(?:export\s+)?(?:default\s+)?(?:class|interface|type)\s+([A-Za-z_$][A-Za-z0-9_$]*)`),
	regexp.MustCompile(`^\s*(?:async\s+)?def\s+([A-Za-z_][A-Za-z0-9_]*)\s*\(`),
	regexp.MustCompile(`^\s*(?:pub\s+)?(?:async\s+)?fn\s+([A-Za-z_][A-Za-z0-9_]*)`),
	regexp.MustCompile(`^\s*(?:pub\s+)?(?:struct|enum|impl|trait)\s+([A-Za-z_][A-Za-z0-9_]*)`),
}

// EnclosingSymbol returns the nearest preceding declaration name for lineNum (1-indexed).
func EnclosingSymbol(lines []string, lineNum int) string {
	if lineNum < 1 {
		return ""
	}
	if lineNum > len(lines) {
		lineNum = len(lines)
	}
	for i := lineNum - 1; i >= 0; i-- {
		for _, re := range scopePatterns {
			if m := re.FindStringSubmatch(lines[i]); len(m) > 1 {
				return m[1]
			}
		}
	}
	return ""
}

// FormatStructuralSummary renders symbols and moved blocks as concise markdown.
func FormatStructuralSummary(rep StructuralReport) string {
	if len(rep.Symbols) == 0 && len(rep.Moved) == 0 {
		return ""
	}
	var b strings.Builder
	if len(rep.Symbols) > 0 {
		b.WriteString("### AST symbol changes\n")
		for _, s := range rep.Symbols {
			switch s.Kind {
			case SymbolRenamed:
				fmt.Fprintf(&b, "- `%s`: renamed %s `%s` → `%s`\n", s.File, s.Decl, s.OldName, s.Name)
			case SymbolSignature:
				fmt.Fprintf(&b, "- `%s`: signature changed %s `%s`\n", s.File, s.Decl, s.Name)
			default:
				fmt.Fprintf(&b, "- `%s`: %s %s `%s`\n", s.File, s.Kind, s.Decl, s.Name)
			}
		}
	}
	if len(rep.Moved) > 0 {
		if b.Len() > 0 {
			b.WriteByte('\n')
		}
		b.WriteString("### Moved blocks\n")
		for _, m := range rep.Moved {
			fmt.Fprintf(&b, "- `%s:%d` → `%s:%d` (%d lines): `%s`\n",
				m.SrcFile, m.SrcLine, m.DstFile, m.DstLine, m.LineCount, m.Preview)
		}
	}
	return b.String()
}
