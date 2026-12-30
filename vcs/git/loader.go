// Package git loads diffs, commits, blame, and structural views from Git repositories.
package git

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/analytically/gdiff/core/changeset"
	"github.com/analytically/gdiff/core/linguist"
	"github.com/analytically/gdiff/diff"
)

const maxUntrackedBytes = 1 << 20 // 1 MiB cap for untracked file rendering

// FindRepoRoot resolves the Git top-level directory containing dir.
func FindRepoRoot(ctx context.Context, dir string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", "-C", dir, "rev-parse", "--show-toplevel")
	out, err := cmd.Output()
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) && len(ee.Stderr) > 0 {
			return "", fmt.Errorf("git rev-parse: %s", strings.TrimSpace(string(ee.Stderr)))
		}
		return "", fmt.Errorf("not a git repository: %w", err)
	}
	return strings.TrimSpace(string(out)), nil
}

// GitDir resolves the .git directory (handles worktrees and submodules).
func GitDir(ctx context.Context, dir string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", "-C", dir, "rev-parse", "--absolute-git-dir")
	out, err := cmd.Output()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}

func isSafeRelPath(rel string) bool {
	if rel == "" || filepath.IsAbs(rel) {
		return false
	}
	clean := filepath.Clean(rel)
	return clean != "." && clean != ".." && !strings.HasPrefix(clean, ".."+string(filepath.Separator))
}

func validateRefOpts(opts changeset.Options) error {
	switch opts.Source {
	case changeset.SourceRef, changeset.SourceShow, changeset.SourceStash:
		return validateGitRef(opts.Target)
	case changeset.SourceRange:
		if err := validateGitRef(opts.From); err != nil {
			return err
		}
		return validateGitRef(opts.To)
	default:
		return nil
	}
}

// LoadIndex fetches lightweight file metadata (path, status, +add/-del) without loading patches.
// Uses a single `git diff --raw --numstat -z` invocation for tracked files (cutting git fork and
// index-scan overhead in half while respecting GIT_OPTIONAL_LOCKS=0).
func LoadIndex(ctx context.Context, opts changeset.Options) ([]changeset.FileEntry, error) {
	switch opts.Source {
	case changeset.SourcePatch:
		slices := diff.IndexPatch(opts.RawPatch)
		entries := make([]changeset.FileEntry, len(slices))
		for i, sl := range slices {
			entries[i] = sl.Entry
		}
		linguist.ClassifyEntries(entries, linguist.LoadGitAttributes(opts.RepoDir))
		return entries, nil

	case changeset.SourceFiles:
		return loadFilesIndex(ctx, opts)

	case changeset.SourceStash:
		if err := validateRefOpts(opts); err != nil {
			return nil, err
		}
		raw, err := runStashPatch(ctx, opts)
		if err != nil {
			return nil, err
		}
		slices := diff.IndexPatch(raw)
		attrs := linguist.LoadGitAttributes(opts.RepoDir)
		entries := make([]changeset.FileEntry, len(slices))
		for i, sl := range slices {
			e := sl.Entry
			linguist.ClassifyEntry(&e, attrs)
			fd := diff.ParseSingleFile(raw[sl.Offset:sl.Offset+sl.Length], e)
			linguist.ClassifyDiffContent(&fd)
			e = fd.Entry
			e.Binary = fd.Binary
			e.Index = i
			entries[i] = e
		}
		return entries, nil
	}

	if err := validateRefOpts(opts); err != nil {
		return nil, err
	}

	var (
		wg         sync.WaitGroup
		rawOut     []byte
		untracked  []string
		rawErr     error
		untrackErr error
	)

	wg.Add(1)
	go func() {
		defer wg.Done()
		args := buildGitDiffCommand(opts, "--raw", "--no-abbrev", "--numstat", "-z")
		args = appendPathspecs(args, opts.Pathspecs)
		rawOut, rawErr = runGit(ctx, opts.RepoDir, args...)
	}()

	includeUntracked := !opts.ExcludeUntracked && !opts.Staged &&
		(opts.Source == changeset.SourceWorkingTree || opts.Source == changeset.SourceRef)
	if includeUntracked {
		wg.Add(1)
		go func() {
			defer wg.Done()
			args := []string{"ls-files", "--others", "--exclude-standard", "-z"}
			args = appendPathspecs(args, opts.Pathspecs)
			raw, err := runGit(ctx, opts.RepoDir, args...)
			if err != nil {
				untrackErr = err
				return
			}
			for _, part := range bytes.Split(raw, []byte{0}) {
				if len(part) > 0 {
					untracked = append(untracked, string(part))
				}
			}
		}()
	}

	wg.Wait()
	if rawErr != nil {
		return nil, rawErr
	}
	if untrackErr != nil {
		untracked = nil
	}

	entries, numMap := parseRawAndNumstatZ(rawOut)

	seen := make(map[string]struct{}, len(entries))
	for i := range entries {
		seen[entries[i].Path] = struct{}{}
		if st, ok := numMap[entries[i].Path]; ok {
			entries[i].Added = st.added
			entries[i].Deleted = st.deleted
			entries[i].Binary = st.binary
		}
		entries[i].Index = i
	}

	for _, p := range untracked {
		if _, dup := seen[p]; dup || !isSafeRelPath(p) {
			continue
		}
		e := changeset.FileEntry{
			Index:     len(entries),
			Path:      p,
			Status:    changeset.StatusUntracked,
			Untracked: true,
		}
		if info, err := os.Lstat(filepath.Join(opts.RepoDir, p)); err == nil && info.Mode().IsRegular() {
			if info.Size() > maxUntrackedBytes {
				e.Added = 0
			} else if info.Size() > 0 {
				e.Added = int(info.Size() / 36)
				if e.Added < 1 {
					e.Added = 1
				}
			}
		} else if err == nil && info.Mode()&os.ModeSymlink != 0 {
			e.Added = 1
		}
		entries = append(entries, e)
	}

	linguist.ClassifyEntries(entries, linguist.LoadGitAttributes(opts.RepoDir))
	return entries, nil
}

