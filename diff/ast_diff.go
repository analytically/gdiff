package diff

import (
	"bytes"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/printer"
	gotoken "go/token"
	"io"
	"sort"
	"strconv"
	"strings"

	"github.com/analytically/gdiff/core/changeset"
)

// SupportsStructuralDiff reports whether path supports structural AST diffing
// (built-in pure-Go for .go and .json, or via difft when installed).
func SupportsStructuralDiff(path string) bool {
	low := strings.ToLower(path)
	if strings.HasSuffix(low, ".go") || strings.HasSuffix(low, ".json") {
		return true
	}
	return HasDifft() && isDifftLanguageExt(path)
}

// StructuralOptions configures optional AST structural diff filters.
type StructuralOptions struct {
	IgnoreComments bool
}

// BuildStructuralFileDiff returns a pure-Go AST-backed FileDiff for supported
// languages (.go, .json). Returns (zero, false) when the language is unsupported
// or either input fails to parse so callers fall back cleanly to the line diff.
func BuildStructuralFileDiff(entry changeset.FileEntry, oldSrc, newSrc []byte) (changeset.FileDiff, bool) {
	return BuildStructuralFileDiffWithOptions(entry, oldSrc, newSrc, StructuralOptions{})
}

// BuildStructuralFileDiffWithOptions returns a pure-Go AST-backed FileDiff for
// supported languages (.go, .json) honoring opts (such as IgnoreComments).
func BuildStructuralFileDiffWithOptions(entry changeset.FileEntry, oldSrc, newSrc []byte, opts StructuralOptions) (changeset.FileDiff, bool) {
	low := strings.ToLower(entry.Path)
	switch {
	case strings.HasSuffix(low, ".go"):
		return BuildGoStructuralDiffWithOptions(entry, oldSrc, newSrc, opts)
	case strings.HasSuffix(low, ".json"):
		return BuildJSONStructuralDiff(entry, oldSrc, newSrc)
	default:
		return changeset.FileDiff{}, false
	}
}

type richGoDecl struct {
	key         string
	decl        string // package, func, type, var, const
	name        string
	sig         string
	sigHash     string
	bodyHash    string
	commentHash string
	startLine   int
	endLine     int
	rawLines    []string
}

type numberedGoLine struct {
	num  int
	text string
	norm string
}

// BuildGoStructuralDiff parses oldSrc and newSrc with go/parser + go/ast,
// ignores formatting/gofmt whitespace, import regrouping, and top-level
// declaration reordering, and emits semantic per-symbol hunks (added, removed,
// renamed, signature, modified, comments) reconstructed from the original
// source lines so all doc, inline, field, and file-level Go comments render
// verbatim with exact file line numbers and real tab indentation.
func BuildGoStructuralDiff(entry changeset.FileEntry, oldSrc, newSrc []byte) (changeset.FileDiff, bool) {
	return BuildGoStructuralDiffWithOptions(entry, oldSrc, newSrc, StructuralOptions{})
}

