// Package diff parses unified diffs and computes word and structural AST diffs.
package diff

import (
	"bytes"
	"strconv"
	"strings"

	"github.com/analytically/gdiff/core/changeset"
	"github.com/analytically/gdiff/core/linguist"
)

// ParsedFile is a parsed unified diff section with its header paths and hunks.
type ParsedFile struct {
	OldPath string
	NewPath string
	Hunks   []changeset.Hunk
	Binary  bool
	Status  changeset.ChangeStatus
}

// Slice describes byte bounds of one file's diff inside a multi-file patch.
type Slice struct {
	Offset int
	Length int
	Entry  changeset.FileEntry
}

// IndexPatch scans a unified patch once to locate file boundaries and stats without
// parsing all hunk lines into Go structs.
func IndexPatch(data []byte) []Slice {
	if len(data) == 0 {
		return nil
	}
	var slices []Slice
	start := -1
	inHeader := false
	inHunk := false
	remOld, remNew := 0, 0
	var cur Slice

	flush := func(end int) {
		if start < 0 {
			return
		}
		cur.Offset = start
		cur.Length = end - start
		cur.Entry.Index = len(slices)
		cur.Entry.PatchOffset = start
		cur.Entry.PatchLength = cur.Length
		if cur.Entry.Path == "" {
			cur.Entry.Path = cur.Entry.OldPath
		}
		if !cur.Entry.Binary && linguist.IsBinaryPath(cur.Entry.Path) {
			cur.Entry.Binary = true
		}
		if cur.Entry.Binary {
			cur.Entry.Added = 0
			cur.Entry.Deleted = 0
		}
		slices = append(slices, cur)
	}

	pos := 0
	isGitHeader := false
	for pos < len(data) {
		lineEnd := bytes.IndexByte(data[pos:], '\n')
		var line []byte
		nextPos := len(data)
		if lineEnd >= 0 {
			line = data[pos : pos+lineEnd]
			nextPos = pos + lineEnd + 1
		} else {
			line = data[pos:]
		}
		line = bytes.TrimSuffix(line, []byte{'\r'})

		if bytes.HasPrefix(line, []byte("diff --git ")) {
			flush(pos)
			start = pos
			inHeader = true
			isGitHeader = true
			inHunk = false
			remOld, remNew = 0, 0
			cur = Slice{}
			oldP, newP := parseDiffGitPaths(string(line))
			cur.Entry.OldPath = oldP
			cur.Entry.Path = newP
			cur.Entry.Status = changeset.StatusModified
		} else if (start < 0 || (!inHeader && !inHunk)) && bytes.HasPrefix(line, []byte("--- ")) {
			// Plain unified diff without "diff --git" header (single or multi-file).
			flush(pos)
			start = pos
			inHeader = true
			isGitHeader = false
			inHunk = false
			remOld, remNew = 0, 0
			cur = Slice{}
			cur.Entry.Status = changeset.StatusModified
			p := stripDiffPrefix(string(line[4:]))
			if p != "/dev/null" {
				cur.Entry.OldPath = p
			} else {
				cur.Entry.Status = changeset.StatusAdded
			}
		} else if start >= 0 {
			switch {
			case bytes.HasPrefix(line, []byte("@@ ")):
				inHeader = false
				if _, oc, _, nc, ok := parseHunkHeader(line); ok {
					inHunk = oc > 0 || nc > 0
					remOld, remNew = oc, nc
				} else {
					inHunk = true
					remOld, remNew = 1<<30, 1<<30
				}
			case inHeader && bytes.HasPrefix(line, []byte("new file mode ")):
				cur.Entry.Status = changeset.StatusAdded
			case inHeader && bytes.HasPrefix(line, []byte("deleted file mode ")):
				cur.Entry.Status = changeset.StatusDeleted
			case inHeader && bytes.HasPrefix(line, []byte("rename from ")):
				cur.Entry.Status = changeset.StatusRenamed
				cur.Entry.OldPath = unquotePath(string(line[12:]))
			case inHeader && bytes.HasPrefix(line, []byte("rename to ")):
				cur.Entry.Status = changeset.StatusRenamed
				cur.Entry.Path = unquotePath(string(line[10:]))
			case inHeader && bytes.HasPrefix(line, []byte("copy from ")):
				cur.Entry.Status = changeset.StatusCopied
				cur.Entry.OldPath = unquotePath(string(line[10:]))
			case inHeader && bytes.HasPrefix(line, []byte("copy to ")):
				cur.Entry.Status = changeset.StatusCopied
				cur.Entry.Path = unquotePath(string(line[8:]))
			case inHeader && bytes.HasPrefix(line, []byte("Binary files ")) || (inHeader && bytes.Equal(line, []byte("GIT binary patch"))):
				cur.Entry.Binary = true
			case inHeader && bytes.HasPrefix(line, []byte("--- ")):
				p := stripDiffPrefixMode(string(line[4:]), isGitHeader)
				if p != "/dev/null" {
					cur.Entry.OldPath = p
				}
			case inHeader && bytes.HasPrefix(line, []byte("+++ ")):
				p := stripDiffPrefixMode(string(line[4:]), isGitHeader)
				if p != "/dev/null" {
					cur.Entry.Path = p
				} else if cur.Entry.Status == changeset.StatusModified {
					cur.Entry.Status = changeset.StatusDeleted
				}
			case inHunk:
				if len(line) == 0 {
					if remOld > 0 && remNew > 0 {
						remOld--
						remNew--
					} else {
						inHunk = false
					}
				} else {
					switch line[0] {
					case ' ':
						if remOld > 0 && remNew > 0 {
							remOld--
							remNew--
						} else {
							inHunk = false
						}
					case '+':
						if remNew > 0 {
							cur.Entry.Added++
							remNew--
						} else {
							inHunk = false
						}
					case '-':
						if remOld > 0 {
							cur.Entry.Deleted++
							remOld--
						} else {
							inHunk = false
						}
					case '\\':
						// "\ No newline at end of file"
					default:
						inHunk = false
					}
				}
				if remOld <= 0 && remNew <= 0 {
					inHunk = false
				}
			}
		}
		pos = nextPos
	}
	flush(len(data))
	return slices
}