// LoadFileDiff fetches and parses the diff for a single FileEntry.
func LoadFileDiff(ctx context.Context, opts changeset.Options, entry changeset.FileEntry) changeset.FileDiff {
	if entry.Untracked {
		return loadUntrackedFile(opts.RepoDir, entry)
	}

	switch opts.Source {
	case changeset.SourcePatch:
		start := entry.PatchOffset
		end := start + entry.PatchLength
		if start < 0 || end > len(opts.RawPatch) || start >= end {
			return changeset.FileDiff{Entry: entry, Loaded: true}
		}
		fd := diff.ParseSingleFile(opts.RawPatch[start:end], entry)
		linguist.ClassifyDiffContent(&fd)
		return fd

	case changeset.SourceFiles:
		args := []string{"diff", "--no-index", "--no-color", "--no-ext-diff", "-U3"}
		args = appendIgnoreFlags(args, opts)
		args = append(args, "--", opts.From, opts.To)
		raw, err := runGitAllowDiffExit(ctx, opts.RepoDir, args...)
		if err != nil {
			return changeset.FileDiff{Entry: entry, Loaded: true, LoadErr: err}
		}
		fd := diff.ParseSingleFile(raw, entry)
		linguist.ClassifyDiffContent(&fd)
		return fd

	case changeset.SourceStash:
		if err := validateRefOpts(opts); err != nil {
			return changeset.FileDiff{Entry: entry, Loaded: true, LoadErr: err}
		}
		raw, err := runStashPatch(ctx, opts)
		if err != nil {
			return changeset.FileDiff{Entry: entry, Loaded: true, LoadErr: err}
		}
		fd := parseMatchingSlice(raw, entry)
		linguist.ClassifyDiffContent(&fd)
		return fd
	}

	if err := validateRefOpts(opts); err != nil {
		return changeset.FileDiff{Entry: entry, Loaded: true, LoadErr: err}
	}
	if entry.Binary || linguist.IsBinaryPath(entry.Path) {
		entry.Binary = true
		entry.Added = 0
		entry.Deleted = 0
		fd := changeset.FileDiff{Entry: entry, Binary: true, Loaded: true}
		populateBinarySizes(ctx, opts, &fd)
		return fd
	}

	var args []string
	if entry.Status == changeset.StatusUnmerged &&
		(opts.Source == changeset.SourceWorkingTree || opts.Source == changeset.SourceStaged) {
		// Unmerged conflict files produce combined `diff --cc` (`@@@`) on plain `git diff`;
		// diffing against HEAD emits a standard unified patch showing exact conflict markers.
		args = []string{"diff", "-M", "--no-color", "--no-ext-diff", "--patch", "-U3", "--end-of-options", "HEAD", "--", entry.Path}
	} else {
		args = buildGitDiffCommand(opts, "--patch", "-U3")
		args = append(args, "--")
		hasRename := entry.OldPath != "" && entry.OldPath != entry.Path
		if hasRename {
			args = append(args, entry.OldPath)
		}
		args = append(args, entry.Path)
	}

	raw, err := runGitLiteral(ctx, opts.RepoDir, args...)
	if err != nil {
		return changeset.FileDiff{Entry: entry, Loaded: true, LoadErr: err}
	}
	var fd changeset.FileDiff
	if entry.OldPath != "" && entry.OldPath != entry.Path {
		fd = parseMatchingSlice(raw, entry)
	} else {
		fd = diff.ParseSingleFile(raw, entry)
	}
	if fd.Binary {
		populateBinarySizes(ctx, opts, &fd)
	}
	linguist.ClassifyDiffContent(&fd)
	return fd
}

func parseMatchingSlice(raw []byte, entry changeset.FileEntry) changeset.FileDiff {
	slices := diff.IndexPatch(raw)
	for _, sl := range slices {
		if sl.Entry.Path == entry.Path && sl.Offset >= 0 && sl.Length > 0 && sl.Offset+sl.Length <= len(raw) {
			return diff.ParseSingleFile(raw[sl.Offset:sl.Offset+sl.Length], entry)
		}
	}
	if len(slices) == 1 && slices[0].Offset >= 0 && slices[0].Length > 0 && slices[0].Offset+slices[0].Length <= len(raw) {
		return diff.ParseSingleFile(raw[slices[0].Offset:slices[0].Offset+slices[0].Length], entry)
	}
	return changeset.FileDiff{Entry: entry, Loaded: true}
}

func runStashPatch(ctx context.Context, opts changeset.Options) ([]byte, error) {
	target := opts.Target
	if target == "" {
		target = "stash@{0}"
	}
	args := []string{"stash", "show", "--include-untracked", "-p", "--no-color", "--no-ext-diff", "-U3"}
	args = appendIgnoreFlags(args, opts)
	args = append(args, "--end-of-options", target)
	out, err := runGit(ctx, opts.RepoDir, args...)
	if err == nil {
		return out, nil
	}
	// Fallback without --include-untracked for older Git versions or stash entries lacking ^3.
	fallback := []string{"stash", "show", "-p", "--no-color", "--no-ext-diff", "-U3"}
	fallback = appendIgnoreFlags(fallback, opts)
	fallback = append(fallback, "--end-of-options", target)
	return runGit(ctx, opts.RepoDir, fallback...)
}

// LoadFileDiffBatch fetches and parses diffs for multiple entries using a single
// `git diff` invocation for tracked repo files, drastically reducing os/exec fork
// overhead on large reviews. Falls back to per-file loading on error.
func LoadFileDiffBatch(ctx context.Context, opts changeset.Options, entries []changeset.FileEntry) []changeset.FileDiff {
	return LoadFileDiffBatchOpts(ctx, opts, entries, true)
}

// LoadFileDiffBatchOpts behaves like LoadFileDiffBatch while allowing callers
// in unified mode to skip eager SplitRows construction.
func LoadFileDiffBatchOpts(ctx context.Context, opts changeset.Options, entries []changeset.FileEntry, buildSplitRows bool) []changeset.FileDiff {
	out := make([]changeset.FileDiff, len(entries))
	if len(entries) == 0 {
		return out
	}
	if opts.Source == changeset.SourceStash {
		if err := validateRefOpts(opts); err != nil {
			for i, e := range entries {
				out[i] = changeset.FileDiff{Entry: e, Loaded: true, LoadErr: err}
			}
			return out
		}
		raw, err := runStashPatch(ctx, opts)
		if err != nil {
			for i, e := range entries {
				out[i] = changeset.FileDiff{Entry: e, Loaded: true, LoadErr: err}
			}
			return out
		}
		slices := diff.IndexPatch(raw)
		byPath := make(map[string]diff.Slice, len(slices))
		for _, sl := range slices {
			byPath[sl.Entry.Path] = sl
		}
		for i, e := range entries {
			if sl, ok := byPath[e.Path]; ok && sl.Offset >= 0 && sl.Length > 0 && sl.Offset+sl.Length <= len(raw) {
				fd := diff.ParseSingleFileOpts(raw[sl.Offset:sl.Offset+sl.Length], e, buildSplitRows)
				linguist.ClassifyDiffContent(&fd)
				out[i] = fd
			} else {
				out[i] = changeset.FileDiff{Entry: e, Loaded: true}
			}
		}
		return out
	}
	if len(entries) == 1 || opts.Source == changeset.SourcePatch || opts.Source == changeset.SourceFiles {
		for i, e := range entries {
			if opts.Source == changeset.SourceShow && !e.Untracked && e.Status != changeset.StatusUnmerged {
				out[i] = loadSingleShowDiff(ctx, opts, e, buildSplitRows)
			} else {
				out[i] = LoadFileDiff(ctx, opts, e)
			}
		}
		return out
	}
	if err := validateRefOpts(opts); err != nil {
		for i, e := range entries {
			out[i] = changeset.FileDiff{Entry: e, Loaded: true, LoadErr: err}
		}
		return out
	}

	var trackedIdxs []int
	args := buildGitDiffCommand(opts, "--patch", "-U3")
	args = append(args, "--")
	seenPath := make(map[string]struct{}, len(entries))
	for i, e := range entries {
		if e.Untracked {
			out[i] = loadUntrackedFile(opts.RepoDir, e)
			continue
		}
		if e.Status == changeset.StatusUnmerged {
			out[i] = LoadFileDiff(ctx, opts, e)
			continue
		}
		trackedIdxs = append(trackedIdxs, i)
		if e.OldPath != "" && e.OldPath != e.Path {
			if _, ok := seenPath[e.OldPath]; !ok {
				seenPath[e.OldPath] = struct{}{}
				args = append(args, e.OldPath)
			}
		}
		if _, ok := seenPath[e.Path]; !ok {
			seenPath[e.Path] = struct{}{}
			args = append(args, e.Path)
		}
	}
	if len(trackedIdxs) == 0 {
		return out
	}
	if len(trackedIdxs) == 1 {
		i := trackedIdxs[0]
		out[i] = LoadFileDiff(ctx, opts, entries[i])
		return out
	}

	raw, err := runGitLiteral(ctx, opts.RepoDir, args...)
	if err != nil {
		for _, i := range trackedIdxs {
			out[i] = LoadFileDiff(ctx, opts, entries[i])
		}
		return out
	}
	slices := diff.IndexPatch(raw)
	byPath := make(map[string]diff.Slice, len(slices))
	for _, sl := range slices {
		byPath[sl.Entry.Path] = sl
	}
	for _, i := range trackedIdxs {
		e := entries[i]
		sl, ok := byPath[e.Path]
		if !ok || sl.Length <= 0 || sl.Offset < 0 || sl.Offset+sl.Length > len(raw) {
			out[i] = LoadFileDiff(ctx, opts, e)
			continue
		}
		out[i] = diff.ParseSingleFileOpts(raw[sl.Offset:sl.Offset+sl.Length], e, buildSplitRows)
		if out[i].Binary {
			populateBinarySizes(ctx, opts, &out[i])
		}
		linguist.ClassifyDiffContent(&out[i])
	}
	return out
}

