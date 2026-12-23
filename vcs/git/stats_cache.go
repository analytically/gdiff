package git

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
)

const (
	maxStatsCacheBytes   = 8 << 20
	maxStatsCacheEntries = 50000
)

func commitStatsCachePath(repoDir string) string {
	if repoDir == "" {
		return ""
	}
	base, err := os.UserCacheDir()
	if err != nil || base == "" {
		return ""
	}
	abs, err := filepath.Abs(repoDir)
	if err != nil {
		abs = repoDir
	}
	if real, err := filepath.EvalSymlinks(abs); err == nil {
		abs = real
	}
	sum := sha256.Sum256([]byte(abs))
	return filepath.Join(base, "gdiff", "commit-stats", hex.EncodeToString(sum[:16])+".json")
}

type memStatsCacheEntry struct {
	modUnixNano int64
	size        int64
	stats       map[string][2]int
}

var (
	memStatsCacheMu sync.RWMutex
	memStatsCache   = make(map[string]memStatsCacheEntry)
)

// loadCommitStatsCacheReadOnly returns the cached commit stats map without copying.
// Callers must NOT mutate the returned map.
func loadCommitStatsCacheReadOnly(repoDir string) map[string][2]int {
	p := commitStatsCachePath(repoDir)
	if p == "" {
		return nil
	}
	info, err := os.Stat(p)
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxStatsCacheBytes {
		return nil
	}
	modNano := info.ModTime().UnixNano()
	sz := info.Size()
	memStatsCacheMu.RLock()
	if ce, ok := memStatsCache[p]; ok && ce.modUnixNano == modNano && ce.size == sz {
		memStatsCacheMu.RUnlock()
		return ce.stats
	}
	memStatsCacheMu.RUnlock()

	out := readStatsCacheFile(p)
	if out == nil {
		return nil
	}
	memStatsCacheMu.Lock()
	memStatsCache[p] = memStatsCacheEntry{modUnixNano: modNano, size: sz, stats: out}
	memStatsCacheMu.Unlock()
	return out
}

func readStatsCacheFile(p string) map[string][2]int {
	f, err := os.Open(p)
	if err != nil {
		return nil
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(io.LimitReader(f, maxStatsCacheBytes+1))
	if err != nil || len(data) > maxStatsCacheBytes {
		return nil
	}
	var out map[string][2]int
	if err := json.Unmarshal(data, &out); err != nil {
		return nil
	}
	return out
}

// LoadCommitStatsCache reads immutable commit SHA -> [added, deleted] stats from disk.
// Returns an empty map if absent, unreadable, oversized, or corrupt.
func LoadCommitStatsCache(repoDir string) map[string][2]int {
	p := commitStatsCachePath(repoDir)
	if p == "" {
		return nil
	}
	info, err := os.Stat(p)
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxStatsCacheBytes {
		return nil
	}
	return readStatsCacheFile(p)
}

// SaveCommitStatsCache atomically persists immutable commit SHA stats (temp + fsync + rename).
func SaveCommitStatsCache(repoDir string, stats map[string][2]int) error {
	p := commitStatsCachePath(repoDir)
	if p == "" || len(stats) == 0 {
		return nil
	}
	if len(stats) > maxStatsCacheEntries {
		return nil
	}
	dir := filepath.Dir(p)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	data, err := json.Marshal(stats)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".stats-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, p); err != nil {
		return err
	}
	cleanup = false
	memStatsCacheMu.Lock()
	delete(memStatsCache, p)
	memStatsCacheMu.Unlock()
	return nil
}

