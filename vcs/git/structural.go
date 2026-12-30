package git

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/analytically/gdiff/core/changeset"
	"github.com/analytically/gdiff/diff"
)

// AnalyzeStructural runs pure-Go moved-block detection across the patch and Go AST
// declaration diffing for every changed .go file. If ref is empty, it inspects the
// working tree against HEAD.
func AnalyzeStructural(ctx context.Context, repoDir, ref string, pathspecs []string) (diff.StructuralReport, error) {
	return AnalyzeStructuralWithOptions(ctx, repoDir, ref, pathspecs, false)
}

// AnalyzeStructuralWithOptions runs pure-Go moved-block detection and Go AST
// declaration diffing, optionally suppressing comment-only moved blocks.
func AnalyzeStructuralWithOptions(ctx context.Context, repoDir, ref string, pathspecs []string, ignoreComments bool) (diff.StructuralReport, error) {
	if ref != "" {
		if err := validateGitRef(ref); err != nil {
			return diff.StructuralReport{}, err
		}
	}
	var args []string
	if ref == "" {
		args = []string{"diff", "-M", "--no-color", "--no-ext-diff", "-U3", "--end-of-options", "HEAD"}
	} else {
		args = []string{"show", "--first-parent", "--format=", "--patch", "-M", "--no-color", "--no-ext-diff", "-U3", "--end-of-options", ref}
	}
	if len(pathspecs) > 0 {
		args = append(append(args, "--"), pathspecs...)
	}
	patchOut, err := runGit(ctx, repoDir, args...)
	if err != nil {
		return diff.StructuralReport{}, err
	}
	return analyzeStructuralFromPatchOpts(ctx, repoDir, ref, patchOut, ignoreComments), nil
}

func readSafeWorkFile(repoDir, rel string, maxBytes int64) []byte {
	if repoDir == "" || !isSafeRelPath(rel) {
		return nil
	}
	root, err := os.OpenRoot(repoDir)
	if err != nil {
		return nil
	}
	defer func() { _ = root.Close() }()
	clean := filepath.Clean(rel)
	info, err := root.Lstat(clean)
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxBytes {
		return nil
	}
	b, err := root.ReadFile(clean)
	if err != nil {
		return nil
	}
	return b
}

// ReadNewSideFile reads the new-side content of relPath for opts (from disk for working tree /
// SourceFiles, from the index for SourceStaged, or from the target commit for SourceShow /
// SourceRange / SourceStash), bounded to maxBytes and confined against symlinks.
func ReadNewSideFile(ctx context.Context, opts changeset.Options, relPath string, maxBytes int64) ([]byte, error) {
	if maxBytes <= 0 {
		maxBytes = 2 << 20
	}
	switch opts.Source {
	case changeset.SourcePatch:
		return nil, fmt.Errorf("source unavailable for patch input")
	case changeset.SourceFiles:
		if opts.To == "" {
			return nil, fmt.Errorf("missing target file")
		}
		path := comparisonPath(opts, opts.To)
		info, err := os.Stat(path)
		if err != nil {
			return nil, err
		}
		if !info.Mode().IsRegular() || info.Size() > maxBytes {
			return nil, fmt.Errorf("target file unsuitable or exceeds %d bytes", maxBytes)
		}
		return os.ReadFile(path)
	}
	if opts.RepoDir == "" || !isSafeRelPath(relPath) {
		return nil, fmt.Errorf("invalid repository or path %q", relPath)
	}
	if err := validateRefOpts(opts); err != nil {
		return nil, err
	}
	clean := filepath.ToSlash(filepath.Clean(relPath))
	var spec string
	switch opts.Source {
	case changeset.SourceShow:
		target := opts.Target
		if target == "" {
			target = "HEAD"
		}
		spec = target + ":" + clean
	case changeset.SourceRange:
		to := opts.To
		if to == "" {
			to = "HEAD"
		}
		spec = to + ":" + clean
	case changeset.SourceStaged:
		spec = ":" + clean
	case changeset.SourceStash:
		target := opts.Target
		if target == "" {
			target = "stash@{0}"
		}
		spec = target + ":" + clean
	default:
		if opts.Staged {
			spec = ":" + clean
		}
	}
	if spec != "" {
		return readBlobBounded(ctx, opts.RepoDir, spec, maxBytes)
	}
	data := readSafeWorkFile(opts.RepoDir, filepath.Clean(relPath), maxBytes)
	if data == nil {
		// Distinguish empty regular file from missing/symlink/oversized file.
		root, err := os.OpenRoot(opts.RepoDir)
		if err != nil {
			return nil, err
		}
		defer func() { _ = root.Close() }()
		info, err := root.Lstat(filepath.Clean(relPath))
		if err != nil {
			return nil, err
		}
		if !info.Mode().IsRegular() || info.Size() > maxBytes {
			return nil, fmt.Errorf("worktree file unsuitable")
		}
		return []byte{}, nil
	}
	return data, nil
}

