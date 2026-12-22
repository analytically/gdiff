// Package proofs loads formal verification manifests (TLA+, Quint, Lean 4)
// so diffs can show honest proven/stale/failed badges next to changed code.
package proofs

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// Status classifies a proof item's verification state against the current diff.
type Status string

const (
	StatusUnchecked Status = "unchecked"
	StatusProven    Status = "proven"
	StatusStale     Status = "stale"
	StatusFailed    Status = "failed"
)

// Item links one formal specification property to a source file, symbol, or line range.
type Item struct {
	Tool     string `json:"tool"`               // "tla", "quint", "lean", etc.
	Spec     string `json:"spec"`               // repo-relative spec path (e.g. specs/inbox.qnt)
	Property string `json:"property,omitempty"` // invariant/theorem name
	File     string `json:"file"`               // repo-relative source file path
	Symbol   string `json:"symbol,omitempty"`   // optional function/type name
	Lines    []int  `json:"lines,omitempty"`    // optional [start, end] (1-based inclusive)
	Status   string `json:"status"`             // "proven", "stale", "failed", "unchecked"
	Commit   string `json:"commit,omitempty"`   // commit SHA verified against
	BlobSHA  string `json:"blob_sha,omitempty"` // optional source blob SHA
}

// ResolvedItem pairs a manifest item with its staleness-adjusted Status.
type ResolvedItem struct {
	Item
	Effective Status
}

// Summary aggregates effective proof states for one file.
type Summary struct {
	Proven    int
	Stale     int
	Failed    int
	Unchecked int
	Items     []ResolvedItem
}

// Total returns the total number of proof items matched for a file.
func (s Summary) Total() int {
	return len(s.Items)
}

// Manifest holds parsed formal proof metadata indexed by normalized repo-relative file path.
type Manifest struct {
	Path    string
	Version int
	Files   map[string][]Item
}

type rawManifest struct {
	Version int    `json:"version"`
	Items   []Item `json:"items"`
}

const maxManifestBytes = 8 << 20

// AutoDiscover looks for common proof manifest files in repoDir (confined via os.OpenRoot,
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
		".gdiff/proofs.json",
		"proofs.json",
	}
	for _, rel := range candidates {
		localRel := filepath.FromSlash(rel)
		if info, err := root.Lstat(localRel); err == nil && info.Mode().IsRegular() && info.Size() > 0 && info.Size() <= maxManifestBytes {
			return filepath.Join(repoDir, localRel), true
		}
	}
	return "", false
}

// LoadFile reads and parses a JSON proof manifest.
func LoadFile(path string) (*Manifest, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > maxManifestBytes {
		return nil, os.ErrInvalid
	}
	data, err := io.ReadAll(io.LimitReader(f, maxManifestBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxManifestBytes {
		return nil, os.ErrInvalid
	}
	var raw rawManifest
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("parse proofs manifest %s: %w", path, err)
	}
	m := &Manifest{
		Path:    path,
		Version: raw.Version,
		Files:   make(map[string][]Item),
	}
	for _, it := range raw.Items {
		norm := normalizeRelPath(it.File)
		if norm == "" {
			continue
		}
		it.File = norm
		it.Tool = strings.ToLower(strings.TrimSpace(it.Tool))
		it.Status = strings.ToLower(strings.TrimSpace(it.Status))
		m.Files[norm] = append(m.Files[norm], it)
	}
	return m, nil
}

// FileSummary resolves all proof items attached to filePath against the current diff's
// added lines and commit hash. A "proven" item is downgraded to StatusStale whenever the
// diff touches its range/file under a different commit (or an unpinned commit).
func (m *Manifest) FileSummary(filePath string, addedLines []int, currentCommit string) Summary {
	return m.FileSummaryChanged(filePath, addedLines, len(addedLines) > 0, currentCommit)
}

// FileSummaryChanged is like FileSummary but also accepts fileModified so deletion-only
// diffs downgrade unpinned whole-file proofs to StatusStale.
func (m *Manifest) FileSummaryChanged(filePath string, addedLines []int, fileModified bool, currentCommit string) Summary {
	var sum Summary
	if m == nil {
		return sum
	}
	items := m.Files[normalizeRelPath(filePath)]
	if len(items) == 0 {
		return sum
	}
	sum.Items = make([]ResolvedItem, 0, len(items))
	for _, it := range items {
		eff := effectiveStatus(it, addedLines, fileModified, currentCommit)
		sum.Items = append(sum.Items, ResolvedItem{Item: it, Effective: eff})
		switch eff {
		case StatusProven:
			sum.Proven++
		case StatusStale:
			sum.Stale++
		case StatusFailed:
			sum.Failed++
		default:
			sum.Unchecked++
		}
	}
	return sum
}

// ItemsForLineRange returns proof items for filePath whose line span overlaps [fromLine, toLine].
// Items without an explicit Lines span apply to the whole file and are included.
func (m *Manifest) ItemsForLineRange(filePath string, fromLine, toLine int, addedLines []int, currentCommit string) []ResolvedItem {
	if m == nil || fromLine <= 0 {
		return nil
	}
	if toLine < fromLine {
		toLine = fromLine
	}
	sum := m.FileSummary(filePath, addedLines, currentCommit)
	var out []ResolvedItem
	for _, ri := range sum.Items {
		if len(ri.Lines) == 0 {
			out = append(out, ri)
			continue
		}
		lo, hi := lineBounds(ri.Lines)
		if lo <= toLine && hi >= fromLine {
			out = append(out, ri)
		}
	}
	return out
}

func effectiveStatus(it Item, addedLines []int, fileModified bool, currentCommit string) Status {
	switch Status(it.Status) {
	case StatusFailed:
		return StatusFailed
	case StatusStale:
		return StatusStale
	case StatusProven:
		// If the manifest explicitly names the commit we're viewing, trust the proof.
		if it.Commit != "" && currentCommit != "" && sameCommitPrefix(it.Commit, currentCommit) {
			return StatusProven
		}
		// If changed lines overlap the proven item (or whole file when Lines is empty),
		// downgrade to stale so we never show green "proven" on unverified edits.
		if len(it.Lines) == 0 && (fileModified || len(addedLines) > 0) {
			return StatusStale
		}
		if len(addedLines) > 0 {
			lo, hi := lineBounds(it.Lines)
			for _, ln := range addedLines {
				if ln >= lo && ln <= hi {
					return StatusStale
				}
			}
		}
		return StatusProven
	default:
		return StatusUnchecked
	}
}

func lineBounds(lines []int) (lo, hi int) {
	if len(lines) == 0 {
		return 0, 0
	}
	lo = lines[0]
	hi = lines[0]
	if len(lines) >= 2 && lines[1] >= lines[0] {
		hi = lines[1]
	}
	return lo, hi
}

func sameCommitPrefix(a, b string) bool {
	a = strings.ToLower(strings.TrimSpace(a))
	b = strings.ToLower(strings.TrimSpace(b))
	if len(a) < 7 || len(b) < 7 {
		return a == b && a != ""
	}
	if len(a) < len(b) {
		return strings.HasPrefix(b, a)
	}
	return strings.HasPrefix(a, b)
}

func normalizeRelPath(raw string) string {
	s := filepath.ToSlash(strings.TrimSpace(raw))
	s = strings.TrimPrefix(strings.TrimPrefix(s, "./"), "/")
	return s
}