// LoadRecentCommitsFast loads commit metadata WITHOUT running --shortstat (hundreds of
// times faster on large repos) and immediately hydrates cached +add/-del counts for any
// commit SHAs already stored in the immutable disk cache. It also returns the list of
// commit SHAs whose stats still need to be computed in the background.
func LoadRecentCommitsFast(ctx context.Context, repoDir string, limit int) (commits []CommitMeta, missingStats []string, err error) {
	if repoDir == "" {
		return nil, nil, fmt.Errorf("missing repo dir")
	}
	if limit <= 0 {
		limit = 500
	} else if limit > 50000 {
		limit = 50000
	}
	const recSep = "\x1e"
	const fieldSep = "\x1f"
	format := recSep + "%H" + fieldSep + "%h" + fieldSep + "%P" + fieldSep + "%D" + fieldSep + "%an" + fieldSep + "%ae" + fieldSep + "%cr" + fieldSep + "%cs" + fieldSep + "%ct" + fieldSep + "%s" + fieldSep + "%b"
	var (
		wg       sync.WaitGroup
		logOut   bytes.Buffer
		logErr   bytes.Buffer
		runErr   error
		localSet map[string]struct{}
		cache    map[string][2]int
	)
	wg.Add(3)
	go func() {
		defer wg.Done()
		cmd := exec.CommandContext(ctx, "git", "log", fmt.Sprintf("-n%d", limit), "--decorate=short", "--format="+format)
		cmd.Dir = repoDir
		cmd.Env = gitEnv()
		cmd.Stdout = &logOut
		cmd.Stderr = &logErr
		runErr = cmd.Run()
	}()
	go func() {
		defer wg.Done()
		localSet = loadLocalOnlyCommitSet(ctx, repoDir)
	}()
	go func() {
		defer wg.Done()
		cache = loadCommitStatsCacheReadOnly(repoDir)
	}()
	wg.Wait()
	if runErr != nil {
		if logErr.Len() > 0 {
			return nil, nil, fmt.Errorf("%s", strings.TrimSpace(logErr.String()))
		}
		return nil, nil, runErr
	}
	for _, rec := range strings.Split(logOut.String(), recSep) {
		rec = strings.TrimLeft(rec, "\r\n")
		if strings.TrimSpace(rec) == "" {
			continue
		}
		parts := strings.SplitN(rec, fieldSep, 11)
		if len(parts) < 11 {
			continue
		}
		hash := parts[0]
		var added, deleted int
		if st, ok := cache[hash]; ok {
			added, deleted = st[0], st[1]
		} else if hash != "" {
			missingStats = append(missingStats, hash)
		}
		day := formatCommitDay(strings.TrimSpace(parts[7]))
		ts, _ := strconv.ParseInt(strings.TrimSpace(parts[8]), 10, 64)
		_, localOnly := localSet[hash]
		commits = append(commits, CommitMeta{
			Hash:      hash,
			Short:     parts[1],
			Parents:   strings.TrimSpace(parts[2]),
			Refs:      strings.TrimSpace(parts[3]),
			Author:    parts[4],
			Email:     parts[5],
			Date:      parts[6],
			Timestamp: ts,
			Day:       day,
			Subject:   strings.TrimSpace(parts[9]),
			Body:      strings.TrimSpace(parts[10]),
			Added:     added,
			Deleted:   deleted,
			LocalOnly: localOnly,
		})
	}
	return commits, missingStats, nil
}

// LoadCommitStatsBatch computes --no-renames --shortstat for the specified commit SHAs
// in a single git invocation. Only valid hex SHAs are passed to git.
func LoadCommitStatsBatch(ctx context.Context, repoDir string, hashes []string) (map[string][2]int, error) {
	if repoDir == "" || len(hashes) == 0 {
		return nil, nil
	}
	const recSep = "\x1e"
	const statSep = "\x1d"
	args := make([]string, 0, len(hashes)+6)
	args = append(args, "log", "--no-walk=unsorted", "--no-renames", "--shortstat", "--format="+recSep+"%H"+statSep, "--end-of-options")
	for _, h := range hashes {
		if isHexSHA(h) {
			args = append(args, h)
		}
	}
	if len(args) <= 6 {
		return nil, nil
	}
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = repoDir
	cmd.Env = gitEnv()
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if stderr.Len() > 0 {
			return nil, fmt.Errorf("%s", strings.TrimSpace(stderr.String()))
		}
		return nil, err
	}
	out := make(map[string][2]int, len(hashes))
	for _, rec := range strings.Split(stdout.String(), recSep) {
		rec = strings.TrimLeft(rec, "\r\n")
		if rec == "" {
			continue
		}
		hash, statPart, _ := strings.Cut(rec, statSep)
		hash = strings.TrimSpace(hash)
		if hash == "" {
			continue
		}
		added, deleted := parseShortStat(statPart)
		out[hash] = [2]int{added, deleted}
	}
	return out, nil
}

func isHexSHA(s string) bool {
	if len(s) < 7 || len(s) > 64 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F') {
			continue
		}
		return false
	}
	return true
}