// BuildGoStructuralDiffWithOptions parses oldSrc and newSrc with go/parser + go/ast
// and emits semantic per-symbol hunks, optionally suppressing comment-only changes
// when opts.IgnoreComments is true.
func BuildGoStructuralDiffWithOptions(entry changeset.FileEntry, oldSrc, newSrc []byte, opts StructuralOptions) (changeset.FileDiff, bool) {
	if entry.Status == changeset.StatusAdded || entry.Status == changeset.StatusDeleted || entry.Status == changeset.StatusUntracked {
		return changeset.FileDiff{}, false
	}
	if len(bytes.TrimSpace(oldSrc)) == 0 || len(bytes.TrimSpace(newSrc)) == 0 {
		return changeset.FileDiff{}, false
	}
	oldDecls, oldImports, oldImpLines, oldFree, okOld := parseRichGoDecls(entry.Path, oldSrc, opts.IgnoreComments)
	newDecls, newImports, newImpLines, newFree, okNew := parseRichGoDecls(entry.Path, newSrc, opts.IgnoreComments)
	if !okOld || !okNew {
		return changeset.FileDiff{}, false
	}

	var hunks []changeset.Hunk
	var addedCnt, deletedCnt int

	for _, chk := range diffFreeGoComments(oldFree, newFree) {
		for _, ln := range chk.Lines {
			switch ln.Kind {
			case changeset.LineAdd:
				addedCnt++
			case changeset.LineDelete:
				deletedCnt++
			}
		}
		hunks = append(hunks, chk)
	}

	// Compare imports as a canonical sorted set (reordering/regrouping produces zero noise),
	// preserving actual source line numbers for added/removed import specs.
	if impHunk, a, d, changed := diffSortedSets("imports", oldImports, newImports, oldImpLines, newImpLines); changed {
		hunks = append(hunks, impHunk)
		addedCnt += a
		deletedCnt += d
	}

	type pairKind struct {
		kind  SymbolKind
		oldD  *richGoDecl
		newD  *richGoDecl
		order int
	}
	var added, removed []richGoDecl
	var items []pairKind

	for k, nd := range newDecls {
		od, ok := oldDecls[k]
		if !ok {
			added = append(added, nd)
			continue
		}
		if od.sigHash != nd.sigHash {
			odCopy, ndCopy := od, nd
			items = append(items, pairKind{kind: SymbolSignature, oldD: &odCopy, newD: &ndCopy, order: nd.startLine})
		} else if od.bodyHash != nd.bodyHash || od.commentHash != nd.commentHash {
			odCopy, ndCopy := od, nd
			items = append(items, pairKind{kind: SymbolModified, oldD: &odCopy, newD: &ndCopy, order: nd.startLine})
		}
	}
	for k, od := range oldDecls {
		if _, ok := newDecls[k]; !ok {
			removed = append(removed, od)
		}
	}

	// Deterministic matching for renames (identical canonical code AST body, even if doc comments also updated).
	sort.Slice(removed, func(i, j int) bool { return removed[i].key < removed[j].key })
	sort.Slice(added, func(i, j int) bool { return added[i].key < added[j].key })
	usedRem := make([]bool, len(removed))
	for _, nd := range added {
		ndCopy := nd
		matchIdx := -1
		if nd.bodyHash != "" {
			for ri, od := range removed {
				if !usedRem[ri] && od.decl == nd.decl && od.bodyHash == nd.bodyHash {
					matchIdx = ri
					break
				}
			}
		}
		if matchIdx >= 0 {
			usedRem[matchIdx] = true
			odCopy := removed[matchIdx]
			items = append(items, pairKind{kind: SymbolRenamed, oldD: &odCopy, newD: &ndCopy, order: nd.startLine})
		} else {
			items = append(items, pairKind{kind: SymbolAdded, newD: &ndCopy, order: nd.startLine})
		}
	}
	for ri, od := range removed {
		if !usedRem[ri] {
			odCopy := od
			items = append(items, pairKind{kind: SymbolRemoved, oldD: &odCopy, order: od.startLine})
		}
	}

	sort.Slice(items, func(i, j int) bool {
		if items[i].order != items[j].order {
			return items[i].order < items[j].order
		}
		return itemLabel(items[i].oldD, items[i].newD) < itemLabel(items[j].oldD, items[j].newD)
	})

	for _, it := range items {
		var suffix string
		var declHunks []changeset.Hunk
		switch it.kind {
		case SymbolRenamed:
			suffix = fmt.Sprintf("⇄ renamed %s %s → %s", it.newD.decl, it.oldD.name, it.newD.name)
			declHunks = buildSourceDeclHunksOpts(it.oldD.rawLines, it.newD.rawLines, it.oldD.startLine, it.newD.startLine, suffix, opts.IgnoreComments)
		case SymbolSignature:
			suffix = fmt.Sprintf("⚡ signature %s %s", it.newD.decl, it.newD.name)
			declHunks = buildSourceDeclHunksOpts(it.oldD.rawLines, it.newD.rawLines, it.oldD.startLine, it.newD.startLine, suffix, opts.IgnoreComments)
		case SymbolModified:
			suffix = fmt.Sprintf("~ modified %s %s", it.newD.decl, it.newD.name)
			declHunks = buildSourceDeclHunksOpts(it.oldD.rawLines, it.newD.rawLines, it.oldD.startLine, it.newD.startLine, suffix, opts.IgnoreComments)
		case SymbolAdded:
			suffix = fmt.Sprintf("✦ added %s %s", it.newD.decl, it.newD.name)
			declHunks = buildSourceDeclHunksOpts(nil, it.newD.rawLines, 0, it.newD.startLine, suffix, opts.IgnoreComments)
		case SymbolRemoved:
			suffix = fmt.Sprintf("✕ removed %s %s", it.oldD.decl, it.oldD.name)
			declHunks = buildSourceDeclHunksOpts(it.oldD.rawLines, nil, it.oldD.startLine, 0, suffix, opts.IgnoreComments)
		}
		for _, hk := range declHunks {
			for _, ln := range hk.Lines {
				switch ln.Kind {
				case changeset.LineAdd:
					addedCnt++
				case changeset.LineDelete:
					deletedCnt++
				}
			}
			hunks = append(hunks, hk)
		}
	}

	sort.SliceStable(hunks, func(i, j int) bool {
		ai := hunks[i].NewStart
		if ai <= 0 {
			ai = hunks[i].OldStart
		}
		aj := hunks[j].NewStart
		if aj <= 0 {
			aj = hunks[j].OldStart
		}
		return ai < aj
	})

	fd := changeset.FileDiff{
		Entry:  entry,
		Loaded: true,
		Hunks:  hunks,
	}
	fd.Entry.Added = addedCnt
	fd.Entry.Deleted = deletedCnt
	return fd, true
}

func itemLabel(oldD, newD *richGoDecl) string {
	if newD != nil {
		return newD.key
	}
	if oldD != nil {
		return oldD.key
	}
	return ""
}

// Keep build constraints and compiler directives in the source comparison.
func isGoDirective(text string) bool {
	text = strings.TrimSpace(text)
	return strings.HasPrefix(text, "//go:") || strings.HasPrefix(text, "// +build ")
}

