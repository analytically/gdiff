package git

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// LoadRecentCommits returns up to limit recent commits on HEAD (default 500, max 50000).
func LoadRecentCommits(ctx context.Context, repoDir string, limit int) ([]CommitMeta, error) {
	if repoDir == "" {
		return nil, fmt.Errorf("missing repo dir")
	}
	if limit <= 0 {
		limit = 500
	} else if limit > 50000 {
		limit = 50000
	}
	const recSep = "\x1e"
	const fieldSep = "\x1f"
	const statSep = "\x1d"
	format := recSep + "%H" + fieldSep + "%h" + fieldSep + "%P" + fieldSep + "%D" + fieldSep + "%an" + fieldSep + "%ae" + fieldSep + "%cr" + fieldSep + "%cs" + fieldSep + "%ct" + fieldSep + "%s" + fieldSep + "%b" + statSep
	cmd := exec.CommandContext(ctx, "git", "log", fmt.Sprintf("-n%d", limit), "--decorate=short", "--shortstat", "--format="+format)
	cmd.Dir = repoDir
	cmd.Env = append(os.Environ(), "GIT_OPTIONAL_LOCKS=0")
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if stderr.Len() > 0 {
			return nil, fmt.Errorf("%s", strings.TrimSpace(stderr.String()))
		}
		return nil, err
	}
	localSet := loadLocalOnlyCommitSet(ctx, repoDir)
	var out []CommitMeta
	for _, rec := range strings.Split(stdout.String(), recSep) {
		rec = strings.TrimLeft(rec, "\r\n")
		if strings.TrimSpace(rec) == "" {
			continue
		}
		metaPart, statPart, _ := strings.Cut(rec, statSep)
		parts := strings.SplitN(metaPart, fieldSep, 11)
		if len(parts) < 11 {
			continue
		}
		added, deleted := parseShortStat(statPart)
		day := formatCommitDay(strings.TrimSpace(parts[7]))
		ts, _ := strconv.ParseInt(strings.TrimSpace(parts[8]), 10, 64)
		_, localOnly := localSet[parts[0]]
		out = append(out, CommitMeta{
			Hash:      parts[0],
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
	return out, nil
}

// loadLocalOnlyCommitSet returns commits reachable from HEAD but not from the
// configured upstream tracking branch (@{u}). Returns nil when no upstream exists.
func loadLocalOnlyCommitSet(ctx context.Context, repoDir string) map[string]struct{} {
	cmd := exec.CommandContext(ctx, "git", "rev-list", "@{u}..HEAD")
	cmd.Dir = repoDir
	cmd.Env = append(os.Environ(), "GIT_OPTIONAL_LOCKS=0")
	out, err := cmd.Output()
	if err != nil {
		return nil
	}
	lines := strings.Fields(string(out))
	if len(lines) == 0 {
		return nil
	}
	set := make(map[string]struct{}, len(lines))
	for _, h := range lines {
		set[h] = struct{}{}
	}
	return set
}

func parseShortStat(s string) (added, deleted int) {
	for _, part := range strings.Split(s, ",") {
		fields := strings.Fields(part)
		if len(fields) < 2 {
			continue
		}
		n, err := strconv.Atoi(fields[0])
		if err != nil {
			continue
		}
		if strings.HasPrefix(fields[1], "insertion") {
			added += n
		} else if strings.HasPrefix(fields[1], "deletion") {
			deleted += n
		}
	}
	return added, deleted
}

func formatCommitDay(iso string) string {
	t, err := time.Parse("2006-01-02", iso)
	if err != nil {
		return iso
	}
	return t.Format("Jan 2, 2006")
}

// FirstParagraph returns the first non-empty paragraph of a commit body,
// collapsed onto a single readable line.
func FirstParagraph(body string) string {
	body = strings.ReplaceAll(body, "\r\n", "\n")
	if strings.TrimSpace(body) == "" {
		return ""
	}
	var para []string
	for _, ln := range strings.Split(body, "\n") {
		t := strings.TrimSpace(ln)
		if t == "" {
			if len(para) > 0 {
				break
			}
			continue
		}
		if isTrailerLine(t) {
			break
		}
		para = append(para, t)
	}
	return strings.Join(para, " ")
}

func isTrailerLine(s string) bool {
	for _, p := range []string{
		"Signed-off-by:", "Co-authored-by:", "Reviewed-by:", "Acked-by:",
		"Tested-by:", "Change-Id:", "Fixes:", "Closes:", "See-also:",
	} {
		if strings.HasPrefix(s, p) {
			return true
		}
	}
	return false
}

// SummarizeCommit produces a concise 3–4 line extractive summary of meta
// (pure Go, instant, offline, zero cost).
func SummarizeCommit(meta CommitMeta) []string {
	var out []string
	subj := strings.TrimSpace(meta.Subject)
	if subj != "" {
		out = append(out, subj)
	}
	body := strings.ReplaceAll(meta.Body, "\r\n", "\n")
	if strings.TrimSpace(body) != "" {
		// Split paragraphs / bullet lines and skip git trailers and noisy verification boilerplate.
		var candidates []string
		for _, raw := range strings.Split(body, "\n") {
			t := strings.TrimSpace(raw)
			if t == "" || isTrailerLine(t) {
				continue
			}
			low := strings.ToLower(t)
			if strings.HasPrefix(low, "verified with:") || strings.HasPrefix(low, "tests:") {
				continue
			}
			t = strings.TrimLeft(t, "-*• ")
			t = strings.TrimSpace(t)
			if len(t) < 8 || strings.EqualFold(t, subj) {
				continue
			}
			// Keep concise first sentence when a line is very long.
			if utf8.RuneCountInString(t) > 120 {
				if idx := strings.Index(t, ". "); idx >= 20 && utf8.RuneCountInString(t[:idx+1]) <= 116 {
					t = t[:idx+1]
				} else {
					r := []rune(t)
					t = string(r[:117]) + "…"
				}
			}
			candidates = append(candidates, t)
		}
		seen := make(map[string]bool, len(candidates))
		for _, c := range candidates {
			key := strings.ToLower(c)
			if seen[key] {
				continue
			}
			seen[key] = true
			out = append(out, c)
			if len(out) >= 4 {
				break
			}
		}
	}
	if len(out) == 0 {
		out = []string{"(empty commit message)"}
	}
	return out
}

// SummarizeCommitWithLLM optionally queries a local OpenAI-compatible or Ollama
// endpoint configured explicitly via GDIFF_SUMMARY_URL (never contacts external hosts
// unless set). Falls back immediately to SummarizeCommit on error or timeout.
func SummarizeCommitWithLLM(ctx context.Context, meta CommitMeta) ([]string, bool) {
	endpoint := strings.TrimSpace(os.Getenv("GDIFF_SUMMARY_URL"))
	if endpoint == "" {
		return SummarizeCommit(meta), false
	}
	u, err := url.Parse(endpoint)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return SummarizeCommit(meta), false
	}
	model := strings.TrimSpace(os.Getenv("GDIFF_SUMMARY_MODEL"))
	if model == "" {
		model = "llama3.2:1b"
	}
	prompt := "Summarize this git commit message into 3 to 4 short plain-text lines (no bullets, no markdown):\n\n" +
		meta.Subject + "\n\n" + meta.Body

	payload := map[string]any{
		"model":  model,
		"prompt": prompt,
		"stream": false,
	}
	if strings.Contains(u.Path, "/chat/completions") {
		payload = map[string]any{
			"model": model,
			"messages": []map[string]string{
				{"role": "system", "content": "Summarize git commits in 3 to 4 concise lines. Plain text only."},
				{"role": "user", "content": meta.Subject + "\n\n" + meta.Body},
			},
			"max_tokens": 180,
		}
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return SummarizeCommit(meta), false
	}
	reqCtx, cancel := context.WithTimeout(ctx, 1800*time.Millisecond)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, endpoint, bytes.NewReader(raw))
	if err != nil {
		return SummarizeCommit(meta), false
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return SummarizeCommit(meta), false
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return SummarizeCommit(meta), false
	}
	var parsed map[string]any
	if err := json.NewDecoder(io.LimitReader(resp.Body, 64*1024)).Decode(&parsed); err != nil {
		return SummarizeCommit(meta), false
	}
	text := ""
	if s, ok := parsed["response"].(string); ok {
		text = s
	} else if choices, ok := parsed["choices"].([]any); ok && len(choices) > 0 {
		if ch, ok := choices[0].(map[string]any); ok {
			if msg, ok := ch["message"].(map[string]any); ok {
				if content, ok := msg["content"].(string); ok {
					text = content
				}
			}
		}
	}
	var lines []string
	for _, ln := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		t := strings.TrimSpace(strings.TrimLeft(ln, "-*• "))
		if t != "" {
			lines = append(lines, t)
			if len(lines) >= 4 {
				break
			}
		}
	}
	if len(lines) == 0 {
		return SummarizeCommit(meta), false
	}
	return lines, true
}