func loadSingleShowDiff(ctx context.Context, opts changeset.Options, entry changeset.FileEntry, buildSplitRows bool) changeset.FileDiff {
	if err := validateRefOpts(opts); err != nil {
		return changeset.FileDiff{Entry: entry, Loaded: true, LoadErr: err}
	}
	if entry.Binary || linguist.IsBinaryPath(entry.Path) {
		entry.Binary = true
		entry.Added = 0
		entry.Deleted = 0
		fd := changeset.FileDiff{Entry: entry, Binary: true, Loaded: true}
		populateBinarySizes(ctx, opts, &fd)
		return fd
	}
	args := buildGitDiffCommand(opts, "--patch", "-U3")
	args = append(args, "--")
	if entry.OldPath != "" && entry.OldPath != entry.Path {
		args = append(args, entry.OldPath)
	}
	args = append(args, entry.Path)
	raw, err := runGitLiteral(ctx, opts.RepoDir, args...)
	if err != nil {
		return changeset.FileDiff{Entry: entry, Loaded: true, LoadErr: err}
	}
	var fd changeset.FileDiff
	if entry.OldPath != "" && entry.OldPath != entry.Path {
		slices := diff.IndexPatch(raw)
		for _, sl := range slices {
			if sl.Entry.Path == entry.Path && sl.Offset >= 0 && sl.Length > 0 && sl.Offset+sl.Length <= len(raw) {
				fd = diff.ParseSingleFileOpts(raw[sl.Offset:sl.Offset+sl.Length], entry, buildSplitRows)
				break
			}
		}
		if !fd.Loaded && len(slices) == 1 && slices[0].Offset >= 0 && slices[0].Length > 0 && slices[0].Offset+slices[0].Length <= len(raw) {
			fd = diff.ParseSingleFileOpts(raw[slices[0].Offset:slices[0].Offset+slices[0].Length], entry, buildSplitRows)
		}
		if !fd.Loaded {
			fd = changeset.FileDiff{Entry: entry, Loaded: true}
		}
	} else {
		fd = diff.ParseSingleFileOpts(raw, entry, buildSplitRows)
	}
	if fd.Binary {
		populateBinarySizes(ctx, opts, &fd)
	}
	linguist.ClassifyDiffContent(&fd)
	return fd
}

const maxSinglePassCommitPatchBytes = 32 << 20 // 32 MiB cap before falling back to two-pass index+batch

var errPatchTooLarge = errors.New("single-pass commit patch exceeds size cap")

type boundedBuf struct {
	buf    bytes.Buffer
	max    int
	budget *atomic.Int64 // optional shared remaining byte budget across parallel workers
}

func (b *boundedBuf) Write(p []byte) (int, error) {
	if b.buf.Len()+len(p) > b.max {
		return 0, errPatchTooLarge
	}
	if b.budget != nil && b.budget.Add(-int64(len(p))) < 0 {
		return 0, errPatchTooLarge
	}
	return b.buf.Write(p)
}

func runGitBounded(ctx context.Context, dir string, maxBytes int, args ...string) ([]byte, error) {
	fullArgs := make([]string, 0, len(args)+4)
	fullArgs = append(fullArgs, "-c", "diff.mnemonicPrefix=false", "-c", "diff.noprefix=false")
	fullArgs = append(fullArgs, args...)
	cmd := exec.CommandContext(ctx, "git", fullArgs...)
	if dir != "" {
		cmd.Dir = dir
	}
	cmd.Env = gitEnv()
	var stdout boundedBuf
	stdout.max = maxBytes
	stdout.buf.Grow(64 * 1024)
	var stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if errors.Is(err, errPatchTooLarge) || stdout.buf.Len() >= maxBytes || stderr.Len() == 0 && errors.Is(err, io.ErrShortWrite) {
			return nil, errPatchTooLarge
		}
		if stderr.Len() > 0 {
			return nil, fmt.Errorf("git %s: %s", args[0], strings.TrimSpace(stderr.String()))
		}
		return nil, fmt.Errorf("git %s: %w", args[0], err)
	}
	return stdout.buf.Bytes(), nil
}

func loadCommitTwoPass(ctx context.Context, opts changeset.Options, preloadMax int) ([]changeset.FileEntry, []changeset.FileDiff, error) {
	entries, ierr := LoadIndex(ctx, opts)
	if ierr != nil || len(entries) == 0 || preloadMax <= 0 {
		return entries, nil, ierr
	}
	n := min(len(entries), preloadMax)
	return entries, LoadFileDiffBatch(ctx, opts, entries[:n]), nil
}