func parseRichGoDecls(path string, src []byte, ignoreComments bool) (map[string]richGoDecl, []string, map[string]int, []numberedGoLine, bool) {
	if len(bytes.TrimSpace(src)) == 0 {
		return map[string]richGoDecl{}, nil, nil, nil, true
	}
	// Parse pure code AST (for comment-independent signature, body, and rename hashes)
	// alongside full comment AST (for doc, inline, field, and file-level comment fidelity).
	fsetCode := gotoken.NewFileSet()
	fileCode, err := parser.ParseFile(fsetCode, path, src, parser.SkipObjectResolution)
	if err != nil {
		return nil, nil, nil, nil, false
	}
	fset := gotoken.NewFileSet()
	file, err := parser.ParseFile(fset, path, src, parser.SkipObjectResolution|parser.ParseComments)
	if err != nil || len(file.Decls) != len(fileCode.Decls) {
		return nil, nil, nil, nil, false
	}
	srcLines := splitSourceLines(src)
	claimedCG := make([]bool, len(file.Comments))

	claimSpan := func(docCG, tailCG *ast.CommentGroup, startLine, endLine int) (int, int, string, []string) {
		if startLine < 1 {
			startLine = 1
		}
		if endLine < startLine {
			endLine = startLine
		}
		spanStart, spanEnd := startLine, endLine
		if docCG != nil {
			if dl := fset.Position(docCG.Pos()).Line; dl > 0 && dl < spanStart {
				spanStart = dl
			}
		}
		if tailCG != nil {
			if tl := fset.Position(tailCG.End()).Line; tl > spanEnd {
				spanEnd = tl
			}
		}
		var commentParts []string
		for ci, cg := range file.Comments {
			if claimedCG[ci] {
				continue
			}
			cgs := fset.Position(cg.Pos()).Line
			cge := fset.Position(cg.End()).Line
			if cg == docCG || cg == tailCG || (cgs <= spanEnd && cge >= spanStart) {
				claimedCG[ci] = true
				if cgs > 0 && cgs < spanStart {
					spanStart = cgs
				}
				if cge > spanEnd {
					spanEnd = cge
				}
				for _, c := range cg.List {
					if !ignoreComments || isGoDirective(c.Text) {
						commentParts = append(commentParts, strings.TrimSpace(c.Text))
					}
				}
			}
		}
		if len(srcLines) == 0 {
			return spanStart, spanEnd, hashString(strings.Join(commentParts, "\n")), nil
		}
		if spanStart > len(srcLines) {
			spanStart = len(srcLines)
		}
		if spanEnd > len(srcLines) {
			spanEnd = len(srcLines)
		}
		raw := make([]string, spanEnd-spanStart+1)
		copy(raw, srcLines[spanStart-1:spanEnd])
		return spanStart, spanEnd, hashString(strings.Join(commentParts, "\n")), raw
	}

	printCfg := printer.Config{Mode: printer.UseSpaces | printer.TabIndent, Tabwidth: 4}
	decls := make(map[string]richGoDecl)
	if file.Name != nil && file.Name.Name != "" {
		pkgLine := fset.Position(file.Package).Line
		endLine := fset.Position(file.Name.End()).Line
		sLine, eLine, cHash, raw := claimSpan(file.Doc, nil, pkgLine, endLine)
		pkgCanon := "package " + file.Name.Name
		decls["package"] = richGoDecl{
			key:         "package",
			decl:        "package",
			name:        file.Name.Name,
			sig:         "package",
			sigHash:     hashString("package"),
			bodyHash:    hashString(pkgCanon),
			commentHash: cHash,
			startLine:   sLine,
			endLine:     eLine,
			rawLines:    raw,
		}
	}

	initOrd := 0
	blankOrd := 0
	importSet := make(map[string]struct{})
	importLines := make(map[string]int)

	for di, decl := range file.Decls {
		codeDecl := fileCode.Decls[di]
		switch d := decl.(type) {
		case *ast.FuncDecl:
			cd, ok := codeDecl.(*ast.FuncDecl)
			if !ok {
				continue
			}
			name := cd.Name.Name
			if cd.Recv != nil && len(cd.Recv.List) > 0 {
				var recvBuf bytes.Buffer
				_ = printCfg.Fprint(&recvBuf, fsetCode, cd.Recv.List[0].Type)
				name = recvBuf.String() + "." + name
			}
			sigNode := *cd
			sigNode.Body = nil
			var sigBuf bytes.Buffer
			_ = printCfg.Fprint(&sigBuf, fsetCode, &sigNode)
			sig := strings.TrimSpace(sigBuf.String())

			bodyHash := ""
			if cd.Body != nil {
				var bBuf bytes.Buffer
				_ = printCfg.Fprint(&bBuf, fsetCode, cd.Body)
				bodyHash = hashString(bBuf.String())
			}
			key := "func:" + name
			if cd.Recv == nil && cd.Name.Name == "init" {
				initOrd++
				if initOrd > 1 {
					key = "func:init#" + strconv.Itoa(initOrd)
				}
			}
			sLine, eLine, cHash, raw := claimSpan(d.Doc, nil, fset.Position(d.Pos()).Line, fset.Position(d.End()).Line)
			decls[key] = richGoDecl{
				key:         key,
				decl:        "func",
				name:        name,
				sig:         sig,
				sigHash:     hashString(sig),
				bodyHash:    bodyHash,
				commentHash: cHash,
				startLine:   sLine,
				endLine:     eLine,
				rawLines:    raw,
			}

		case *ast.GenDecl:
			cd, ok := codeDecl.(*ast.GenDecl)
			if !ok || len(cd.Specs) != len(d.Specs) {
				continue
			}
			if d.Tok == gotoken.IMPORT {
				for si, spec := range d.Specs {
					imp, ok1 := spec.(*ast.ImportSpec)
					cimp, ok2 := cd.Specs[si].(*ast.ImportSpec)
					if !ok1 || !ok2 {
						continue
					}
					var ib bytes.Buffer
					_ = printCfg.Fprint(&ib, fsetCode, cimp)
					key := strings.TrimSpace(ib.String())
					importSet[key] = struct{}{}
					if _, exists := importLines[key]; !exists {
						importLines[key] = fset.Position(imp.Pos()).Line
					}
				}
				continue
			}

			// A grouped const inherits expressions and iota from its ordered block.
			// Comparing each name independently would hide value-changing moves.
			if d.Tok == gotoken.CONST && len(d.Specs) > 1 {
				if vs, ok := cd.Specs[0].(*ast.ValueSpec); ok && len(vs.Names) > 0 {
					var sb bytes.Buffer
					_ = printCfg.Fprint(&sb, fsetCode, cd)
					name := vs.Names[0].Name
					key := "const-group:" + name
					if name == "_" {
						blankOrd++
						key += strconv.Itoa(blankOrd)
					}
					start, end, hash, raw := claimSpan(d.Doc, nil, fset.Position(d.Pos()).Line, fset.Position(d.End()).Line)
					decls[key] = richGoDecl{key: key, decl: "const", name: name, bodyHash: hashString(sb.String()), commentHash: hash, startLine: start, endLine: end, rawLines: raw}
					continue
				}
			}
			singleDecl := !d.Lparen.IsValid() || len(d.Specs) == 1
			for si, spec := range d.Specs {
				switch s := spec.(type) {
				case *ast.TypeSpec:
					cs, ok := cd.Specs[si].(*ast.TypeSpec)
					if !ok {
						continue
					}
					var sb bytes.Buffer
					_ = printCfg.Fprint(&sb, fsetCode, cs)
					canon := "type " + strings.TrimRight(sb.String(), "\n")
					key := "type:" + cs.Name.Name
					doc := s.Doc
					startL, endL := fset.Position(s.Pos()).Line, fset.Position(s.End()).Line
					if singleDecl {
						if doc == nil {
							doc = d.Doc
						}
						startL = fset.Position(d.Pos()).Line
						endL = fset.Position(d.End()).Line
					}
					sLine, eLine, cHash, raw := claimSpan(doc, s.Comment, startL, endL)
					decls[key] = richGoDecl{
						key:         key,
						decl:        "type",
						name:        cs.Name.Name,
						sig:         "type " + cs.Name.Name,
						sigHash:     hashString("type " + cs.Name.Name),
						bodyHash:    hashString(canon),
						commentHash: cHash,
						startLine:   sLine,
						endLine:     eLine,
						rawLines:    raw,
					}

				case *ast.ValueSpec:
					cs, ok := cd.Specs[si].(*ast.ValueSpec)
					if !ok {
						continue
					}
					kind := strings.ToLower(d.Tok.String())
					var sb bytes.Buffer
					_ = printCfg.Fprint(&sb, fsetCode, cs)
					canon := kind + " " + strings.TrimRight(sb.String(), "\n")
					names := make([]string, 0, len(cs.Names))
					allBlank := true
					for _, id := range cs.Names {
						names = append(names, id.Name)
						if id.Name != "_" {
							allBlank = false
						}
					}
					if len(names) == 0 {
						continue
					}
					joinedName := strings.Join(names, ", ")
					key := kind + ":" + joinedName
					if allBlank {
						blankOrd++
						key = kind + ":_#" + strconv.Itoa(blankOrd)
					}
					doc := s.Doc
					startL, endL := fset.Position(s.Pos()).Line, fset.Position(s.End()).Line
					if singleDecl {
						if doc == nil {
							doc = d.Doc
						}
						startL = fset.Position(d.Pos()).Line
						endL = fset.Position(d.End()).Line
					}
					sLine, eLine, cHash, raw := claimSpan(doc, s.Comment, startL, endL)
					decls[key] = richGoDecl{
						key:         key,
						decl:        kind,
						name:        joinedName,
						sig:         kind + " " + joinedName,
						sigHash:     hashString(kind + " " + joinedName),
						bodyHash:    hashString(canon),
						commentHash: cHash,
						startLine:   sLine,
						endLine:     eLine,
						rawLines:    raw,
					}
				}
			}
		}
	}

	var freeComments []numberedGoLine
	seenFreeLine := make(map[int]bool)
	for ci, cg := range file.Comments {
		if claimedCG[ci] {
			continue
		}
		sL := fset.Position(cg.Pos()).Line
		eL := fset.Position(cg.End()).Line
		for ln := sL; ln <= eL && ln >= 1 && ln <= len(srcLines); ln++ {
			if seenFreeLine[ln] {
				continue
			}
			seenFreeLine[ln] = true
			txt := srcLines[ln-1]
			if ignoreComments && !isGoDirective(txt) {
				continue
			}
			freeComments = append(freeComments, numberedGoLine{
				num:  ln,
				text: txt,
				norm: strings.TrimSpace(txt),
			})
		}
	}

	imports := make([]string, 0, len(importSet))
	for k := range importSet {
		imports = append(imports, k)
	}
	sort.Strings(imports)
	return decls, imports, importLines, freeComments, true
}

