package git

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
)

const maxCatFileRepos = 4

// gitEnv returns the process environment with read-only safety flags:
//   - GIT_OPTIONAL_LOCKS=0 prevents index lock contention and watch churn.
//   - GIT_NO_LAZY_FETCH=1 prevents partial clones from stalling on network fetches.
func gitEnv() []string {
	return append(os.Environ(), "GIT_OPTIONAL_LOCKS=0", "GIT_NO_LAZY_FETCH=1")
}

type catFileWorker struct {
	mu        sync.Mutex
	repoDir   string
	mode      string // "--batch-check" or "--batch"
	indexPath string
	indexInfo os.FileInfo
	closed    bool
	cmd       *exec.Cmd
	stdin     io.WriteCloser
	stdout    *bufio.Reader
}

func (w *catFileWorker) shutdownLocked() {
	w.closed = true
	w.closeLocked()
}

func (w *catFileWorker) closeLocked() {
	if w.stdin != nil {
		_ = w.stdin.Close()
		w.stdin = nil
	}
	if w.cmd != nil && w.cmd.Process != nil {
		_ = w.cmd.Process.Kill()
		_, _ = w.cmd.Process.Wait()
	}
	w.cmd = nil
	w.stdout = nil
}

// A long-lived cat-file caches the index on its first :path lookup. Git
// atomically replaces the index, so restart only workers that read an older
// index. Resolve its path through Git for linked worktrees and alternate indexes.
func (w *catFileWorker) refreshIndexLocked() {
	if w.indexPath == "" {
		cmd := exec.Command("git", "rev-parse", "--path-format=absolute", "--git-path", "index")
		cmd.Dir, cmd.Env = w.repoDir, gitEnv()
		if out, err := cmd.Output(); err == nil {
			w.indexPath = strings.TrimRight(string(out), "\r\n")
		}
	}
	info, err := os.Stat(w.indexPath)
	prev := w.indexInfo
	if err != nil || (prev != nil && (!os.SameFile(prev, info) || prev.Size() != info.Size() || !prev.ModTime().Equal(info.ModTime()))) {
		w.closeLocked()
	}
	w.indexInfo = info
}

func (w *catFileWorker) ensureLocked(specs ...string) error {
	if w.closed {
		return fmt.Errorf("cat-file worker closed")
	}
	for _, spec := range specs {
		if strings.HasPrefix(spec, ":") {
			w.refreshIndexLocked()
			break
		}
	}
	if w.cmd != nil && w.stdin != nil && w.stdout != nil {
		return nil
	}
	args := []string{"cat-file", w.mode}
	if w.mode == "--batch-command" {
		args = append(args, "--buffer")
	}
	cmd := exec.Command("git", args...)
	cmd.Dir = w.repoDir
	cmd.Env = gitEnv()
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	stdoutPipe, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		return err
	}
	if err := cmd.Start(); err != nil {
		_ = stdin.Close()
		_ = stdoutPipe.Close()
		return err
	}
	w.cmd = cmd
	w.stdin = stdin
	w.stdout = bufio.NewReaderSize(stdoutPipe, 64*1024)
	return nil
}

func (w *catFileWorker) checkBatch(specs []string) (map[string]int64, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if err := w.ensureLocked(specs...); err != nil {
		return nil, err
	}
	var req strings.Builder
	for _, s := range specs {
		req.WriteString(s)
		req.WriteByte('\n')
	}
	if _, err := io.WriteString(w.stdin, req.String()); err != nil {
		w.closeLocked()
		return nil, err
	}
	out := make(map[string]int64, len(specs))
	for _, spec := range specs {
		line, err := w.stdout.ReadString('\n')
		if err != nil {
			w.closeLocked()
			return nil, err
		}
		line = strings.TrimSuffix(strings.TrimSuffix(line, "\n"), "\r")
		if strings.HasSuffix(line, " missing") || strings.HasSuffix(line, " ambiguous") {
			continue
		}
		// Format: "<sha> <type> <size>"
		fields := strings.Fields(line)
		if len(fields) < 3 {
			continue
		}
		sz, err := strconv.ParseInt(fields[2], 10, 64)
		if err != nil || sz < 0 {
			continue
		}
		out[spec] = sz
		out[fields[0]] = sz
	}
	return out, nil
}

func isSafeCatFileSpec(spec string) bool {
	return spec != "" && !strings.ContainsAny(spec, "\r\n")
}