// LoadCommitIndexAndDiffs loads a commit's file list and up to preloadMax parsed
// diffs in a single `git show --first-parent --patch` invocation, eliminating the
// duplicate tree-diff and rename-detection scan performed by LoadIndex followed
// by LoadFileDiffBatch on large repositories. Falls back cleanly to two-pass
// loading if the patch exceeds maxSinglePassCommitPatchBytes.
func LoadCommitIndexAndDiffs(ctx context.Context, opts changeset.Options, preloadMax int) ([]changeset.FileEntry, []changeset.FileDiff, error) {
	if opts.Source != changeset.SourceShow {
		return loadCommitTwoPass(ctx, opts, preloadMax)
	}
	if err := validateRefOpts(opts); err != nil {
		return nil, nil, err
	}
	args := buildGitDiffCommand(opts, "--patch", "-U3")
	raw, err := runGitBounded(ctx, opts.RepoDir, maxSinglePassCommitPatchBytes, args...)
	if err != nil {
		if errors.Is(err, errPatchTooLarge) {
			return loadCommitTwoPass(ctx, opts, preloadMax)
		}
		return nil, nil, err
	}
	entries, diffs := parseCommitPatch(ctx, opts, raw, preloadMax)
	return entries, diffs, nil
}

func parseCommitPatch(ctx context.Context, opts changeset.Options, raw []byte, preloadMax int) ([]changeset.FileEntry, []changeset.FileDiff) {
	slices := diff.IndexPatch(raw)
	entries := make([]changeset.FileEntry, len(slices))
	for i, sl := range slices {
		e := sl.Entry
		e.Index = i
		entries[i] = e
	}
	linguist.ClassifyEntries(entries, linguist.LoadGitAttributes(opts.RepoDir))
	if len(slices) == 0 || preloadMax <= 0 {
		return entries, nil
	}
	n := min(len(slices), preloadMax)
	diffs := make([]changeset.FileDiff, n)
	for i := 0; i < n; i++ {
		sl := slices[i]
		fd := diff.ParseSingleFileOpts(raw[sl.Offset:sl.Offset+sl.Length], entries[i], false)
		if fd.Binary {
			populateBinarySizes(ctx, opts, &fd)
		}
		if linguist.ClassifyDiffContent(&fd) {
			entries[i].Generated = true
		}
		diffs[i] = fd
	}
	return entries, diffs
}

const (
	fastFirstBlobThreshold = 1 << 20 // 1 MiB blob size threshold for deferred loading
	minShardedDiffPairs    = 48
	maxDiffPairsWorkers    = 4
)

type rawDiffTreeEntry struct {
	oldSHA   string
	newSHA   string
	status   changeset.ChangeStatus
	oldPath  string
	path     string
	rawBytes []byte // "<hdr>\0<path>\0" or "<hdr>\0<oldPath>\0<newPath>\0" ready for `git diff-pairs -z`
}

func parseDiffTreeRawZ(raw []byte) []rawDiffTreeEntry {
	if len(raw) == 0 {
		return nil
	}
	tokens := bytes.Split(raw, []byte{0})
	out := make([]rawDiffTreeEntry, 0, len(tokens)/2)
	for i := 0; i < len(tokens); i++ {
		hdr := tokens[i]
		if len(hdr) == 0 || hdr[0] != ':' {
			continue
		}
		fields := bytes.Fields(hdr[1:])
		if len(fields) < 5 || len(fields[4]) == 0 {
			continue
		}
		statusLetter := fields[4][0]
		if statusLetter == 'R' || statusLetter == 'C' {
			if i+2 >= len(tokens) {
				continue
			}
			oldPBytes := tokens[i+1]
			newPBytes := tokens[i+2]
			i += 2
			oldP := string(oldPBytes)
			newP := string(newPBytes)
			if oldP == "" || newP == "" {
				continue
			}
			rec := make([]byte, 0, len(hdr)+len(oldPBytes)+len(newPBytes)+3)
			rec = append(rec, hdr...)
			rec = append(rec, 0)
			rec = append(rec, oldPBytes...)
			rec = append(rec, 0)
			rec = append(rec, newPBytes...)
			rec = append(rec, 0)
			out = append(out, rawDiffTreeEntry{
				oldSHA:   string(fields[2]),
				newSHA:   string(fields[3]),
				status:   statusFromLetter(statusLetter),
				oldPath:  oldP,
				path:     newP,
				rawBytes: rec,
			})
			continue
		}
		if i+1 >= len(tokens) {
			continue
		}
		i++
		pBytes := tokens[i]
		p := string(pBytes)
		if p == "" {
			continue
		}
		rec := make([]byte, 0, len(hdr)+len(pBytes)+2)
		rec = append(rec, hdr...)
		rec = append(rec, 0)
		rec = append(rec, pBytes...)
		rec = append(rec, 0)
		out = append(out, rawDiffTreeEntry{
			oldSHA:   string(fields[2]),
			newSHA:   string(fields[3]),
			status:   statusFromLetter(statusLetter),
			path:     p,
			rawBytes: rec,
		})
	}
	return out
}

func runDiffPairsSharded(ctx context.Context, opts changeset.Options, pairs []rawDiffTreeEntry, maxWorkers int) ([]byte, error) {
	return runDiffPairsShardedWithLimit(ctx, opts, pairs, maxWorkers, maxSinglePassCommitPatchBytes)
}

func runDiffPairsShardedWithLimit(ctx context.Context, opts changeset.Options, pairs []rawDiffTreeEntry, maxWorkers, maxBytes int) ([]byte, error) {
	if len(pairs) == 0 {
		return nil, nil
	}
	join := func(slice []rawDiffTreeEntry) []byte {
		total := 0
		for _, p := range slice {
			total += len(p.rawBytes)
		}
		buf := make([]byte, 0, total)
		for _, p := range slice {
			buf = append(buf, p.rawBytes...)
		}
		return buf
	}
	workers := min(maxWorkers, runtime.GOMAXPROCS(0), len(pairs))
	if workers <= 1 || len(pairs) < minShardedDiffPairs {
		return runDiffPairsWithBudget(ctx, opts, join(pairs), maxBytes, nil)
	}
	cctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var budget atomic.Int64
	budget.Store(int64(maxBytes))
	outs := make([][]byte, workers)
	var (
		wg       sync.WaitGroup
		errOnce  sync.Once
		firstErr error
	)
	base := len(pairs) / workers
	rem := len(pairs) % workers
	off := 0
	for w := 0; w < workers; w++ {
		sz := base
		if w < rem {
			sz++
		}
		shard := pairs[off : off+sz]
		off += sz
		wg.Add(1)
		go func(idx int, sl []rawDiffTreeEntry) {
			defer wg.Done()
			out, err := runDiffPairsWithBudget(cctx, opts, join(sl), maxBytes, &budget)
			if err != nil {
				errOnce.Do(func() {
					firstErr = err
					cancel()
				})
				return
			}
			outs[idx] = out
		}(w, shard)
	}
	wg.Wait()
	if firstErr != nil {
		return nil, firstErr
	}
	total := 0
	for _, o := range outs {
		total += len(o)
		if total > maxBytes {
			return nil, errPatchTooLarge
		}
	}
	merged := make([]byte, 0, total)
	for _, o := range outs {
		merged = append(merged, o...)
	}
	return merged, nil
}

func isAllZeroHex(s string) bool {
	if s == "" {
		return true
	}
	for i := 0; i < len(s); i++ {
		if s[i] != '0' {
			return false
		}
	}
	return true
}