// ParseSingleFile parses a unified diff payload for a single file into Hunks.
func ParseSingleFile(data []byte, entry changeset.FileEntry) changeset.FileDiff {
	return ParseSingleFileOpts(data, entry, true)
}

// ParseSingleFileOpts parses a unified diff payload for a single file into Hunks,
// optionally skipping eager SplitRows generation when the caller displays unified mode.
func ParseSingleFileOpts(data []byte, entry changeset.FileEntry, buildSplitRows bool) changeset.FileDiff {
	if !entry.Binary && linguist.IsBinaryPath(entry.Path) {
		entry.Binary = true
		entry.Added = 0
		entry.Deleted = 0
	}
	out := changeset.FileDiff{
		Entry:  entry,
		Binary: entry.Binary,
		Loaded: true,
	}
	if entry.Binary || len(data) == 0 {
		return out
	}
	// Convert the single-file slice to one immutable string so each parsed
	// DiffLine slices into it instead of heap-allocating per line.
	dataStr := string(data)

	var curHunk changeset.Hunk
	hasHunk := false
	oldLine := 0
	newLine := 0
	remOld, remNew := 0, 0
	inHunk := false
	seenFileHeader := false

	pos := 0
	for pos < len(dataStr) {
		lineEnd := strings.IndexByte(dataStr[pos:], '\n')
		rawStart := pos
		rawEnd := len(dataStr)
		nextPos := len(dataStr)
		if lineEnd >= 0 {
			rawEnd = pos + lineEnd
			nextPos = rawEnd + 1
		}
		if rawEnd > rawStart && dataStr[rawEnd-1] == '\r' {
			rawEnd--
		}
		raw := dataStr[rawStart:rawEnd]

		if strings.HasPrefix(raw, "diff --git ") {
			if seenFileHeader {
				break
			}
			seenFileHeader = true
			pos = nextPos
			continue
		}

		if strings.HasPrefix(raw, "@@ ") {
			if hasHunk {
				if buildSplitRows {
					curHunk.SplitRows = BuildSplitRows(curHunk.Lines)
				}
				out.Hunks = append(out.Hunks, curHunk)
				hasHunk = false
			}
			oldStart, oldCount, newStart, newCount, ok := parseHunkHeader(data[rawStart:rawEnd])
			if !ok {
				inHunk = false
				pos = nextPos
				continue
			}
			oldLine = oldStart
			newLine = newStart
			remOld = oldCount
			remNew = newCount
			inHunk = oldCount > 0 || newCount > 0
			lineCap := oldCount + newCount
			if lineCap < 0 {
				lineCap = 0
			} else if lineCap > 1<<16 {
				lineCap = 1 << 16
			}
			curHunk = changeset.Hunk{
				Header:   raw,
				OldStart: oldStart,
				OldCount: oldCount,
				NewStart: newStart,
				NewCount: newCount,
				Lines:    make([]changeset.DiffLine, 0, lineCap),
			}
			hasHunk = true
			pos = nextPos
			continue
		}

		if !inHunk {
			if !hasHunk && len(out.Hunks) == 0 &&
				(strings.HasPrefix(raw, "Binary files ") || raw == "GIT binary patch") {
				out.Binary = true
				out.Entry.Binary = true
				return out
			}
			pos = nextPos
			continue
		}

		if len(raw) == 0 {
			if remOld > 0 && remNew > 0 {
				// Empty context line (trailing space stripped by some patch generators).
				curHunk.Lines = append(curHunk.Lines, changeset.DiffLine{
					Kind:   changeset.LineContext,
					OldNum: oldLine,
					NewNum: newLine,
				})
				oldLine++
				newLine++
				remOld--
				remNew--
			} else {
				inHunk = false
			}
			pos = nextPos
			continue
		}

		switch raw[0] {
		case ' ':
			if remOld > 0 && remNew > 0 {
				curHunk.Lines = append(curHunk.Lines, changeset.DiffLine{
					Kind:   changeset.LineContext,
					OldNum: oldLine,
					NewNum: newLine,
					Text:   raw[1:],
				})
				oldLine++
				newLine++
				remOld--
				remNew--
			} else {
				inHunk = false
			}
		case '+':
			if remNew > 0 {
				curHunk.Lines = append(curHunk.Lines, changeset.DiffLine{
					Kind:   changeset.LineAdd,
					NewNum: newLine,
					Text:   raw[1:],
				})
				newLine++
				remNew--
			} else {
				inHunk = false
			}
		case '-':
			if remOld > 0 {
				curHunk.Lines = append(curHunk.Lines, changeset.DiffLine{
					Kind:   changeset.LineDelete,
					OldNum: oldLine,
					Text:   raw[1:],
				})
				oldLine++
				remOld--
			} else {
				inHunk = false
			}
		case '\\':
			if raw == "\\ No newline at end of file" && len(curHunk.Lines) > 0 {
				curHunk.Lines[len(curHunk.Lines)-1].NoNewline = true
			}
		default:
			inHunk = false
		}
		pos = nextPos
	}

	if hasHunk {
		if buildSplitRows {
			curHunk.SplitRows = BuildSplitRows(curHunk.Lines)
		}
		out.Hunks = append(out.Hunks, curHunk)
	}
	// Catch extensionless PDFs (e.g. ReportLab ASCII %PDF-1.4 files without NUL bytes).
	if len(out.Hunks) > 0 && (out.Hunks[0].NewStart <= 1 || out.Hunks[0].OldStart <= 1) && len(out.Hunks[0].Lines) > 0 {
		first := strings.TrimPrefix(out.Hunks[0].Lines[0].Text, "\xef\xbb\xbf")
		if strings.HasPrefix(first, "%PDF-") {
			out.Binary = true
			out.Entry.Binary = true
			out.Entry.Added = 0
			out.Entry.Deleted = 0
			out.Hunks = nil
			return out
		}
	}
	// Keep Added/Deleted accurate after incremental watch reloads.
	if len(out.Hunks) > 0 {
		added, deleted := 0, 0
		for i := range out.Hunks {
			for _, ln := range out.Hunks[i].Lines {
				switch ln.Kind {
				case changeset.LineAdd:
					added++
				case changeset.LineDelete:
					deleted++
				}
			}
		}
		out.Entry.Added = added
		out.Entry.Deleted = deleted
	}
	return out
}