func (w *catFileWorker) readBlob(spec string, maxBytes int64) ([]byte, error) {
	if !isSafeCatFileSpec(spec) {
		return nil, fmt.Errorf("invalid object spec")
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if err := w.ensureLocked(spec); err != nil {
		return nil, err
	}
	if _, err := io.WriteString(w.stdin, spec+"\n"); err != nil {
		w.closeLocked()
		return nil, err
	}
	hdr, err := w.stdout.ReadString('\n')
	if err != nil {
		w.closeLocked()
		return nil, err
	}
	hdr = strings.TrimSuffix(strings.TrimSuffix(hdr, "\n"), "\r")
	if strings.HasSuffix(hdr, " missing") || strings.HasSuffix(hdr, " ambiguous") {
		return nil, fmt.Errorf("object %s not found", spec)
	}
	fields := strings.Fields(hdr)
	if len(fields) < 3 {
		w.closeLocked()
		return nil, fmt.Errorf("unexpected cat-file header: %q", hdr)
	}
	objType := fields[1]
	sz, err := strconv.ParseInt(fields[2], 10, 64)
	if err != nil || sz < 0 {
		w.closeLocked()
		return nil, fmt.Errorf("invalid cat-file size: %q", hdr)
	}
	if objType != "blob" {
		if _, derr := io.CopyN(io.Discard, w.stdout, sz+1); derr != nil {
			w.closeLocked()
		}
		return nil, fmt.Errorf("object %s is %s, not blob", spec, objType)
	}
	if maxBytes > 0 && sz > maxBytes {
		// Drain the object payload + trailing newline so the stream stays synchronized.
		if _, derr := io.CopyN(io.Discard, w.stdout, sz+1); derr != nil {
			w.closeLocked()
		}
		return nil, fmt.Errorf("blob exceeds %d bytes", maxBytes)
	}
	data := make([]byte, sz)
	if _, err := io.ReadFull(w.stdout, data); err != nil {
		w.closeLocked()
		return nil, err
	}
	// Consume trailing '\n'.
	if _, err := w.stdout.ReadByte(); err != nil {
		w.closeLocked()
		return nil, err
	}
	return data, nil
}

type repoCatFiles struct {
	check *catFileWorker
	batch *catFileWorker
	cmd   *catFileWorker
}

var (
	catFileMu       sync.Mutex
	catFileRepos    = make(map[string]*repoCatFiles)
	catFileOrder    []string
	batchCmdOnce    sync.Once
	batchCmdSupport bool
)

func gitSupportsBatchCommand() bool {
	batchCmdOnce.Do(func() {
		cmd := exec.Command("git", "cat-file", "-h")
		cmd.Env = gitEnv()
		out, _ := cmd.CombinedOutput()
		batchCmdSupport = bytes.Contains(out, []byte("usage: git cat-file")) &&
			bytes.Contains(out, []byte("--batch-command")) &&
			!bytes.Contains(out, []byte("unknown option"))
	})
	return batchCmdSupport
}

const maxCatFileBatchSpecs = 64

func (w *catFileWorker) readBlobsBatch(ctx context.Context, specs []string, maxBytes int64) (map[string][]byte, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := w.ensureLocked(specs...); err != nil {
		return nil, err
	}
	out := make(map[string][]byte, len(specs))
	for start := 0; start < len(specs); start += maxCatFileBatchSpecs {
		if err := ctx.Err(); err != nil {
			return out, err
		}
		end := min(start+maxCatFileBatchSpecs, len(specs))
		chunk := specs[start:end]
		if err := w.readBlobsBatchChunkLocked(chunk, maxBytes, out); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (w *catFileWorker) readBlobsBatchChunkLocked(specs []string, maxBytes int64, out map[string][]byte) error {
	var infoReq strings.Builder
	for _, s := range specs {
		infoReq.WriteString("info ")
		infoReq.WriteString(s)
		infoReq.WriteByte('\n')
	}
	infoReq.WriteString("flush\n")
	if _, err := io.WriteString(w.stdin, infoReq.String()); err != nil {
		w.closeLocked()
		return err
	}
	present := make([]string, 0, len(specs))
	for _, s := range specs {
		line, err := w.stdout.ReadString('\n')
		if err != nil {
			w.closeLocked()
			return err
		}
		line = strings.TrimSuffix(strings.TrimSuffix(line, "\n"), "\r")
		if strings.HasSuffix(line, " missing") || strings.HasSuffix(line, " ambiguous") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 3 {
			w.closeLocked()
			return fmt.Errorf("unexpected cat-file info header: %q", line)
		}
		objType := fields[1]
		sz, err := strconv.ParseInt(fields[2], 10, 64)
		if err != nil || sz < 0 || objType != "blob" {
			continue
		}
		if maxBytes > 0 && sz > maxBytes {
			continue
		}
		present = append(present, s)
	}
	if len(present) == 0 {
		return nil
	}
	var cReq strings.Builder
	for _, s := range present {
		cReq.WriteString("contents ")
		cReq.WriteString(s)
		cReq.WriteByte('\n')
	}
	cReq.WriteString("flush\n")
	if _, err := io.WriteString(w.stdin, cReq.String()); err != nil {
		w.closeLocked()
		return err
	}
	for _, s := range present {
		hdr, err := w.stdout.ReadString('\n')
		if err != nil {
			w.closeLocked()
			return err
		}
		hdr = strings.TrimSuffix(strings.TrimSuffix(hdr, "\n"), "\r")
		if strings.HasSuffix(hdr, " missing") || strings.HasSuffix(hdr, " ambiguous") {
			continue
		}
		fields := strings.Fields(hdr)
		if len(fields) < 3 {
			w.closeLocked()
			return fmt.Errorf("unexpected cat-file header: %q", hdr)
		}
		objType := fields[1]
		sz, err := strconv.ParseInt(fields[2], 10, 64)
		if err != nil || sz < 0 {
			w.closeLocked()
			return fmt.Errorf("invalid cat-file size: %q", hdr)
		}
		if objType != "blob" || (maxBytes > 0 && sz > maxBytes) {
			if _, derr := io.CopyN(io.Discard, w.stdout, sz+1); derr != nil {
				w.closeLocked()
				return derr
			}
			continue
		}
		data := make([]byte, sz)
		if _, err := io.ReadFull(w.stdout, data); err != nil {
			w.closeLocked()
			return err
		}
		if _, err := w.stdout.ReadByte(); err != nil {
			w.closeLocked()
			return err
		}
		out[s] = data
	}
	return nil
}

func getRepoCatFiles(repoDir string) *repoCatFiles {
	key := filepath.Clean(repoDir)
	catFileMu.Lock()
	defer catFileMu.Unlock()
	if rc, ok := catFileRepos[key]; ok {
		if idx := slices.Index(catFileOrder, key); idx >= 0 {
			catFileOrder = slices.Delete(catFileOrder, idx, idx+1)
		}
		catFileOrder = append(catFileOrder, key)
		return rc
	}
	if len(catFileRepos) >= maxCatFileRepos && len(catFileOrder) > 0 {
		oldest := catFileOrder[0]
		catFileOrder = catFileOrder[1:]
		if rc := catFileRepos[oldest]; rc != nil {
			rc.check.mu.Lock()
			rc.check.shutdownLocked()
			rc.check.mu.Unlock()
			rc.batch.mu.Lock()
			rc.batch.shutdownLocked()
			rc.batch.mu.Unlock()
			rc.cmd.mu.Lock()
			rc.cmd.shutdownLocked()
			rc.cmd.mu.Unlock()
		}
		delete(catFileRepos, oldest)
	}
	rc := &repoCatFiles{
		check: &catFileWorker{repoDir: key, mode: "--batch-check"},
		batch: &catFileWorker{repoDir: key, mode: "--batch"},
		cmd:   &catFileWorker{repoDir: key, mode: "--batch-command"},
	}
	catFileRepos[key] = rc
	catFileOrder = append(catFileOrder, key)
	return rc
}

// CloseCatFileCaches shuts down all persistent git cat-file worker processes.
func CloseCatFileCaches() {
	catFileMu.Lock()
	repos := catFileRepos
	catFileRepos = make(map[string]*repoCatFiles)
	catFileOrder = nil
	catFileMu.Unlock()
	for _, rc := range repos {
		rc.check.mu.Lock()
		rc.check.shutdownLocked()
		rc.check.mu.Unlock()
		rc.batch.mu.Lock()
		rc.batch.shutdownLocked()
		rc.batch.mu.Unlock()
		rc.cmd.mu.Lock()
		rc.cmd.shutdownLocked()
		rc.cmd.mu.Unlock()
	}
}

func batchObjectSizes(ctx context.Context, repoDir string, specs []string) map[string]int64 {
	if repoDir == "" || len(specs) == 0 || ctx.Err() != nil {
		return nil
	}
	dedup := make([]string, 0, len(specs))
	seen := make(map[string]struct{}, len(specs))
	for _, s := range specs {
		if !isSafeCatFileSpec(s) || isAllZeroHex(s) {
			continue
		}
		if _, dup := seen[s]; dup {
			continue
		}
		seen[s] = struct{}{}
		dedup = append(dedup, s)
	}
	if len(dedup) == 0 {
		return nil
	}
	rc := getRepoCatFiles(repoDir)
	sizes, err := rc.check.checkBatch(dedup)
	if err != nil && ctx.Err() == nil {
		// Retry once after worker restart (e.g. repo repack or transient EOF).
		sizes, err = rc.check.checkBatch(dedup)
	}
	if err != nil {
		return nil
	}
	return sizes
}

func readBlobBounded(ctx context.Context, repoDir, spec string, maxBytes int64) ([]byte, error) {
	if repoDir == "" || spec == "" {
		return nil, fmt.Errorf("invalid repository or object spec")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	rc := getRepoCatFiles(repoDir)
	if maxBytes > 0 {
		sizes, err := rc.check.checkBatch([]string{spec})
		if err != nil {
			sizes, err = rc.check.checkBatch([]string{spec})
		}
		if err == nil {
			sz, ok := sizes[spec]
			if !ok {
				return nil, fmt.Errorf("object %s not found", spec)
			}
			if sz > maxBytes {
				return nil, fmt.Errorf("blob exceeds %d bytes", maxBytes)
			}
		}
	}
	data, err := rc.batch.readBlob(spec, maxBytes)
	if err != nil && ctx.Err() == nil && !strings.Contains(err.Error(), "exceeds") && !strings.Contains(err.Error(), "not found") && !strings.Contains(err.Error(), "not blob") && !strings.Contains(err.Error(), "invalid object") {
		data, err = rc.batch.readBlob(spec, maxBytes)
	}
	return data, err
}

// readBlobsBounded fetches multiple blobs in a single pipelined
// `git cat-file --batch-command --buffer` round-trip when supported (Git 2.36+),
// falling back to sequential readBlobBounded calls on older Git.
func readBlobsBounded(ctx context.Context, repoDir string, specs []string, maxBytes int64) map[string][]byte {
	if repoDir == "" || len(specs) == 0 || ctx.Err() != nil {
		return nil
	}
	dedup := make([]string, 0, len(specs))
	seen := make(map[string]struct{}, len(specs))
	for _, s := range specs {
		if !isSafeCatFileSpec(s) {
			continue
		}
		if _, dup := seen[s]; dup {
			continue
		}
		seen[s] = struct{}{}
		dedup = append(dedup, s)
	}
	if len(dedup) == 0 {
		return nil
	}
	if gitSupportsBatchCommand() {
		rc := getRepoCatFiles(repoDir)
		out, err := rc.cmd.readBlobsBatch(ctx, dedup, maxBytes)
		if err != nil && ctx.Err() == nil {
			out, err = rc.cmd.readBlobsBatch(ctx, dedup, maxBytes)
		}
		if err == nil {
			return out
		}
	}
	out := make(map[string][]byte, len(dedup))
	for _, s := range dedup {
		if ctx.Err() != nil {
			break
		}
		if data, err := readBlobBounded(ctx, repoDir, s, maxBytes); err == nil {
			out[s] = data
		}
	}
	return out
}

// ReadBlobAtRef reads a regular repository file at `<ref>:<relPath>` using the
// persistent zero-fork `git cat-file --batch` worker, bounded to maxBytes.
func ReadBlobAtRef(ctx context.Context, repoDir, ref, relPath string, maxBytes int64) ([]byte, error) {
	if ref == "" {
		ref = "HEAD"
	}
	if err := validateGitRef(ref); err != nil {
		return nil, err
	}
	if !isSafeRelPath(relPath) {
		return nil, fmt.Errorf("unsafe relative path %q", relPath)
	}
	spec := ref + ":" + filepath.ToSlash(filepath.Clean(relPath))
	if !isSafeCatFileSpec(spec) {
		return nil, fmt.Errorf("invalid cat-file spec %q", spec)
	}
	return readBlobBounded(ctx, repoDir, spec, maxBytes)
}