// indexBase returns the Git prefix before ":" on the old side of an index-related diff.
// An empty prefix selects the index itself.
func indexBase(opts changeset.Options) string {
	if opts.Source == changeset.SourceStaged || opts.Staged {
		if opts.Target != "" {
			return opts.Target
		}
		return "HEAD"
	}
	return ""
}

// ReadOldSideFile reads the old-side content of relPath for opts (e.g. for deleted files or
// pre-change snapshots), bounded to maxBytes and confined against symlinks.
func ReadOldSideFile(ctx context.Context, opts changeset.Options, relPath string, maxBytes int64) ([]byte, error) {
	if maxBytes <= 0 {
		maxBytes = 2 << 20
	}
	switch opts.Source {
	case changeset.SourcePatch:
		return nil, fmt.Errorf("source unavailable for patch input")
	case changeset.SourceFiles:
		if opts.From == "" {
			return nil, fmt.Errorf("missing source file")
		}
		path := comparisonPath(opts, opts.From)
		info, err := os.Stat(path)
		if err != nil {
			return nil, err
		}
		if !info.Mode().IsRegular() || info.Size() > maxBytes {
			return nil, fmt.Errorf("source file unsuitable or exceeds %d bytes", maxBytes)
		}
		return os.ReadFile(path)
	}
	if opts.RepoDir == "" || !isSafeRelPath(relPath) {
		return nil, fmt.Errorf("invalid repository or path %q", relPath)
	}
	if err := validateRefOpts(opts); err != nil {
		return nil, err
	}
	clean := filepath.ToSlash(filepath.Clean(relPath))
	var spec string
	switch opts.Source {
	case changeset.SourceShow:
		target := opts.Target
		if target == "" {
			target = "HEAD"
		}
		spec = target + "^:" + clean
	case changeset.SourceRange:
		from := opts.From
		if from == "" {
			from = "HEAD"
		}
		spec = from + ":" + clean
	case changeset.SourceRef:
		target := opts.Target
		if target == "" {
			target = "HEAD"
		}
		spec = target + ":" + clean
	case changeset.SourceStash:
		target := opts.Target
		if target == "" {
			target = "stash@{0}"
		}
		spec = target + "^:" + clean
	default:
		spec = indexBase(opts) + ":" + clean
	}
	return readBlobBounded(ctx, opts.RepoDir, spec, maxBytes)
}

func analyzeStructuralFromPatch(ctx context.Context, repoDir, ref string, patchOut []byte) diff.StructuralReport {
	return analyzeStructuralFromPatchOpts(ctx, repoDir, ref, patchOut, false)
}

func analyzeStructuralFromPatchOpts(ctx context.Context, repoDir, ref string, patchOut []byte, ignoreComments bool) diff.StructuralReport {
	slices := diff.IndexPatch(patchOut)
	diffs := make([]changeset.FileDiff, 0, len(slices))
	var rep diff.StructuralReport

	type goFileJob struct {
		path    string
		oldSpec string
		newSpec string
		newDisk bool
	}
	var jobs []goFileJob
	for _, sl := range slices {
		fd := diff.ParseSingleFile(patchOut[sl.Offset:sl.Offset+sl.Length], sl.Entry)
		diffs = append(diffs, fd)
		if !strings.HasSuffix(sl.Entry.Path, ".go") || fd.Binary {
			continue
		}
		oldPath := sl.Entry.Path
		if sl.Entry.OldPath != "" {
			oldPath = sl.Entry.OldPath
		}
		var job goFileJob
		job.path = sl.Entry.Path
		if ref == "" {
			if sl.Entry.Status != changeset.StatusAdded && sl.Entry.Status != changeset.StatusUntracked {
				job.oldSpec = "HEAD:" + oldPath
			}
			if sl.Entry.Status != changeset.StatusDeleted {
				job.newDisk = true
			}
		} else {
			if sl.Entry.Status != changeset.StatusAdded {
				job.oldSpec = ref + "^:" + oldPath
			}
			if sl.Entry.Status != changeset.StatusDeleted {
				job.newSpec = ref + ":" + sl.Entry.Path
			}
		}
		jobs = append(jobs, job)
	}
	const maxStructuralBatchFiles = 32
	for start := 0; start < len(jobs); start += maxStructuralBatchFiles {
		end := min(start+maxStructuralBatchFiles, len(jobs))
		chunkJobs := jobs[start:end]
		chunkSpecs := make([]string, 0, len(chunkJobs)*2)
		for _, job := range chunkJobs {
			if job.oldSpec != "" {
				chunkSpecs = append(chunkSpecs, job.oldSpec)
			}
			if job.newSpec != "" {
				chunkSpecs = append(chunkSpecs, job.newSpec)
			}
		}
		blobs := readBlobsBounded(ctx, repoDir, chunkSpecs, 2<<20)
		for _, job := range chunkJobs {
			var oldSrc, newSrc []byte
			if job.oldSpec != "" {
				oldSrc = blobs[job.oldSpec]
			}
			if job.newDisk {
				newSrc = readSafeWorkFile(repoDir, job.path, 2<<20)
			} else if job.newSpec != "" {
				newSrc = blobs[job.newSpec]
			}
			if changes := diff.AnalyzeGoFile(job.path, oldSrc, newSrc); len(changes) > 0 {
				rep.Symbols = append(rep.Symbols, changes...)
			}
		}
	}
	rep.Moved = diff.DetectMovedBlocksOpts(diffs, 3, ignoreComments)
	return rep
}