// BuildSplitRows pairs contiguous delete and add runs side by side.
func BuildSplitRows(lines []changeset.DiffLine) []changeset.SplitRow {
	rows := make([]changeset.SplitRow, 0, len(lines))
	i := 0
	for i < len(lines) {
		ln := lines[i]
		if ln.Kind == changeset.LineContext {
			rows = append(rows, changeset.SplitRow{
				HasOld:       true,
				OldKind:      changeset.LineContext,
				OldNum:       ln.OldNum,
				OldText:      ln.Text,
				OldNoNewline: ln.NoNewline,
				HasNew:       true,
				NewKind:      changeset.LineContext,
				NewNum:       ln.NewNum,
				NewText:      ln.Text,
				NewNoNewline: ln.NoNewline,
			})
			i++
			continue
		}

		delStart := i
		for i < len(lines) && lines[i].Kind == changeset.LineDelete {
			i++
		}
		delEnd := i

		addStart := i
		for i < len(lines) && lines[i].Kind == changeset.LineAdd {
			i++
		}
		addEnd := i

		delCount := delEnd - delStart
		addCount := addEnd - addStart
		pairs := delCount
		if addCount > pairs {
			pairs = addCount
		}
		for k := 0; k < pairs; k++ {
			var r changeset.SplitRow
			if k < delCount {
				dl := lines[delStart+k]
				r.HasOld = true
				r.OldKind = changeset.LineDelete
				r.OldNum = dl.OldNum
				r.OldText = dl.Text
				r.OldNoNewline = dl.NoNewline
				r.OldASTSpans = dl.ASTSpans
				r.OldASTSuppressed = dl.ASTSuppressed
			}
			if k < addCount {
				al := lines[addStart+k]
				r.HasNew = true
				r.NewKind = changeset.LineAdd
				r.NewNum = al.NewNum
				r.NewText = al.Text
				r.NewNoNewline = al.NoNewline
				r.NewASTSpans = al.ASTSpans
				r.NewASTSuppressed = al.ASTSuppressed
			}
			r.Paired = r.HasOld && r.HasNew
			rows = append(rows, r)
		}
	}
	return rows
}

