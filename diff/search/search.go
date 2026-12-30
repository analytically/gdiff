// Package search finds matches across modified files and loaded diffs.
package search

import (
	"bufio"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/analytically/gdiff/core/changeset"
)

// Scope selects whether to search changed files, the full repository, or commit history.
type Scope byte

const (
	ScopeModified Scope = iota
	ScopeRepo
	ScopeCommits
)

func (s Scope) String() string {
	switch s {
	case ScopeRepo:
		return "repo"
	case ScopeCommits:
		return "commits"
	default:
		return "modified"
	}
}

// Match represents one search hit.
type Match struct {
	File       string
	Line       int
	Col        int
	Text       string
	Modified   bool
	OldSide    bool   // true when hit is on a deleted (-) diff line (Line == OldNum)
	CommitHash string // non-empty for ScopeCommits hits
	CommitMeta bool   // true when hit is in the active commit's message/author/SHA
}

// IndexCaseFold returns the byte index of query in text matched case-insensitively,
// or -1 if absent. Matches the on-screen yellow highlight behavior in tui/render.go.
func IndexCaseFold(text, query string) int {
	if query == "" {
		return 0
	}
	return indexSmartCaseBytes(text, query, false)
}

// SearchDiffsCaseFold scans loaded diffs case-insensitively (matching terminal Cmd+F
// and gdiff's on-screen yellow search highlight spans).
func SearchDiffsCaseFold(query string, modSet map[string]bool, diffs []changeset.FileDiff, maxResults int) []Match {
	q := strings.TrimSpace(query)
	if q == "" || maxResults <= 0 {
		return nil
	}
	return searchInMemoryWithCase(q, modSet, diffs, maxResults, false, false)
}

// IndexSmartCase returns the byte index of query in text using smart-case
// (case-insensitive unless query contains an uppercase letter), or -1 if absent.
func IndexSmartCase(text, query string) int {
	if query == "" {
		return 0
	}
	return indexSmartCaseBytes(text, query, hasUpperRune(query))
}

// HasRipgrep reports whether `rg` is available on PATH.
func HasRipgrep() bool {
	_, err := exec.LookPath("rg")
	return err == nil
}

// Run executes a fast fixed-string smart-case search using ripgrep when available,
// falling back to scanning loaded diffs in memory.
func Run(ctx context.Context, repoDir, query string, scope Scope, modifiedPaths []string, diffs []changeset.FileDiff, maxResults int) ([]Match, string) {
	return RunAtRef(ctx, repoDir, "", query, scope, modifiedPaths, diffs, maxResults)
}

// RunAtRef behaves like Run, but when gitRef is non-empty and scope is ScopeRepo,
// it searches the exact Git tree at gitRef via `git grep` instead of the working tree on disk.
func RunAtRef(ctx context.Context, repoDir, gitRef, query string, scope Scope, modifiedPaths []string, diffs []changeset.FileDiff, maxResults int) ([]Match, string) {
	q := strings.TrimSpace(query)
	if q == "" {
		return nil, ""
	}
	if maxResults <= 0 {
		maxResults = 100
	}
	modSet := make(map[string]bool, len(modifiedPaths))
	for _, p := range modifiedPaths {
		modSet[filepath.ToSlash(p)] = true
	}

	trimmedRef := strings.TrimSpace(gitRef)
	if scope == ScopeRepo && repoDir != "" && trimmedRef != "" && !strings.HasPrefix(trimmedRef, "-") {
		if matches, err := runGitGrepRef(ctx, repoDir, trimmedRef, q, modSet, maxResults); err == nil {
			return matches, "git"
		}
		if ctx.Err() != nil {
			return nil, "git"
		}
	}

	if repoDir != "" && HasRipgrep() {
		if scope == ScopeModified && len(modifiedPaths) == 0 {
			return nil, "rg"
		}
		matches, err := runRipgrep(ctx, repoDir, q, scope, modifiedPaths, modSet, maxResults)
		if err == nil {
			if scope == ScopeModified && len(diffs) > 0 && len(matches) < maxResults {
				delHits := searchInMemoryFiltered(q, modSet, diffs, maxResults-len(matches), true)
				matches = append(matches, delHits...)
			}
			return matches, "rg"
		}
		if ctx.Err() != nil {
			return nil, "rg"
		}
	}
	return searchInMemory(q, modSet, diffs, maxResults), "mem"
}