func diffSortedSets(label string, oldSet, newSet []string, oldLines, newLines map[string]int) (changeset.Hunk, int, int, bool) {
	oldM := make(map[string]struct{}, len(oldSet))
	for _, s := range oldSet {
		oldM[s] = struct{}{}
	}
	newM := make(map[string]struct{}, len(newSet))
	for _, s := range newSet {
		newM[s] = struct{}{}
	}
	var lines []changeset.DiffLine
	adds, dels := 0, 0
	minOld, minNew := 0, 0
	for _, s := range oldSet {
		if _, ok := newM[s]; !ok {
			dels++
			ln := oldLines[s]
			if ln <= 0 {
				ln = dels
			}
			if minOld == 0 || ln < minOld {
				minOld = ln
			}
			lines = append(lines, changeset.DiffLine{Kind: changeset.LineDelete, OldNum: ln, Text: s})
		}
	}
	for _, s := range newSet {
		if _, ok := oldM[s]; !ok {
			adds++
			ln := newLines[s]
			if ln <= 0 {
				ln = adds
			}
			if minNew == 0 || ln < minNew {
				minNew = ln
			}
			lines = append(lines, changeset.DiffLine{Kind: changeset.LineAdd, NewNum: ln, Text: s})
		}
	}
	if len(lines) == 0 {
		return changeset.Hunk{}, 0, 0, false
	}
	oldRange := "0,0"
	if dels > 0 {
		oldRange = fmt.Sprintf("%d,%d", minOld, dels)
	}
	newRange := "0,0"
	if adds > 0 {
		newRange = fmt.Sprintf("%d,%d", minNew, adds)
	}
	return changeset.Hunk{
		Header:    fmt.Sprintf("@@ -%s +%s @@ ~ %s", oldRange, newRange, label),
		OldStart:  minOld,
		OldCount:  dels,
		NewStart:  minNew,
		NewCount:  adds,
		Lines:     lines,
		SplitRows: BuildSplitRows(lines),
	}, adds, dels, true
}