// BuildUntrackedDiff turns raw file content into a synthetic single-hunk Added FileDiff.
func BuildUntrackedDiff(entry changeset.FileEntry, content []byte) changeset.FileDiff {
	out := changeset.FileDiff{
		Entry:  entry,
		Loaded: true,
	}
	if len(content) == 0 {
		return out
	}
	lines := bytes.Split(content, []byte{'\n'})
	if len(lines) > 0 && len(lines[len(lines)-1]) == 0 {
		lines = lines[:len(lines)-1]
	}
	hunk := changeset.Hunk{
		Header:   "@@ -0,0 +1," + strconv.Itoa(len(lines)) + " @@",
		OldStart: 0,
		OldCount: 0,
		NewStart: 1,
		NewCount: len(lines),
		Lines:    make([]changeset.DiffLine, 0, len(lines)),
	}
	for i, raw := range lines {
		raw = bytes.TrimSuffix(raw, []byte{'\r'})
		hunk.Lines = append(hunk.Lines, changeset.DiffLine{
			Kind:      changeset.LineAdd,
			NewNum:    i + 1,
			Text:      string(raw),
			NoNewline: i == len(lines)-1 && content[len(content)-1] != '\n',
		})
	}
	hunk.SplitRows = BuildSplitRows(hunk.Lines)
	out.Entry.Added = len(lines)
	out.Entry.Deleted = 0
	out.Hunks = []changeset.Hunk{hunk}
	return out
}

func parseHunkHeader(raw []byte) (oldStart, oldCount, newStart, newCount int, ok bool) {
	// Format: @@ -oldStart[,oldCount] +newStart[,newCount] @@ ...
	if !bytes.HasPrefix(raw, []byte("@@ -")) {
		return 0, 0, 0, 0, false
	}
	rest := raw[4:]
	end := bytes.Index(rest, []byte(" @@"))
	if end < 0 {
		return 0, 0, 0, 0, false
	}
	hdr := rest[:end]
	sp := bytes.IndexByte(hdr, ' ')
	if sp < 0 || sp+2 >= len(hdr) || hdr[sp+1] != '+' {
		return 0, 0, 0, 0, false
	}
	oldStart, oldCount, ok = parseRange(hdr[:sp])
	if !ok {
		return 0, 0, 0, 0, false
	}
	newStart, newCount, ok = parseRange(hdr[sp+2:])
	if !ok {
		return 0, 0, 0, 0, false
	}
	return oldStart, oldCount, newStart, newCount, true
}