var (
	diffPairsOnce      sync.Once
	diffPairsSupported bool
)

func gitSupportsDiffPairs() bool {
	diffPairsOnce.Do(func() {
		cmd := exec.Command("git", "diff-pairs", "-h")
		cmd.Env = gitEnv()
		out, _ := cmd.CombinedOutput()
		diffPairsSupported = bytes.Contains(out, []byte("usage: git diff-pairs"))
	})
	return diffPairsSupported
}

func runDiffPairs(ctx context.Context, opts changeset.Options, pairs []byte) ([]byte, error) {
	return runDiffPairsWithBudget(ctx, opts, pairs, maxSinglePassCommitPatchBytes, nil)
}

func runDiffPairsWithBudget(ctx context.Context, opts changeset.Options, pairs []byte, maxBytes int, budget *atomic.Int64) ([]byte, error) {
	if len(pairs) == 0 {
		return nil, nil
	}
	args := []string{"-c", "diff.mnemonicPrefix=false", "-c", "diff.noprefix=false",
		"diff-pairs", "-z", "--patch", "--no-color", "--no-ext-diff", "-U3"}
	args = appendIgnoreFlags(args, opts)
	cmd := exec.CommandContext(ctx, "git", args...)
	if opts.RepoDir != "" {
		cmd.Dir = opts.RepoDir
	}
	cmd.Env = gitEnv()
	cmd.Stdin = bytes.NewReader(pairs)
	var stdout boundedBuf
	stdout.max = maxBytes
	stdout.budget = budget
	stdout.buf.Grow(64 * 1024)
	var stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if errors.Is(err, errPatchTooLarge) || stdout.buf.Len() >= maxBytes || stderr.Len() == 0 && errors.Is(err, io.ErrShortWrite) {
			return nil, errPatchTooLarge
		}
		if stderr.Len() > 0 {
			return nil, fmt.Errorf("git diff-pairs: %s", strings.TrimSpace(stderr.String()))
		}
		return nil, fmt.Errorf("git diff-pairs: %w", err)
	}
	return stdout.buf.Bytes(), nil
}

// DeferredCommitPlan holds the raw `git diff-tree -z` records for oversized
// blobs deferred during LoadCommitFastFirst so LoadDeferredCommitDiffs can
// render them via `git diff-pairs -z` without re-walking the commit tree.
type DeferredCommitPlan struct {
	Indices  []int
	RawPairs []byte
}

// LoadCommitFastFirst inspects a commit's tree diff and blob header sizes via
// persistent `git cat-file --batch-check` (~5ms, zero blob inflate). When a
// commit mixes normal files with oversized blobs (>1 MiB), it generates patches
// only for the normal files via `git diff-pairs -z` (Git 2.50+) or excluded
// pathspecs on older Git, returning deferred huge files for immediate background load.
func LoadCommitFastFirst(ctx context.Context, opts changeset.Options, preloadMax int) (entries []changeset.FileEntry, diffs []changeset.FileDiff, deferred *DeferredCommitPlan, err error) {
	if opts.Source != changeset.SourceShow {
		e, d, err := LoadCommitIndexAndDiffs(ctx, opts, preloadMax)
		return e, d, nil, err
	}
	if err := validateRefOpts(opts); err != nil {
		return nil, nil, nil, err
	}
	target := opts.Target
	if target == "" {
		target = "HEAD"
	}
	rawTree, treeErr := runGit(ctx, opts.RepoDir, "diff-tree", "--root", "--diff-merges=first-parent", "--no-commit-id", "-r", "--raw", "-M", "-z", "--end-of-options", target, "--")
	if treeErr != nil {
		if ctx.Err() != nil {
			return nil, nil, nil, ctx.Err()
		}
		e, d, err := LoadCommitIndexAndDiffs(ctx, opts, preloadMax)
		return e, d, nil, err
	}
	treeEntries := parseDiffTreeRawZ(rawTree)
	if len(treeEntries) == 0 {
		e, d, err := LoadCommitIndexAndDiffs(ctx, opts, preloadMax)
		return e, d, nil, err
	}
	if len(treeEntries) > 64 {
		if gitSupportsDiffPairs() {
			raw, rerr := runDiffPairsSharded(ctx, opts, treeEntries, maxDiffPairsWorkers)
			if rerr == nil {
				e, d := parseCommitPatch(ctx, opts, raw, preloadMax)
				return e, d, nil, nil
			}
			if ctx.Err() != nil {
				return nil, nil, nil, ctx.Err()
			}
			if errors.Is(rerr, errPatchTooLarge) {
				e, d, err := loadCommitTwoPass(ctx, opts, preloadMax)
				return e, d, nil, err
			}
		}
		e, d, err := LoadCommitIndexAndDiffs(ctx, opts, preloadMax)
		return e, d, nil, err
	}
	shas := make([]string, 0, len(treeEntries)*2)
	for _, te := range treeEntries {
		shas = append(shas, te.oldSHA, te.newSHA)
	}
	sizes := batchObjectSizes(ctx, opts.RepoDir, shas)
	if len(sizes) == 0 {
		e, d, err := LoadCommitIndexAndDiffs(ctx, opts, preloadMax)
		return e, d, nil, err
	}
	bigSet := make(map[string]bool)
	var fastPairs, bigPairs bytes.Buffer
	fastCount := 0
	for _, te := range treeEntries {
		oldSz := sizes[te.oldSHA]
		newSz := sizes[te.newSHA]
		if oldSz > fastFirstBlobThreshold || newSz > fastFirstBlobThreshold {
			bigSet[te.path] = true
			bigPairs.Write(te.rawBytes)
		} else {
			fastCount++
			fastPairs.Write(te.rawBytes)
		}
	}
	if len(bigSet) == 0 || fastCount == 0 {
		e, d, err := LoadCommitIndexAndDiffs(ctx, opts, preloadMax)
		return e, d, nil, err
	}

	var raw []byte
	if gitSupportsDiffPairs() {
		raw, err = runDiffPairs(ctx, opts, fastPairs.Bytes())
	} else {
		args := buildGitDiffCommand(opts, "--patch", "-U3")
		args = append(args, "--", ".")
		for p := range bigSet {
			args = append(args, ":(exclude,literal)"+p)
		}
		raw, err = runGitBounded(ctx, opts.RepoDir, maxSinglePassCommitPatchBytes, args...)
	}
	if err != nil {
		e, d, err := LoadCommitIndexAndDiffs(ctx, opts, preloadMax)
		return e, d, nil, err
	}
	slices := diff.IndexPatch(raw)
	byPath := make(map[string]diff.Slice, len(slices))
	for _, sl := range slices {
		byPath[sl.Entry.Path] = sl
	}

	entries = make([]changeset.FileEntry, 0, len(treeEntries))
	var defIndices []int
	var inRangePairs bytes.Buffer
	for _, te := range treeEntries {
		idx := len(entries)
		if sl, ok := byPath[te.path]; ok {
			e := sl.Entry
			e.Index = idx
			entries = append(entries, e)
		} else if bigSet[te.path] {
			entries = append(entries, changeset.FileEntry{
				Index:   idx,
				Path:    te.path,
				OldPath: te.oldPath,
				Status:  te.status,
			})
			if idx < preloadMax {
				defIndices = append(defIndices, idx)
				inRangePairs.Write(te.rawBytes)
			}
		} else {
			// Preserve fast entries even if the patch output omitted a body (e.g. pure mode change).
			entries = append(entries, changeset.FileEntry{
				Index:   idx,
				Path:    te.path,
				OldPath: te.oldPath,
				Status:  te.status,
			})
		}
	}
	if len(defIndices) > 0 {
		deferred = &DeferredCommitPlan{
			Indices:  defIndices,
			RawPairs: inRangePairs.Bytes(),
		}
	}
	linguist.ClassifyEntries(entries, linguist.LoadGitAttributes(opts.RepoDir))
	if len(entries) == 0 || preloadMax <= 0 {
		return entries, nil, deferred, nil
	}
	n := min(len(entries), preloadMax)
	diffs = make([]changeset.FileDiff, n)
	for i := 0; i < n; i++ {
		if bigSet[entries[i].Path] {
			continue // leave Loaded: false; loaded in background right after first paint
		}
		sl, ok := byPath[entries[i].Path]
		if !ok || sl.Length <= 0 || sl.Offset < 0 || sl.Offset+sl.Length > len(raw) {
			continue
		}
		fd := diff.ParseSingleFileOpts(raw[sl.Offset:sl.Offset+sl.Length], entries[i], false)
		if fd.Binary {
			populateBinarySizes(ctx, opts, &fd)
		}
		if linguist.ClassifyDiffContent(&fd) {
			entries[i].Generated = true
		}
		diffs[i] = fd
	}
	return entries, diffs, deferred, nil
}