// normalizeGoASTLine normalizes horizontal whitespace outside string literals on
// Go code lines while preserving exact comment text so gofmt-only indentation
// shifts inside modified declarations stay calm context while real code and
// comment edits always surface.
func normalizeGoASTLine(s string) string {
	t := strings.TrimSpace(s)
	if t == "" || strings.HasPrefix(t, "//") || strings.HasPrefix(t, "/*") || strings.HasPrefix(t, "*") {
		return t
	}
	var b strings.Builder
	b.Grow(len(t))
	inSpace := false
	for i := 0; i < len(t); {
		ch := t[i]
		if ch == '/' && i+1 < len(t) && (t[i+1] == '/' || t[i+1] == '*') {
			if inSpace && b.Len() > 0 {
				b.WriteByte(' ')
			}
			b.WriteString(strings.TrimSpace(t[i:]))
			break
		}
		if ch == '"' || ch == '\'' || ch == '`' {
			if inSpace && b.Len() > 0 {
				b.WriteByte(' ')
				inSpace = false
			}
			q := ch
			b.WriteByte(ch)
			i++
			for i < len(t) {
				if q != '`' && t[i] == '\\' && i+1 < len(t) {
					b.WriteByte(t[i])
					b.WriteByte(t[i+1])
					i += 2
					continue
				}
				b.WriteByte(t[i])
				if t[i] == q {
					i++
					break
				}
				i++
			}
			continue
		}
		if ch == ' ' || ch == '\t' {
			inSpace = true
			i++
			continue
		}
		if inSpace && b.Len() > 0 {
			b.WriteByte(' ')
			inSpace = false
		}
		b.WriteByte(ch)
		i++
	}
	return b.String()
}