func parseUintBytes(b []byte) (int, bool) {
	if len(b) == 0 {
		return 0, false
	}
	n := 0
	for _, c := range b {
		if c < '0' || c > '9' {
			return 0, false
		}
		if n > 1<<28 {
			return 0, false
		}
		n = n*10 + int(c-'0')
	}
	return n, true
}

func parseRange(b []byte) (start, count int, ok bool) {
	if idx := bytes.IndexByte(b, ','); idx >= 0 {
		s, ok1 := parseUintBytes(b[:idx])
		c, ok2 := parseUintBytes(b[idx+1:])
		if !ok1 || !ok2 {
			return 0, 0, false
		}
		return s, c, true
	}
	s, ok := parseUintBytes(b)
	if !ok {
		return 0, 0, false
	}
	return s, 1, true
}

func isGitMnemonicPrefix(s string) bool {
	if len(s) < 2 || s[1] != '/' {
		return false
	}
	switch s[0] {
	case 'a', 'b', 'c', 'i', 'w', 'o':
		return true
	}
	return false
}

func parseDiffGitPaths(line string) (oldPath, newPath string) {
	rest := strings.TrimPrefix(line, "diff --git ")
	// Exact symmetric midpoint check ("<p1>/<p> <p2>/<p>") handles paths containing " b/" (e.g. "dir b/icon.png").
	if isGitMnemonicPrefix(rest) && len(rest) >= 5 && len(rest)%2 == 1 {
		mid := (len(rest) - 1) / 2
		if rest[mid] == ' ' && isGitMnemonicPrefix(rest[mid+1:]) && rest[2:mid] == rest[mid+3:] {
			return rest[2:mid], rest[mid+3:]
		}
	}
	if isGitMnemonicPrefix(rest) {
		for _, sep := range []string{" b/", " w/", " c/", " i/", " o/"} {
			if idx := strings.Index(rest, sep); idx >= 0 {
				return rest[2:idx], rest[idx+3:]
			}
		}
	}
	// Fallback for quoted paths.
	parts := splitTwoPaths(rest)
	return stripDiffPrefixMode(parts[0], true), stripDiffPrefixMode(parts[1], true)
}

func splitTwoPaths(s string) [2]string {
	var out [2]string
	idx := 0
	for p := 0; p < 2 && idx < len(s); p++ {
		for idx < len(s) && s[idx] == ' ' {
			idx++
		}
		if idx >= len(s) {
			break
		}
		if s[idx] == '"' {
			start := idx
			idx++
			for idx < len(s) {
				if s[idx] == '\\' && idx+1 < len(s) {
					idx += 2
					continue
				}
				if s[idx] == '"' {
					idx++
					break
				}
				idx++
			}
			out[p] = s[start:idx]
		} else {
			start := idx
			for idx < len(s) && s[idx] != ' ' {
				idx++
			}
			out[p] = s[start:idx]
		}
	}
	return out
}

func stripDiffPrefix(p string) string {
	return stripDiffPrefixMode(p, false)
}

func stripDiffPrefixMode(p string, allowMnemonic bool) string {
	p = unquotePath(p)
	if idx := strings.IndexByte(p, '\t'); idx >= 0 {
		p = p[:idx]
	}
	if p == "/dev/null" {
		return p
	}
	if allowMnemonic {
		if isGitMnemonicPrefix(p) {
			return p[2:]
		}
	} else if strings.HasPrefix(p, "a/") || strings.HasPrefix(p, "b/") {
		return p[2:]
	}
	return p
}

func unquotePath(p string) string {
	if len(p) >= 2 && p[0] == '"' && p[len(p)-1] == '"' {
		if u, err := strconv.Unquote(p); err == nil {
			return u
		}
	}
	return p
}