// LoadFileStructuralDiff loads the old and new versions of entry according to opts
// and builds a pure-Go AST structural FileDiff (or difft AST diff) for supported languages.
func LoadFileStructuralDiff(ctx context.Context, opts changeset.Options, entry changeset.FileEntry) (changeset.FileDiff, bool) {
	if entry.Binary || !diff.SupportsStructuralDiff(entry.Path) {
		return changeset.FileDiff{}, false
	}
	if opts.Source == changeset.SourcePatch || opts.Source == changeset.SourceStash {
		return changeset.FileDiff{}, false
	}
	sopts := diff.StructuralOptions{IgnoreComments: opts.IgnoreComments}
	dopts := diff.DifftOptions{TabWidth: opts.TabWidth, IgnoreComments: opts.IgnoreComments}
	if opts.Source == changeset.SourceFiles {
		oldSrc, err1 := ReadOldSideFile(ctx, opts, entry.Path, 2<<20)
		newSrc, err2 := ReadNewSideFile(ctx, opts, entry.Path, 2<<20)
		if err1 != nil || err2 != nil {
			return changeset.FileDiff{}, false
		}
		if fd, ok := diff.BuildStructuralFileDiffWithOptions(entry, oldSrc, newSrc, sopts); ok {
			return fd, true
		}
		return diff.BuildDifftStructuralDiffWithOptions(ctx, entry, oldSrc, newSrc, dopts)
	}
	if opts.RepoDir == "" {
		return changeset.FileDiff{}, false
	}
	if err := validateRefOpts(opts); err != nil {
		return changeset.FileDiff{}, false
	}
	oldPath := entry.Path
	if entry.OldPath != "" {
		oldPath = entry.OldPath
	}
	if !isSafeRelPath(oldPath) || !isSafeRelPath(entry.Path) {
		return changeset.FileDiff{}, false
	}
	cleanOld := filepath.Clean(oldPath)
	cleanNew := filepath.Clean(entry.Path)

	var oldSpec, newSpec string
	var newFromDisk bool
	switch opts.Source {
	case changeset.SourceShow:
		target := opts.Target
		if target == "" {
			target = "HEAD"
		}
		if entry.Status != changeset.StatusAdded {
			oldSpec = target + "^:" + cleanOld
		}
		if entry.Status != changeset.StatusDeleted {
			newSpec = target + ":" + cleanNew
		}
	case changeset.SourceRange:
		from, to := opts.From, opts.To
		if from == "" {
			from = "HEAD"
		}
		if to == "" {
			to = "HEAD"
		}
		if entry.Status != changeset.StatusAdded {
			oldSpec = from + ":" + cleanOld
		}
		if entry.Status != changeset.StatusDeleted {
			newSpec = to + ":" + cleanNew
		}
	case changeset.SourceRef:
		target := opts.Target
		if target == "" {
			target = "HEAD"
		}
		if entry.Status != changeset.StatusAdded {
			oldSpec = target + ":" + cleanOld
		}
		newFromDisk = entry.Status != changeset.StatusDeleted
	case changeset.SourceStaged:
		if entry.Status != changeset.StatusAdded {
			oldSpec = indexBase(opts) + ":" + cleanOld
		}
		if entry.Status != changeset.StatusDeleted {
			newSpec = ":" + cleanNew
		}
	default:
		if opts.Staged {
			if entry.Status != changeset.StatusAdded {
				oldSpec = indexBase(opts) + ":" + cleanOld
			}
			if entry.Status != changeset.StatusDeleted {
				newSpec = ":" + cleanNew
			}
		} else {
			if entry.Status != changeset.StatusAdded && entry.Status != changeset.StatusUntracked {
				oldSpec = indexBase(opts) + ":" + cleanOld
			}
			newFromDisk = entry.Status != changeset.StatusDeleted
		}
	}
	var specs []string
	if oldSpec != "" {
		specs = append(specs, oldSpec)
	}
	if newSpec != "" {
		specs = append(specs, newSpec)
	}
	blobs := readBlobsBounded(ctx, opts.RepoDir, specs, 2<<20)
	var oldSrc, newSrc []byte
	if oldSpec != "" {
		oldSrc = blobs[oldSpec]
	}
	if newFromDisk {
		newSrc = readSafeWorkFile(opts.RepoDir, cleanNew, 2<<20)
	} else if newSpec != "" {
		newSrc = blobs[newSpec]
	}
	if fd, ok := diff.BuildStructuralFileDiffWithOptions(entry, oldSrc, newSrc, sopts); ok {
		return fd, true
	}
	return diff.BuildDifftStructuralDiffWithOptions(ctx, entry, oldSrc, newSrc, dopts)
}