func runRipgrep(ctx context.Context, repoDir, query string, scope Scope, modifiedPaths []string, modSet map[string]bool, maxResults int) ([]Match, error) {
	args := []string{
		"--no-config",
		"--line-number",
		"--column",
		"--no-heading",
		"--color=never",
		"--smart-case",
		"--fixed-strings",
		"--hidden",
		"--glob=!.git",
		"--max-count=20",
		"--max-filesize=2M",
		"--with-filename",
		"-e", query,
		"--",
	}
	if scope == ScopeModified {
		// Cap argv length cleanly for very large diffs (fall back to repo + modSet filter above 250 paths).
		if len(modifiedPaths) <= 250 {
			root, err := os.OpenRoot(repoDir)
			if err != nil {
				return nil, err
			}
			for _, p := range modifiedPaths {
				clean := filepath.Clean(p)
				if clean == "." || clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) || filepath.IsAbs(clean) {
					continue
				}
				// Reject symlinks and non-regular files (FIFOs/devices) before passing explicit CLI paths to rg.
				if info, err := root.Lstat(clean); err == nil && info.Mode().IsRegular() {
					args = append(args, clean)
				}
			}
			_ = root.Close()
			if len(args) > 0 && args[len(args)-1] == "--" {
				return nil, nil
			}
		} else {
			args = append(args, ".")
		}
	} else {
		args = append(args, ".")
	}

	cmd := exec.CommandContext(ctx, "rg", args...)
	cmd.Dir = repoDir
	return collectMatches(cmd, "", modSet, scope == ScopeModified && len(modifiedPaths) > 250, maxResults)
}

func runGitGrepRef(ctx context.Context, repoDir, gitRef, query string, modSet map[string]bool, maxResults int) ([]Match, error) {
	args := []string{
		"--no-optional-locks",
		"grep",
		"--no-color",
		"-n",
		"--column",
		"-I",
		"-F",
		"--max-depth", "-1",
	}
	if !hasUpperRune(query) {
		args = append(args, "-i")
	}
	args = append(args, "-e", query, gitRef, "--")
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = repoDir
	return collectMatches(cmd, gitRef+":", modSet, false, maxResults)
}

// Stop the producer as soon as the requested result window is complete.
func collectMatches(cmd *exec.Cmd, prefix string, modSet map[string]bool, filterMod bool, limit int) ([]Match, error) {
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	var out []Match
	sc := bufio.NewScanner(stdout)
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for sc.Scan() {
		m, ok := parseRGLine(strings.TrimPrefix(sc.Text(), prefix))
		if !ok {
			continue
		}
		m.File = strings.TrimPrefix(filepath.ToSlash(m.File), "./")
		m.Modified = modSet[m.File]
		if filterMod && !m.Modified {
			continue
		}
		out = append(out, m)
		if len(out) >= limit {
			break
		}
	}
	if sc.Err() != nil || len(out) >= limit {
		_ = cmd.Process.Kill()
	}
	err = cmd.Wait()
	if sc.Err() != nil {
		return out, sc.Err()
	}
	if err != nil && len(out) == 0 {
		if ee, ok := err.(*exec.ExitError); !ok || ee.ExitCode() != 1 {
			return nil, err
		}
	}
	return out, nil
}

// parseRGLine parses `file:line:col:text` without breaking on colons inside file paths or text.
func parseRGLine(raw string) (Match, bool) {
	// Scan for the first `:digits:digits:` boundary where file is non-empty.
	for i := 1; i < len(raw); i++ {
		if raw[i] != ':' {
			continue
		}
		rest := raw[i+1:]
		c2 := strings.IndexByte(rest, ':')
		if c2 <= 0 {
			continue
		}
		ln, err := strconv.Atoi(rest[:c2])
		if err != nil || ln <= 0 {
			continue
		}
		rest2 := rest[c2+1:]
		c3 := strings.IndexByte(rest2, ':')
		if c3 <= 0 {
			continue
		}
		col, err := strconv.Atoi(rest2[:c3])
		if err != nil || col < 0 {
			continue
		}
		return Match{
			File: raw[:i],
			Line: ln,
			Col:  col,
			Text: strings.TrimRight(rest2[c3+1:], "\r\n"),
		}, true
	}
	return Match{}, false
}

