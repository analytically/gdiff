// Package git loads diffs, commits, blame, and structural views from Git repositories.
package git

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"github.com/analytically/gdiff/core/changeset"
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
		entries := make([]changeset.FileEntry, len(slices))
		for i, sl := range slices {
			fd := diff.ParseSingleFile(raw[sl.Offset:sl.Offset+sl.Length], sl.Entry)
			e := fd.Entry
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
		args := buildGitDiffCommand(opts, "--raw", "--numstat", "-z")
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
		return diff.ParseSingleFile(opts.RawPatch[start:end], entry)

	case changeset.SourceFiles:
		args := []string{"diff", "--no-index", "--no-color", "--no-ext-diff", "-U3"}
		args = appendIgnoreFlags(args, opts)
		args = append(args, "--", opts.From, opts.To)
		raw, err := runGitAllowDiffExit(ctx, opts.RepoDir, args...)
		if err != nil {
			return changeset.FileDiff{Entry: entry, Loaded: true, LoadErr: err}
		}
		return diff.ParseSingleFile(raw, entry)

	case changeset.SourceStash:
		if err := validateRefOpts(opts); err != nil {
			return changeset.FileDiff{Entry: entry, Loaded: true, LoadErr: err}
		}
		raw, err := runStashPatch(ctx, opts)
		if err != nil {
			return changeset.FileDiff{Entry: entry, Loaded: true, LoadErr: err}
		}
		return parseMatchingSlice(raw, entry)
	}

	if err := validateRefOpts(opts); err != nil {
		return changeset.FileDiff{Entry: entry, Loaded: true, LoadErr: err}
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
				out[i] = diff.ParseSingleFile(raw[sl.Offset:sl.Offset+sl.Length], e)
			} else {
				out[i] = changeset.FileDiff{Entry: e, Loaded: true}
			}
		}
		return out
	}
	if len(entries) == 1 || opts.Source == changeset.SourcePatch || opts.Source == changeset.SourceFiles {
		for i, e := range entries {
			out[i] = LoadFileDiff(ctx, opts, e)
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
		out[i] = diff.ParseSingleFile(raw[sl.Offset:sl.Offset+sl.Length], e)
		if out[i].Binary {
			populateBinarySizes(ctx, opts, &out[i])
		}
	}
	return out
}

// populateBinarySizes fills OldSize/NewSize using instant O(1) git object-header
// lookups (`git cat-file -s`) or os.Stat without reading blob contents into memory.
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
	case changeset.SourceStaged:
		oldRef = opts.Target
		if oldRef == "" {
			oldRef = "HEAD"
		}
		newRef = "" // index entry via ":<path>"
	case changeset.SourceWorkingTree:
		if opts.Staged {
			oldRef = "HEAD"
			newRef = ""
		} else {
			oldRef = "HEAD"
			newFromDisk = true
		}
	default:
		return
	}

	var (
		wg     sync.WaitGroup
		oldSz  int64
		newSz  int64
		gotOld bool
		gotNew bool
	)
	if fd.Entry.Status != changeset.StatusAdded {
		wg.Add(1)
		go func() {
			defer wg.Done()
			oldSz, gotOld = gitObjectSize(ctx, opts.RepoDir, oldRef+":"+oldPath)
		}()
	}
	if fd.Entry.Status != changeset.StatusDeleted {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if newFromDisk {
				if isSafeRelPath(fd.Entry.Path) {
					if root, err := os.OpenRoot(opts.RepoDir); err == nil {
						defer func() { _ = root.Close() }()
						if info, err := root.Lstat(filepath.Clean(fd.Entry.Path)); err == nil && info.Mode().IsRegular() {
							newSz = info.Size()
							gotNew = true
						}
					}
				}
			} else {
				newSz, gotNew = gitObjectSize(ctx, opts.RepoDir, newRef+":"+fd.Entry.Path)
			}
		}()
	}
	wg.Wait()
	if gotOld {
		fd.OldSize = oldSz
	}
	if gotNew {
		fd.NewSize = newSz
	}
	fd.HasSizes = gotOld || gotNew
}

func gitObjectSize(ctx context.Context, repoDir, spec string) (int64, bool) {
	out, err := runGit(ctx, repoDir, "cat-file", "-s", "--end-of-options", spec)
	if err != nil {
		return 0, false
	}
	n, err := strconv.ParseInt(strings.TrimSpace(string(out)), 10, 64)
	if err != nil || n < 0 {
		return 0, false
	}
	return n, true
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
	args := buildGitDiffCommand(opts, "--raw", "--numstat", "-z")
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

func loadFilesIndex(ctx context.Context, opts changeset.Options) ([]changeset.FileEntry, error) {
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
	// Binary check: NUL byte in the first 8 KiB.
	sample := content
	if len(sample) > 8192 {
		sample = sample[:8192]
	}
	if bytes.IndexByte(sample, 0) >= 0 {
		entry.Binary = true
		return changeset.FileDiff{Entry: entry, Binary: true, Loaded: true}
	}
	return diff.BuildUntrackedDiff(entry, content)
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
	if len(pathspecs) == 0 {
		return args
	}
	args = append(args, "--")
	return append(args, pathspecs...)
}

func runGit(ctx context.Context, dir string, args ...string) ([]byte, error) {
	return runGitWithPrefix(ctx, dir, false, args...)
}

func runGitLiteral(ctx context.Context, dir string, args ...string) ([]byte, error) {
	return runGitWithPrefix(ctx, dir, true, args...)
}

func runGitWithPrefix(ctx context.Context, dir string, literalPathspecs bool, args ...string) ([]byte, error) {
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
	cmd.Env = append(os.Environ(), "GIT_OPTIONAL_LOCKS=0")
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
	cmd.Env = append(os.Environ(), "GIT_OPTIONAL_LOCKS=0")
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
					OldPath: string(tokens[i+1]),
					Path:    string(tokens[i+2]),
					Status:  statusFromLetter(ch),
				})
				i += 2
			} else {
				if i+1 >= len(tokens) {
					break
				}
				upsertEntry(changeset.FileEntry{
					Path:   string(tokens[i+1]),
					Status: statusFromLetter(ch),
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