// extractNumberedGoLines pairs each declaration line with its 1-based file line
// number and normalized comparison text. When ignoreComments is true, pure-comment
// lines (// and /* ... */, tracked safely across multiline raw backtick strings)
// are omitted and trailing/inline comments are stripped from normalized code.
func extractNumberedGoLines(rawLines []string, startLine int, ignoreComments bool) []numberedGoLine {
	if len(rawLines) == 0 {
		return nil
	}
	out := make([]numberedGoLine, 0, len(rawLines))
	if !ignoreComments {
		for i, s := range rawLines {
			out = append(out, numberedGoLine{
				num:  startLine + i,
				text: s,
				norm: normalizeGoASTLine(s),
			})
		}
		return out
	}

	inRawString := false
	inBlockComment := false
	prevBlankCodeLine := false
	skippedCommentSinceLastLine := false

	for idx, s := range rawLines {
		hasCode := inRawString
		hasComment := inBlockComment
		var b strings.Builder
		b.Grow(len(s))
		inSpace := false

		for i := 0; i < len(s); {
			if inBlockComment {
				if s[i] == '*' && i+1 < len(s) && s[i+1] == '/' {
					inBlockComment = false
					inSpace = true
					i += 2
					continue
				}
				i++
				continue
			}
			if inRawString {
				b.WriteByte(s[i])
				if s[i] == '`' {
					inRawString = false
				}
				i++
				continue
			}
			ch := s[i]
			if ch == ' ' || ch == '\t' || ch == '\r' {
				inSpace = true
				i++
				continue
			}
			if ch == '/' && i+1 < len(s) {
				if s[i+1] == '/' {
					if !hasCode && isGoDirective(s[i:]) {
						hasCode = true
						b.WriteString(s[i:])
						break
					}
					hasComment = true
					break
				}
				if s[i+1] == '*' {
					hasComment = true
					inBlockComment = true
					inSpace = true
					i += 2
					continue
				}
			}
			if ch == '`' {
				hasCode = true
				if inSpace && b.Len() > 0 {
					b.WriteByte(' ')
					inSpace = false
				}
				b.WriteByte('`')
				inRawString = true
				i++
				continue
			}
			if ch == '"' || ch == '\'' {
				hasCode = true
				if inSpace && b.Len() > 0 {
					b.WriteByte(' ')
					inSpace = false
				}
				q := ch
				b.WriteByte(ch)
				i++
				for i < len(s) {
					if s[i] == '\\' && i+1 < len(s) {
						b.WriteByte(s[i])
						b.WriteByte(s[i+1])
						i += 2
						continue
					}
					b.WriteByte(s[i])
					if s[i] == q {
						i++
						break
					}
					i++
				}
				continue
			}
			hasCode = true
			if inSpace && b.Len() > 0 {
				b.WriteByte(' ')
				inSpace = false
			}
			b.WriteByte(ch)
			i++
		}

		if !hasCode && hasComment {
			skippedCommentSinceLastLine = true
			continue
		}
		isBlankCodeLine := !hasCode && !hasComment
		if isBlankCodeLine && prevBlankCodeLine && skippedCommentSinceLastLine {
			continue
		}
		prevBlankCodeLine = isBlankCodeLine
		skippedCommentSinceLastLine = false
		out = append(out, numberedGoLine{
			num:  startLine + idx,
			text: s,
			norm: b.String(),
		})
	}
	return out
}

// buildSourceDeclHunks aligns the real old/new source lines of a declaration
// (preserving real tabs, comments, and 1-based file line numbers) and splits
// disjoint change clusters into compact hunks with 2 context lines around each change.
func buildSourceDeclHunks(oldLines, newLines []string, oldStart, newStart int, suffix string) []changeset.Hunk {
	return buildSourceDeclHunksOpts(oldLines, newLines, oldStart, newStart, suffix, false)
}

func buildSourceDeclHunksOpts(oldLines, newLines []string, oldStart, newStart int, suffix string, ignoreComments bool) []changeset.Hunk {
	oldNum := extractNumberedGoLines(oldLines, oldStart, ignoreComments)
	newNum := extractNumberedGoLines(newLines, newStart, ignoreComments)
	var all []changeset.DiffLine
	switch {
	case len(oldNum) == 0 && len(newNum) == 0:
		return nil
	case len(oldNum) == 0:
		all = make([]changeset.DiffLine, len(newNum))
		for i, ln := range newNum {
			all[i] = changeset.DiffLine{Kind: changeset.LineAdd, NewNum: ln.num, Text: ln.text}
		}
	case len(newNum) == 0:
		all = make([]changeset.DiffLine, len(oldNum))
		for i, ln := range oldNum {
			all[i] = changeset.DiffLine{Kind: changeset.LineDelete, OldNum: ln.num, Text: ln.text}
		}
	default:
		prefix := 0
		for prefix < len(oldNum) && prefix < len(newNum) && oldNum[prefix].norm == newNum[prefix].norm {
			prefix++
		}
		oldEnd, newEnd := len(oldNum), len(newNum)
		for oldEnd > prefix && newEnd > prefix && oldNum[oldEnd-1].norm == newNum[newEnd-1].norm {
			oldEnd--
			newEnd--
		}
		for i := 0; i < prefix; i++ {
			all = append(all, changeset.DiffLine{
				Kind:   changeset.LineContext,
				OldNum: oldNum[i].num,
				NewNum: newNum[i].num,
				Text:   newNum[i].text,
			})
		}
		om, nm := oldNum[prefix:oldEnd], newNum[prefix:newEnd]
		const maxLCS = 350
		if len(om)*len(nm) > maxLCS*maxLCS {
			for _, ln := range om {
				all = append(all, changeset.DiffLine{Kind: changeset.LineDelete, OldNum: ln.num, Text: ln.text})
			}
			for _, ln := range nm {
				all = append(all, changeset.DiffLine{Kind: changeset.LineAdd, NewNum: ln.num, Text: ln.text})
			}
		} else {
			m, n := len(om), len(nm)
			stride := n + 1
			dp := make([]int, (m+1)*stride)
			for i := m - 1; i >= 0; i-- {
				for j := n - 1; j >= 0; j-- {
					if om[i].norm == nm[j].norm {
						dp[i*stride+j] = dp[(i+1)*stride+j+1] + 1
					} else if dp[(i+1)*stride+j] >= dp[i*stride+j+1] {
						dp[i*stride+j] = dp[(i+1)*stride+j]
					} else {
						dp[i*stride+j] = dp[i*stride+j+1]
					}
				}
			}
			oi, ni := 0, 0
			for oi < m && ni < n {
				if om[oi].norm == nm[ni].norm {
					all = append(all, changeset.DiffLine{
						Kind:   changeset.LineContext,
						OldNum: om[oi].num,
						NewNum: nm[ni].num,
						Text:   nm[ni].text,
					})
					oi++
					ni++
				} else if dp[(oi+1)*stride+ni] >= dp[oi*stride+ni+1] {
					all = append(all, changeset.DiffLine{Kind: changeset.LineDelete, OldNum: om[oi].num, Text: om[oi].text})
					oi++
				} else {
					all = append(all, changeset.DiffLine{Kind: changeset.LineAdd, NewNum: nm[ni].num, Text: nm[ni].text})
					ni++
				}
			}
			for oi < m {
				all = append(all, changeset.DiffLine{Kind: changeset.LineDelete, OldNum: om[oi].num, Text: om[oi].text})
				oi++
			}
			for ni < n {
				all = append(all, changeset.DiffLine{Kind: changeset.LineAdd, NewNum: nm[ni].num, Text: nm[ni].text})
				ni++
			}
		}
		for i := oldEnd; i < len(oldNum); i++ {
			delta := i - oldEnd
			all = append(all, changeset.DiffLine{
				Kind:   changeset.LineContext,
				OldNum: oldNum[i].num,
				NewNum: newNum[newEnd+delta].num,
				Text:   newNum[newEnd+delta].text,
			})
		}
	}
	return windowDiffLinesToHunks(all, suffix, 2)
}