// LoadDeferredCommitDiffs fetches and parses deferred oversized blobs using
// `git diff-pairs -z` when available (no second tree walk), falling back to
// LoadFileDiffBatchOpts on older Git.
func LoadDeferredCommitDiffs(ctx context.Context, opts changeset.Options, entries []changeset.FileEntry, plan *DeferredCommitPlan, buildSplitRows bool) []changeset.FileDiff {
	if plan == nil || len(plan.Indices) == 0 {
		return nil
	}
	defEntries := make([]changeset.FileEntry, len(plan.Indices))
	for k, idx := range plan.Indices {
		defEntries[k] = entries[idx]
	}
	if len(plan.RawPairs) > 0 && gitSupportsDiffPairs() {
		raw, err := runDiffPairs(ctx, opts, plan.RawPairs)
		if err == nil {
			slices := diff.IndexPatch(raw)
			byPath := make(map[string]diff.Slice, len(slices))
			for _, sl := range slices {
				byPath[sl.Entry.Path] = sl
			}
			out := make([]changeset.FileDiff, len(defEntries))
			for k, e := range defEntries {
				if sl, ok := byPath[e.Path]; ok && sl.Length > 0 && sl.Offset >= 0 && sl.Offset+sl.Length <= len(raw) {
					fd := diff.ParseSingleFileOpts(raw[sl.Offset:sl.Offset+sl.Length], e, buildSplitRows)
					if fd.Binary {
						populateBinarySizes(ctx, opts, &fd)
					}
					linguist.ClassifyDiffContent(&fd)
					out[k] = fd
				} else {
					out[k] = loadSingleShowDiff(ctx, opts, e, buildSplitRows)
				}
			}
			return out
		}
	}
	return LoadFileDiffBatchOpts(ctx, opts, defEntries, buildSplitRows)
}

// populateBinarySizes fills OldSize/NewSize using persistent zero-fork
// `git cat-file --batch-check` lookups or os.Stat without reading blob contents into memory.
func populateBinarySizes(ctx context.Context, opts changeset.Options, fd *changeset.FileDiff) {
	if fd == nil || !fd.Binary || opts.RepoDir == "" {
		return
	}
	oldPath := fd.Entry.OldPath
	if oldPath == "" {
		oldPath = fd.Entry.Path
	}
	var oldRef, newRef string
	newFromDisk := false
	switch opts.Source {
	case changeset.SourceShow:
		target := opts.Target
		if target == "" {
			target = "HEAD"
		}
		oldRef = target + "^"
		newRef = target
	case changeset.SourceRange:
		oldRef = opts.From
		if oldRef == "" {
			oldRef = "HEAD"
		}
		newRef = opts.To
		if newRef == "" {
			newRef = "HEAD"
		}
	case changeset.SourceRef:
		oldRef = opts.Target
		if oldRef == "" {
			oldRef = "HEAD"
		}
		newFromDisk = true
	case changeset.SourceStaged, changeset.SourceWorkingTree:
		oldRef = indexBase(opts)
		newFromDisk = opts.Source == changeset.SourceWorkingTree && !opts.Staged
	default:
		return
	}

	var (
		oldSz   int64
		newSz   int64
		gotOld  bool
		gotNew  bool
		oldSpec string
		newSpec string
		specs   []string
	)
	if fd.Entry.Status != changeset.StatusAdded {
		oldSpec = oldRef + ":" + oldPath
		specs = append(specs, oldSpec)
	}
	if fd.Entry.Status != changeset.StatusDeleted && !newFromDisk {
		newSpec = newRef + ":" + fd.Entry.Path
		specs = append(specs, newSpec)
	}
	if len(specs) > 0 {
		if sizes := batchObjectSizes(ctx, opts.RepoDir, specs); len(sizes) > 0 {
			if oldSpec != "" {
				oldSz, gotOld = sizes[oldSpec]
			}
			if newSpec != "" {
				newSz, gotNew = sizes[newSpec]
			}
		}
	}
	if fd.Entry.Status != changeset.StatusDeleted && newFromDisk && isSafeRelPath(fd.Entry.Path) {
		if root, err := os.OpenRoot(opts.RepoDir); err == nil {
			defer func() { _ = root.Close() }()
			if info, err := root.Lstat(filepath.Clean(fd.Entry.Path)); err == nil && info.Mode().IsRegular() {
				newSz = info.Size()
				gotNew = true
			}
		}
	}
	if gotOld {
		fd.OldSize = oldSz
	}
	if gotNew {
		fd.NewSize = newSz
	}
	fd.HasSizes = gotOld || gotNew
}

// RefreshEntriesStats refreshes numstat/status for a subset of paths after a watch event
// in a single `git diff --raw --numstat -z` invocation with --literal-pathspecs.
func RefreshEntriesStats(ctx context.Context, opts changeset.Options, paths []string) (map[string]changeset.FileEntry, error) {
	if len(paths) == 0 {
		return nil, nil
	}
	if err := validateRefOpts(opts); err != nil {
		return nil, err
	}
	args := buildGitDiffCommand(opts, "--raw", "--no-abbrev", "--numstat", "-z")
	args = append(args, "--")
	args = append(args, paths...)

	rawOut, err := runGitLiteral(ctx, opts.RepoDir, args...)
	if err != nil {
		return nil, err
	}

	entries, numMap := parseRawAndNumstatZ(rawOut)
	out := make(map[string]changeset.FileEntry, len(entries))
	for _, e := range entries {
		if st, ok := numMap[e.Path]; ok {
			e.Added = st.added
			e.Deleted = st.deleted
			e.Binary = st.binary
		}
		out[e.Path] = e
	}
	return out, nil
}

