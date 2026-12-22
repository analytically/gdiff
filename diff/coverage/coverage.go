// Package coverage parses Go and LCOV coverage profiles for diff overlays.
package coverage

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// State classifies one source line's execution status in a coverage profile.
type State byte

const (
	StateUnknown State = iota
	StateUncovered
	StateCovered
)

// Range is a covered or uncovered line range [StartLine, EndLine] (1-based, inclusive).
type Range struct {
	StartLine int
	EndLine   int
	Count     int
}

// Profile maps normalized repo-relative slash-separated paths to sorted statement/line ranges.
type Profile struct {
	Path      string
	Format    string // "go" or "lcov"
	Files     map[string][]Range
	ModTime   time.Time
	moduleDir string
}

const maxCoverageFileBytes = 64 << 20

// AutoDiscover looks for common coverage output files in repoDir (confined via os.OpenRoot,
// rejecting symlinks, non-regular files, and oversized files).
func AutoDiscover(repoDir string) (string, bool) {
	if repoDir == "" {
		return "", false
	}
	root, err := os.OpenRoot(repoDir)
	if err != nil {
		return "", false
	}
	defer func() { _ = root.Close() }()
	candidates := []string{
		"cover.out",
		"coverage.out",
		".gdiff/cover.out",
		"target/llvm-cov/lcov.info",
		".gdiff/lcov.info",
		"coverage/lcov.info",
		"lcov.info",
	}
	for _, rel := range candidates {
		localRel := filepath.FromSlash(rel)
		if info, err := root.Lstat(localRel); err == nil && info.Mode().IsRegular() && info.Size() > 0 && info.Size() <= maxCoverageFileBytes {
			return filepath.Join(repoDir, localRel), true
		}
	}
	return "", false
}

// LoadFile parses a Go coverprofile or LCOV file and normalizes file paths relative to repoDir.
func LoadFile(path, repoDir string) (*Profile, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	var modTime time.Time
	if info, err := f.Stat(); err == nil {
		if !info.Mode().IsRegular() || info.Size() > maxCoverageFileBytes {
			return nil, os.ErrInvalid
		}
		modTime = info.ModTime()
	}

	absRepo := repoDir
	if repoDir != "" {
		if real, err := filepath.EvalSymlinks(repoDir); err == nil {
			absRepo = real
		} else if abs, err := filepath.Abs(repoDir); err == nil {
			absRepo = abs
		}
	}
	modPrefix := readGoModulePrefix(absRepo)
	p := &Profile{
		Path:      path,
		Files:     make(map[string][]Range),
		ModTime:   modTime,
		moduleDir: modPrefix,
	}

	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	first := true
	lcovFile := ""
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		if first {
			first = false
			if strings.HasPrefix(line, "mode:") {
				p.Format = "go"
				continue
			}
			if strings.HasPrefix(line, "TN:") || strings.HasPrefix(line, "SF:") {
				p.Format = "lcov"
			}
		}

		if p.Format == "lcov" || strings.HasPrefix(line, "SF:") || strings.HasPrefix(line, "DA:") || line == "end_of_record" {
			p.Format = "lcov"
			switch {
			case strings.HasPrefix(line, "SF:"):
				lcovFile = normalizePath(strings.TrimPrefix(line, "SF:"), absRepo, modPrefix)
			case strings.HasPrefix(line, "DA:") && lcovFile != "":
				parts := strings.Split(strings.TrimPrefix(line, "DA:"), ",")
				if len(parts) >= 2 {
					ln, err1 := strconv.Atoi(parts[0])
					cnt, err2 := strconv.Atoi(parts[1])
					if err1 == nil && err2 == nil && ln > 0 {
						p.Files[lcovFile] = append(p.Files[lcovFile], Range{StartLine: ln, EndLine: ln, Count: cnt})
					}
				}
			case line == "end_of_record":
				lcovFile = ""
			}
			continue
		}

		// Go coverprofile line: file.go:startLine.col,endLine.col numStmts count
		fields := strings.Fields(line)
		if len(fields) < 3 {
			continue
		}
		p.Format = "go"
		count, err := strconv.Atoi(fields[2])
		if err != nil {
			continue
		}
		colon := strings.LastIndexByte(fields[0], ':')
		if colon < 0 {
			continue
		}
		filePath := normalizePath(fields[0][:colon], absRepo, modPrefix)
		span := fields[0][colon+1:]
		startStr, endStr, ok := strings.Cut(span, ",")
		if !ok {
			continue
		}
		startLine := parseLineNumber(startStr)
		endLine := parseLineNumber(endStr)
		if startLine <= 0 || endLine < startLine {
			continue
		}
		p.Files[filePath] = append(p.Files[filePath], Range{StartLine: startLine, EndLine: endLine, Count: count})
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	if p.Format == "" {
		return nil, fmt.Errorf("unrecognized coverage format in %s", path)
	}
	for k := range p.Files {
		rs := p.Files[k]
		sort.Slice(rs, func(i, j int) bool {
			if rs[i].StartLine != rs[j].StartLine {
				return rs[i].StartLine < rs[j].StartLine
			}
			return rs[i].EndLine < rs[j].EndLine
		})
		p.Files[k] = rs
	}
	return p, nil
}