func windowDiffLinesToHunks(all []changeset.DiffLine, suffix string, ctxLines int) []changeset.Hunk {
	type span struct{ s, e int }
	var wins []span
	for i, ln := range all {
		if ln.Kind == changeset.LineContext {
			continue
		}
		s := max(0, i-ctxLines)
		e := min(len(all), i+ctxLines+1)
		if len(wins) > 0 && s <= wins[len(wins)-1].e {
			wins[len(wins)-1].e = max(wins[len(wins)-1].e, e)
		} else {
			wins = append(wins, span{s: s, e: e})
		}
	}
	if len(wins) == 0 {
		return nil
	}
	out := make([]changeset.Hunk, 0, len(wins))
	for _, w := range wins {
		sub := make([]changeset.DiffLine, w.e-w.s)
		copy(sub, all[w.s:w.e])
		oStart, nStart, oCnt, nCnt := 0, 0, 0, 0
		for _, ln := range sub {
			if ln.Kind != changeset.LineAdd {
				if oStart == 0 && ln.OldNum > 0 {
					oStart = ln.OldNum
				}
				oCnt++
			}
			if ln.Kind != changeset.LineDelete {
				if nStart == 0 && ln.NewNum > 0 {
					nStart = ln.NewNum
				}
				nCnt++
			}
		}
		oldRange := "0,0"
		if oCnt > 0 {
			oldRange = fmt.Sprintf("%d,%d", oStart, oCnt)
		}
		newRange := "0,0"
		if nCnt > 0 {
			newRange = fmt.Sprintf("%d,%d", nStart, nCnt)
		}
		out = append(out, changeset.Hunk{
			Header:    fmt.Sprintf("@@ -%s +%s @@ %s", oldRange, newRange, suffix),
			OldStart:  oStart,
			OldCount:  oCnt,
			NewStart:  nStart,
			NewCount:  nCnt,
			Lines:     sub,
			SplitRows: BuildSplitRows(sub),
		})
	}
	return out
}

func diffFreeGoComments(oldFree, newFree []numberedGoLine) []changeset.Hunk {
	if len(oldFree) == 0 && len(newFree) == 0 {
		return nil
	}
	// Ignore free-comment reordering if the exact multiset of free comment lines is unchanged.
	if len(oldFree) == len(newFree) {
		counts := make(map[string]int, len(oldFree))
		for _, l := range oldFree {
			counts[l.norm]++
		}
		same := true
		for _, l := range newFree {
			counts[l.norm]--
			if counts[l.norm] < 0 {
				same = false
				break
			}
		}
		if same {
			return nil
		}
	}
	m, n := len(oldFree), len(newFree)
	const maxLCS = 300
	var all []changeset.DiffLine
	if m*n > maxLCS*maxLCS {
		for _, l := range oldFree {
			all = append(all, changeset.DiffLine{Kind: changeset.LineDelete, OldNum: l.num, Text: l.text})
		}
		for _, l := range newFree {
			all = append(all, changeset.DiffLine{Kind: changeset.LineAdd, NewNum: l.num, Text: l.text})
		}
	} else {
		stride := n + 1
		dp := make([]int, (m+1)*stride)
		for i := m - 1; i >= 0; i-- {
			for j := n - 1; j >= 0; j-- {
				if oldFree[i].norm == newFree[j].norm {
					dp[i*stride+j] = dp[(i+1)*stride+j+1] + 1
				} else if dp[(i+1)*stride+j] >= dp[i*stride+j+1] {
					dp[i*stride+j] = dp[(i+1)*stride+j]
				} else {
					dp[i*stride+j] = dp[i*stride+j+1]
				}
			}
		}
		oi, ni := 0, 0
		for oi < m && ni < n {
			if oldFree[oi].norm == newFree[ni].norm {
				oi++
				ni++
			} else if dp[(oi+1)*stride+ni] >= dp[oi*stride+ni+1] {
				all = append(all, changeset.DiffLine{Kind: changeset.LineDelete, OldNum: oldFree[oi].num, Text: oldFree[oi].text})
				oi++
			} else {
				all = append(all, changeset.DiffLine{Kind: changeset.LineAdd, NewNum: newFree[ni].num, Text: newFree[ni].text})
				ni++
			}
		}
		for oi < m {
			all = append(all, changeset.DiffLine{Kind: changeset.LineDelete, OldNum: oldFree[oi].num, Text: oldFree[oi].text})
			oi++
		}
		for ni < n {
			all = append(all, changeset.DiffLine{Kind: changeset.LineAdd, NewNum: newFree[ni].num, Text: newFree[ni].text})
			ni++
		}
	}
	return windowDiffLinesToHunks(all, "~ comments", 0)
}