// HasUntrackedPaths reports whether any of paths is a non-ignored untracked file
// when untracked files are included in opts.
func HasUntrackedPaths(ctx context.Context, opts changeset.Options, paths []string) bool {
	if len(paths) == 0 || opts.ExcludeUntracked || opts.Staged ||
		(opts.Source != changeset.SourceWorkingTree && opts.Source != changeset.SourceRef) {
		return false
	}
	args := make([]string, 0, 5+len(paths))
	args = append(args, "ls-files", "--others", "--exclude-standard", "-z", "--")
	args = append(args, paths...)
	raw, err := runGitLiteral(ctx, opts.RepoDir, args...)
	if err != nil {
		return false
	}
	return len(bytes.TrimRight(raw, "\x00")) > 0
}

// Match the working directory passed to git diff --no-index.
func comparisonPath(opts changeset.Options, path string) string {
	if path == "" || filepath.IsAbs(path) || opts.RepoDir == "" {
		return path
	}
	return filepath.Join(opts.RepoDir, path)
}

func loadFilesIndex(ctx context.Context, opts changeset.Options) ([]changeset.FileEntry, error) {
	for _, path := range []string{opts.From, opts.To} {
		info, err := os.Stat(comparisonPath(opts, path))
		if err != nil {
			return nil, err
		}
		if !info.Mode().IsRegular() && path != os.DevNull {
			return nil, fmt.Errorf("--files requires regular files: %s", path)
		}
	}
	args := []string{"diff", "--no-index", "--no-color", "--no-ext-diff", "--numstat", "-z"}
	args = appendIgnoreFlags(args, opts)
	args = append(args, "--", opts.From, opts.To)
	raw, err := runGitAllowDiffExit(ctx, opts.RepoDir, args...)
	if err != nil {
		return nil, err
	}
	numMap := parseNumstatZ(raw)
	label := filepath.Base(opts.To)
	if label == "" || label == "." {
		label = filepath.Base(opts.From)
	}
	e := changeset.FileEntry{
		Index:   0,
		Path:    label,
		OldPath: filepath.Base(opts.From),
		Status:  changeset.StatusModified,
	}
	for _, st := range numMap {
		e.Added = st.added
		e.Deleted = st.deleted
		e.Binary = st.binary
		break
	}
	linguist.ClassifyEntry(&e, linguist.LoadGitAttributes(opts.RepoDir))
	return []changeset.FileEntry{e}, nil
}

func loadUntrackedFile(repoDir string, entry changeset.FileEntry) changeset.FileDiff {
	if repoDir == "" || !isSafeRelPath(entry.Path) {
		return changeset.FileDiff{Entry: entry, Loaded: true, LoadErr: fmt.Errorf("unsafe untracked path %q", entry.Path)}
	}
	clean := filepath.Clean(entry.Path)
	full := filepath.Join(repoDir, clean)
	linfo, lerr := os.Lstat(full)
	if lerr != nil {
		return changeset.FileDiff{Entry: entry, Loaded: true, LoadErr: lerr}
	}
	if linfo.Mode()&os.ModeSymlink != 0 {
		target, _ := os.Readlink(full)
		return diff.BuildUntrackedDiff(entry, []byte("symlink -> "+target+"\n"))
	}
	root, err := os.OpenRoot(repoDir)
	if err != nil {
		return changeset.FileDiff{Entry: entry, Loaded: true, LoadErr: err}
	}
	defer func() { _ = root.Close() }()

	info, err := root.Lstat(clean)
	if err != nil {
		return changeset.FileDiff{Entry: entry, Loaded: true, LoadErr: err}
	}
	if info.IsDir() {
		return changeset.FileDiff{Entry: entry, Loaded: true, Skipped: true, SkipReason: "directory"}
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return changeset.FileDiff{Entry: entry, Loaded: true, Skipped: true, SkipReason: "special file"}
	}
	if entry.Binary || linguist.IsBinaryPath(entry.Path) {
		entry.Binary = true
		entry.Added = 0
		entry.Deleted = 0
		return changeset.FileDiff{
			Entry:    entry,
			Binary:   true,
			Loaded:   true,
			NewSize:  info.Size(),
			HasSizes: true,
		}
	}
	if info.Size() > maxUntrackedBytes {
		return changeset.FileDiff{
			Entry:      entry,
			Loaded:     true,
			Skipped:    true,
			SkipReason: fmt.Sprintf("untracked file too large (%d KiB > 1024 KiB)", info.Size()/1024),
		}
	}
	content, err := root.ReadFile(clean)
	if err != nil {
		return changeset.FileDiff{Entry: entry, Loaded: true, LoadErr: err}
	}
	// Binary check: NUL byte in the first 8 KiB or %PDF- document magic header.
	if linguist.IsBinaryContent(entry.Path, content) {
		entry.Binary = true
		entry.Added = 0
		entry.Deleted = 0
		return changeset.FileDiff{
			Entry:    entry,
			Binary:   true,
			Loaded:   true,
			NewSize:  info.Size(),
			HasSizes: true,
		}
	}
	fd := diff.BuildUntrackedDiff(entry, content)
	linguist.ClassifyDiffContent(&fd)
	return fd
}

func buildGitDiffCommand(opts changeset.Options, modeFlags ...string) []string {
	var args []string
	var revs []string
	switch opts.Source {
	case changeset.SourceStaged:
		args = []string{"diff", "--cached", "-M", "--no-color", "--no-ext-diff"}
		if opts.Target != "" {
			revs = []string{opts.Target}
		}
	case changeset.SourceRef:
		args = []string{"diff", "-M", "--no-color", "--no-ext-diff"}
		target := opts.Target
		if target == "" {
			target = "HEAD"
		}
		revs = []string{target}
	case changeset.SourceRange:
		args = []string{"diff", "-M", "--no-color", "--no-ext-diff"}
		from, to := opts.From, opts.To
		if from == "" {
			from = "HEAD"
		}
		if to == "" {
			to = "HEAD"
		}
		revs = []string{from, to}
	case changeset.SourceShow:
		target := opts.Target
		if target == "" {
			target = "HEAD"
		}
		args = []string{"show", "--first-parent", "--format=", "-M", "--no-color", "--no-ext-diff"}
		revs = []string{target}
	default:
		if opts.Staged {
			args = []string{"diff", "--cached", "-M", "--no-color", "--no-ext-diff"}
			if opts.Target != "" {
				revs = []string{opts.Target}
			}
		} else {
			args = []string{"diff", "-M", "--no-color", "--no-ext-diff"}
		}
	}
	args = append(args, modeFlags...)
	args = appendIgnoreFlags(args, opts)
	if len(revs) > 0 {
		args = append(args, "--end-of-options")
		args = append(args, revs...)
	}
	return args
}