// IsFileStale reports whether the source file on disk is newer than this coverage profile.
func (p *Profile) IsFileStale(absPath string) bool {
	if p == nil || p.ModTime.IsZero() || absPath == "" {
		return false
	}
	info, err := os.Stat(absPath)
	if err != nil {
		return false
	}
	return info.ModTime().After(p.ModTime.Add(time.Second))
}

// LineState returns the coverage state for line (1-based) in repo-relative filePath.
func (p *Profile) LineState(filePath string, line int) State {
	if p == nil || line <= 0 {
		return StateUnknown
	}
	rs, ok := p.lookup(filePath)
	if !ok || len(rs) == 0 {
		return StateUnknown
	}
	state := StateUnknown
	for _, r := range rs {
		if r.StartLine > line {
			break
		}
		if r.EndLine < line {
			continue
		}
		if r.Count > 0 {
			return StateCovered
		}
		state = StateUncovered
	}
	return state
}

// FileDiffCoverage returns (covered, executable) counts across the supplied new-side line numbers.
func (p *Profile) FileDiffCoverage(filePath string, addedLines []int) (covered, total int) {
	if p == nil || len(addedLines) == 0 {
		return 0, 0
	}
	if _, ok := p.lookup(filePath); !ok {
		return 0, 0
	}
	for _, ln := range addedLines {
		switch p.LineState(filePath, ln) {
		case StateCovered:
			covered++
			total++
		case StateUncovered:
			total++
		}
	}
	return covered, total
}

// UncoveredRanges returns compact human-readable line ranges (e.g. "12-15", "21").
func (p *Profile) UncoveredRanges(filePath string, addedLines []int) []string {
	if p == nil || len(addedLines) == 0 {
		return nil
	}
	var uncov []int
	for _, ln := range addedLines {
		if p.LineState(filePath, ln) == StateUncovered {
			uncov = append(uncov, ln)
		}
	}
	if len(uncov) == 0 {
		return nil
	}
	sort.Ints(uncov)
	var out []string
	start, prev := uncov[0], uncov[0]
	for _, ln := range uncov[1:] {
		if ln == prev || ln == prev+1 {
			prev = ln
			continue
		}
		out = append(out, formatLineRange(start, prev))
		start, prev = ln, ln
	}
	out = append(out, formatLineRange(start, prev))
	return out
}

func (p *Profile) lookup(filePath string) ([]Range, bool) {
	clean := strings.TrimPrefix(filepath.ToSlash(filePath), "./")
	if rs, ok := p.Files[clean]; ok {
		return rs, true
	}
	// Fallback suffix match ONLY against unstripped module-qualified profile keys
	// (e.g. "github.com/org/repo/sub/foo.go" when repoDir lacked a root go.mod),
	// requiring at least one directory component in clean or a domain-prefixed key
	// and an unambiguous match so root/sibling filenames never cross-contaminate.
	if !strings.Contains(clean, "/") && p.moduleDir != "" {
		return nil, false
	}
	suffix := "/" + clean
	var matched []Range
	matches := 0
	for k, rs := range p.Files {
		if !strings.HasSuffix(k, suffix) {
			continue
		}
		prefix := strings.TrimSuffix(k, suffix)
		firstSeg, _, _ := strings.Cut(prefix, "/")
		if !strings.Contains(clean, "/") && !strings.Contains(firstSeg, ".") {
			continue
		}
		matched = rs
		matches++
		if matches > 1 {
			return nil, false
		}
	}
	if matches == 1 {
		return matched, true
	}
	return nil, false
}

func formatLineRange(a, b int) string {
	if a == b {
		return strconv.Itoa(a)
	}
	return strconv.Itoa(a) + "-" + strconv.Itoa(b)
}

func parseLineNumber(pos string) int {
	lnStr, _, _ := strings.Cut(pos, ".")
	n, _ := strconv.Atoi(lnStr)
	return n
}

func normalizePath(raw, repoDir, modPrefix string) string {
	s := filepath.ToSlash(raw)
	if modPrefix != "" && strings.HasPrefix(s, modPrefix+"/") {
		return strings.TrimPrefix(s, modPrefix+"/")
	}
	if repoDir != "" && filepath.IsAbs(raw) {
		cand := raw
		if real, err := filepath.EvalSymlinks(raw); err == nil {
			cand = real
		}
		if rel, err := filepath.Rel(repoDir, cand); err == nil {
			relSlash := filepath.ToSlash(rel)
			if relSlash != ".." && !strings.HasPrefix(relSlash, "../") {
				return relSlash
			}
		}
	}
	return strings.TrimPrefix(strings.TrimPrefix(s, "./"), "/")
}

func readGoModulePrefix(repoDir string) string {
	if repoDir == "" {
		return ""
	}
	data, err := os.ReadFile(filepath.Join(repoDir, "go.mod"))
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(data), "\n") {
		if idx := strings.Index(line, "//"); idx >= 0 {
			line = line[:idx]
		}
		fields := strings.Fields(line)
		if len(fields) >= 2 && fields[0] == "module" {
			return strings.Trim(fields[1], `"`)
		}
	}
	return ""
}
