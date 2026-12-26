package git

import (
	"bufio"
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
	mu      sync.Mutex
	repoDir string
	mode    string // "--batch-check" or "--batch"
	closed  bool
	cmd     *exec.Cmd
	stdin   io.WriteCloser
	stdout  *bufio.Reader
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

func (w *catFileWorker) ensureLocked() error {
	if w.closed {
		return fmt.Errorf("cat-file worker closed")
	}
	if w.cmd != nil && w.stdin != nil && w.stdout != nil {
		return nil
	}
	cmd := exec.Command("git", "cat-file", w.mode)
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
	if err := w.ensureLocked(); err != nil {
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
	if err := w.ensureLocked(); err != nil {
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
}

var (
	catFileMu    sync.Mutex
	catFileRepos = make(map[string]*repoCatFiles)
	catFileOrder []string
)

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
		}
		delete(catFileRepos, oldest)
	}
	rc := &repoCatFiles{
		check: &catFileWorker{repoDir: key, mode: "--batch-check"},
		batch: &catFileWorker{repoDir: key, mode: "--batch"},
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