func appendIgnoreFlags(args []string, opts changeset.Options) []string {
	switch opts.IgnoreMode.Effective(opts.IgnoreWhitespace) {
	case changeset.IgnoreTrimWhitespace:
		return append(args, "--ignore-space-at-eol")
	case changeset.IgnoreWhitespace:
		return append(args, "-w")
	case changeset.IgnoreWhitespaceEmpty, changeset.IgnoreImportsFormat:
		return append(args, "-w", "--ignore-blank-lines")
	default:
		return args
	}
}

func appendPathspecs(args []string, pathspecs []string) []string {
	args = append(args, "--")
	return append(args, pathspecs...)
}

func runGit(ctx context.Context, dir string, args ...string) ([]byte, error) {
	return runGitWithPrefix(ctx, dir, false, nil, args...)
}

func runGitLiteral(ctx context.Context, dir string, args ...string) ([]byte, error) {
	return runGitWithPrefix(ctx, dir, true, nil, args...)
}

func runGitWithPrefix(ctx context.Context, dir string, literalPathspecs bool, input io.Reader, args ...string) ([]byte, error) {
	// Force canonical a/ and b/ diff prefixes regardless of user diff.mnemonicPrefix / diff.noprefix config,
	// and disable optional index locks so read-only queries never contend or trigger .git/index watch churn.
	fullArgs := make([]string, 0, len(args)+6)
	if literalPathspecs {
		fullArgs = append(fullArgs, "--literal-pathspecs")
	}
	fullArgs = append(fullArgs, "-c", "diff.mnemonicPrefix=false", "-c", "diff.noprefix=false")
	fullArgs = append(fullArgs, args...)
	cmd := exec.CommandContext(ctx, "git", fullArgs...)
	if dir != "" {
		cmd.Dir = dir
	}
	cmd.Stdin = input
	cmd.Env = gitEnv()
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if stderr.Len() > 0 {
			return nil, fmt.Errorf("git %s: %s", args[0], strings.TrimSpace(stderr.String()))
		}
		return nil, fmt.Errorf("git %s: %w", args[0], err)
	}
	return stdout.Bytes(), nil
}

// runGitAllowDiffExit runs git diff --no-index where exit code 1 means "files differ".
func runGitAllowDiffExit(ctx context.Context, dir string, args ...string) ([]byte, error) {
	fullArgs := make([]string, 0, len(args)+4)
	fullArgs = append(fullArgs, "-c", "diff.mnemonicPrefix=false", "-c", "diff.noprefix=false")
	fullArgs = append(fullArgs, args...)
	cmd := exec.CommandContext(ctx, "git", fullArgs...)
	if dir != "" {
		cmd.Dir = dir
	}
	cmd.Env = gitEnv()
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) && ee.ExitCode() == 1 {
			return stdout.Bytes(), nil
		}
		if stderr.Len() > 0 {
			return nil, fmt.Errorf("git %s: %s", args[0], strings.TrimSpace(stderr.String()))
		}
		return nil, fmt.Errorf("git %s: %w", args[0], err)
	}
	return stdout.Bytes(), nil
}

func statusFromLetter(ch byte) changeset.ChangeStatus {
	switch ch {
	case 'A':
		return changeset.StatusAdded
	case 'D':
		return changeset.StatusDeleted
	case 'R':
		return changeset.StatusRenamed
	case 'C':
		return changeset.StatusCopied
	case 'T':
		return changeset.StatusTypeChanged
	case 'U':
		return changeset.StatusUnmerged
	default:
		return changeset.StatusModified
	}
}

// parseRawAndNumstatZ parses the combined NUL-delimited output of
// `git diff --raw --numstat -z` in a single pass.
func parseRawAndNumstatZ(raw []byte) ([]changeset.FileEntry, map[string]numStat) {
	if len(raw) == 0 {
		return nil, map[string]numStat{}
	}
	tokens := bytes.Split(raw, []byte{0})
	entries := make([]changeset.FileEntry, 0, len(tokens)/3)
	entryIdxByPath := make(map[string]int, len(tokens)/3)
	nums := make(map[string]numStat, len(tokens)/3)

	upsertEntry := func(fe changeset.FileEntry) {
		if idx, exists := entryIdxByPath[fe.Path]; exists {
			if fe.Status == changeset.StatusUnmerged {
				entries[idx].Status = changeset.StatusUnmerged
			}
			if entries[idx].OldPath == "" && fe.OldPath != "" {
				entries[idx].OldPath = fe.OldPath
			}
			return
		}
		entryIdxByPath[fe.Path] = len(entries)
		entries = append(entries, fe)
	}

	for i := 0; i < len(tokens); i++ {
		tok := tokens[i]
		if len(tok) == 0 {
			continue
		}
		// --raw header token: ":100644 100644 oldOID newOID M" (or R100 / C100 / U)
		if tok[0] == ':' && bytes.IndexByte(tok, '\t') < 0 {
			sp := bytes.LastIndexByte(tok, ' ')
			if sp < 0 || sp+1 >= len(tok) {
				continue
			}
			ch := tok[sp+1]
			if ch == 'R' || ch == 'C' {
				if i+2 >= len(tokens) {
					break
				}
				upsertEntry(changeset.FileEntry{
					RawIdentity: string(tok[:sp]),
					OldPath:     string(tokens[i+1]),
					Path:        string(tokens[i+2]),
					Status:      statusFromLetter(ch),
				})
				i += 2
			} else {
				if i+1 >= len(tokens) {
					break
				}
				upsertEntry(changeset.FileEntry{
					RawIdentity: string(tok[:sp]),
					Path:        string(tokens[i+1]),
					Status:      statusFromLetter(ch),
				})
				i++
			}
			continue
		}

		// --numstat header token: "add\tdel\tpath" or "add\tdel\t" followed by old\0new\0
		parts := bytes.SplitN(tok, []byte{'\t'}, 3)
		if len(parts) < 3 {
			continue
		}
		st := numStat{}
		if bytes.Equal(parts[0], []byte("-")) || bytes.Equal(parts[1], []byte("-")) {
			st.binary = true
		} else {
			if a, err1 := strconv.Atoi(string(parts[0])); err1 == nil {
				st.added = a
			}
			if d, err2 := strconv.Atoi(string(parts[1])); err2 == nil {
				st.deleted = d
			}
		}
		path := string(parts[2])
		if path == "" && i+2 < len(tokens) {
			path = string(tokens[i+2])
			i += 2
		}
		if prev, exists := nums[path]; exists {
			if st.binary {
				prev.binary = true
			}
			if st.added > prev.added {
				prev.added = st.added
			}
			if st.deleted > prev.deleted {
				prev.deleted = st.deleted
			}
			nums[path] = prev
		} else {
			nums[path] = st
		}
	}
	return entries, nums
}

type numStat struct {
	added   int
	deleted int
	binary  bool
}

func parseNumstatZ(raw []byte) map[string]numStat {
	_, nums := parseRawAndNumstatZ(raw)
	return nums
}