func hasUpperRune(s string) bool {
	for _, r := range s {
		if unicode.IsUpper(r) {
			return true
		}
	}
	return false
}

func indexSmartCaseBytes(text, query string, caseSensitive bool) int {
	if caseSensitive {
		return strings.Index(text, query)
	}
	return newFoldedPattern(query).index(text)
}

// Use the smallest rune in the SimpleFold cycle so matching agrees with EqualFold.
func foldRune(r rune) rune {
	if r < utf8.RuneSelf {
		if r >= 'a' && r <= 'z' {
			return r - ('a' - 'A')
		}
		return r
	}
	best := r
	for x := unicode.SimpleFold(r); x != r; x = unicode.SimpleFold(x) {
		best = min(best, x)
	}
	return best
}

type foldedPattern struct {
	q      []rune
	prefix []int
}

func newFoldedPattern(query string) foldedPattern {
	q := []rune(query)
	p := foldedPattern{q: q, prefix: make([]int, len(q))}
	for i, r := range q {
		q[i] = foldRune(r)
		if i > 0 {
			p.prefix[i] = p.advance(p.prefix[i-1], q[i])
		}
	}
	return p
}

// Knuth-Morris-Pratt avoids rescanning long common prefixes on each mismatch.
func (p foldedPattern) advance(k int, r rune) int {
	for k > 0 && p.q[k] != r {
		k = p.prefix[k-1]
	}
	if p.q[k] == r {
		k++
	}
	return k
}

func (p foldedPattern) index(text string) int {
	if len(p.q) == 0 {
		return 0
	}
	k := 0
	for i, r := range text {
		k = p.advance(k, foldRune(r))
		if k == len(p.q) {
			// Recover the original byte offset, including folds that change UTF-8 length.
			for j := 1; j < k; j++ {
				_, n := utf8.DecodeLastRuneInString(text[:i])
				i -= n
			}
			return i
		}
	}
	return -1
}

func searchInMemory(query string, modSet map[string]bool, diffs []changeset.FileDiff, maxResults int) []Match {
	return searchInMemoryFiltered(query, modSet, diffs, maxResults, false)
}

func searchInMemoryFiltered(query string, modSet map[string]bool, diffs []changeset.FileDiff, maxResults int, deletedOnly bool) []Match {
	return searchInMemoryWithCase(query, modSet, diffs, maxResults, deletedOnly, hasUpperRune(query))
}

func searchInMemoryWithCase(query string, modSet map[string]bool, diffs []changeset.FileDiff, maxResults int, deletedOnly, caseSensitive bool) []Match {
	var pattern foldedPattern
	if !caseSensitive {
		pattern = newFoldedPattern(query)
	}
	var out []Match
	for _, f := range diffs {
		if f.Binary || f.Skipped {
			continue
		}
		fDeleted := f.Entry.Status == changeset.StatusDeleted
		for _, hk := range f.Hunks {
			for _, ln := range hk.Lines {
				if deletedOnly && !fDeleted && ln.Kind != changeset.LineDelete {
					continue
				}
				var idx int
				if caseSensitive {
					idx = strings.Index(ln.Text, query)
				} else {
					idx = pattern.index(ln.Text)
				}
				if idx >= 0 {
					oldSide := ln.Kind == changeset.LineDelete
					lineNum := ln.NewNum
					if oldSide {
						lineNum = ln.OldNum
					}
					out = append(out, Match{
						File:     filepath.ToSlash(f.Entry.Path),
						Line:     lineNum,
						Col:      idx + 1,
						Text:     ln.Text,
						Modified: modSet[filepath.ToSlash(f.Entry.Path)],
						OldSide:  oldSide,
					})
					if len(out) >= maxResults {
						return out
					}
				}
			}
		}
	}
	return out
}