// BuildJSONStructuralDiff compares two JSON documents semantically, ignoring
// whitespace and object key order, and emitting path-level structural diffs.
func BuildJSONStructuralDiff(entry changeset.FileEntry, oldSrc, newSrc []byte) (changeset.FileDiff, bool) {
	if entry.Status == changeset.StatusAdded || entry.Status == changeset.StatusDeleted || entry.Status == changeset.StatusUntracked {
		return changeset.FileDiff{}, false
	}
	if len(bytes.TrimSpace(oldSrc)) == 0 || len(bytes.TrimSpace(newSrc)) == 0 {
		return changeset.FileDiff{}, false
	}
	oldVal, okOld := parseJSONAny(oldSrc)
	newVal, okNew := parseJSONAny(newSrc)
	if !okOld || !okNew {
		return changeset.FileDiff{}, false
	}
	var lines []changeset.DiffLine
	adds, dels := 0, 0
	var walk func(path string, ov, nv any, hasO, hasN bool)
	walk = func(path string, ov, nv any, hasO, hasN bool) {
		if hasO && !hasN {
			dels++
			lines = append(lines, changeset.DiffLine{Kind: changeset.LineDelete, OldNum: dels, Text: formatJSONKV(path, ov)})
			return
		}
		if !hasO && hasN {
			adds++
			lines = append(lines, changeset.DiffLine{Kind: changeset.LineAdd, NewNum: adds, Text: formatJSONKV(path, nv)})
			return
		}
		om, oIsMap := ov.(map[string]any)
		nm, nIsMap := nv.(map[string]any)
		if oIsMap && nIsMap {
			keysM := make(map[string]struct{}, len(om)+len(nm))
			for k := range om {
				keysM[k] = struct{}{}
			}
			for k := range nm {
				keysM[k] = struct{}{}
			}
			keys := make([]string, 0, len(keysM))
			for k := range keysM {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, k := range keys {
				ov2, hO := om[k]
				nv2, hN := nm[k]
				walk(path+"."+k, ov2, nv2, hO, hN)
			}
			return
		}
		oa, oIsArr := ov.([]any)
		na, nIsArr := nv.([]any)
		if oIsArr && nIsArr {
			maxLen := len(oa)
			if len(na) > maxLen {
				maxLen = len(na)
			}
			for i := 0; i < maxLen; i++ {
				var ov2, nv2 any
				hO := i < len(oa)
				hN := i < len(na)
				if hO {
					ov2 = oa[i]
				}
				if hN {
					nv2 = na[i]
				}
				walk(fmt.Sprintf("%s[%d]", path, i), ov2, nv2, hO, hN)
			}
			return
		}
		os := formatJSONScalar(ov)
		ns := formatJSONScalar(nv)
		if os != ns {
			dels++
			adds++
			lines = append(lines,
				changeset.DiffLine{Kind: changeset.LineDelete, OldNum: dels, Text: path + ": " + os},
				changeset.DiffLine{Kind: changeset.LineAdd, NewNum: adds, Text: path + ": " + ns},
			)
		}
	}
	walk("$", oldVal, newVal, len(bytes.TrimSpace(oldSrc)) > 0, len(bytes.TrimSpace(newSrc)) > 0)

	var hunks []changeset.Hunk
	if len(lines) > 0 {
		hunks = []changeset.Hunk{{
			Header:    fmt.Sprintf("@@ -1,%d +1,%d @@ ~ json structure", dels, adds),
			OldStart:  1,
			OldCount:  dels,
			NewStart:  1,
			NewCount:  adds,
			Lines:     lines,
			SplitRows: BuildSplitRows(lines),
		}}
	}
	fd := changeset.FileDiff{
		Entry:  entry,
		Loaded: true,
		Hunks:  hunks,
	}
	fd.Entry.Added = adds
	fd.Entry.Deleted = dels
	return fd, true
}

func parseJSONAny(src []byte) (any, bool) {
	if len(bytes.TrimSpace(src)) == 0 {
		return nil, false
	}
	dec := json.NewDecoder(bytes.NewReader(src))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, false
	}
	var trailing any
	if err := dec.Decode(&trailing); err != io.EOF {
		return nil, false
	}
	return v, true
}

func formatJSONKV(path string, v any) string {
	return path + ": " + formatJSONScalar(v)
}

func formatJSONScalar(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return fmt.Sprint(v)
	}
	return string(b)
}
