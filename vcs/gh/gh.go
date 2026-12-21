// Package gh loads pull request, commit, and compare diffs from GitHub.
package gh

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"time"
)

const maxGitHubResponseBytes = 32 << 20 // 32 MiB upper bound on fetched patch/JSON payloads

// RepoRef identifies a GitHub (or GHE) repository.
type RepoRef struct {
	Host  string
	Owner string
	Name  string
}

func normalizeGHHost(raw string) string {
	h := strings.TrimSpace(raw)
	if u, err := url.Parse(h); err == nil && u.Host != "" {
		h = u.Hostname()
	} else {
		h = strings.TrimPrefix(strings.TrimPrefix(h, "https://"), "http://")
		if idx := strings.IndexByte(h, '/'); idx >= 0 {
			h = h[:idx]
		}
	}
	return strings.TrimSpace(h)
}

func isValidRepoSegment(s string) bool {
	return s != "" && s != "." && s != ".." && !strings.ContainsAny(s, "/\\\x00")
}

func (r RepoRef) APIBase() string {
	host := normalizeGHHost(r.Host)
	if host == "" || strings.EqualFold(host, "github.com") {
		return "https://api.github.com"
	}
	if strings.HasSuffix(strings.ToLower(host), ".ghe.com") {
		return "https://api." + host
	}
	return "https://" + host + "/api/v3"
}

var (
	sshRemoteRe    = regexp.MustCompile(`^git@([^:]+):([^/]+)/([^/]+?)/?$`)
	sshURLRemoteRe = regexp.MustCompile(`^ssh://(?:[^@]+@)?([^/:]+)(?::\d+)?/([^/]+)/([^/]+?)/?$`)
	httpsRemoteRe  = regexp.MustCompile(`^https?://([^/]+)/([^/]+)/([^/]+?)/?$`)
	prURLRe        = regexp.MustCompile(`^https?://([^/]+)/([^/]+)/([^/]+)/pull/(\d+)`)
	commitURLRe    = regexp.MustCompile(`^https?://([^/]+)/([^/]+)/([^/]+)/commit/([0-9a-fA-F]+)`)
)

// FetchPRPatch fetches a unified diff patch for a GitHub pull request.
func FetchPRPatch(ctx context.Context, target, repoOverride, cwd string) (patch []byte, label string, err error) {
	var repo RepoRef
	number := strings.TrimPrefix(strings.TrimSpace(target), "#")

	if m := prURLRe.FindStringSubmatch(target); m != nil {
		repo = RepoRef{Host: m[1], Owner: m[2], Name: strings.TrimSuffix(m[3], ".git")}
		number = m[4]
	} else {
		repo, err = resolveRepo(ctx, repoOverride, cwd)
		if err != nil {
			return nil, "", err
		}
		if number == "" {
			number, err = inferBranchPR(ctx, repo, cwd)
			if err != nil {
				return nil, "", err
			}
		}
	}
	if !isDigits(number) {
		return nil, "", fmt.Errorf("invalid pull request number %q", number)
	}

	reqURL := fmt.Sprintf("%s/repos/%s/%s/pulls/%s",
		repo.APIBase(),
		url.PathEscape(repo.Owner),
		url.PathEscape(repo.Name),
		url.PathEscape(number),
	)
	data, err := doGet(ctx, reqURL, "application/vnd.github.v3.diff")
	if err != nil {
		return nil, "", err
	}
	return data, fmt.Sprintf("%s/%s#%s", repo.Owner, repo.Name, number), nil
}

// FetchCommitPatch fetches a unified diff patch for a GitHub commit.
func FetchCommitPatch(ctx context.Context, target, repoOverride, cwd string) (patch []byte, label string, err error) {
	var repo RepoRef
	sha := strings.TrimSpace(target)
	if sha == "" {
		return nil, "", fmt.Errorf("Usage: gdiff gh commit <commit> [--repo <[host/]owner/repo>]")
	}
	if m := commitURLRe.FindStringSubmatch(sha); m != nil {
		repo = RepoRef{Host: m[1], Owner: m[2], Name: strings.TrimSuffix(m[3], ".git")}
		sha = m[4]
	} else {
		repo, err = resolveRepo(ctx, repoOverride, cwd)
		if err != nil {
			return nil, "", err
		}
	}
	if !isValidRepoSegment(sha) || !isValidRepoSegment(repo.Owner) || !isValidRepoSegment(repo.Name) {
		return nil, "", fmt.Errorf("invalid commit or repository reference %q", sha)
	}

	reqURL := fmt.Sprintf("%s/repos/%s/%s/commits/%s",
		repo.APIBase(),
		url.PathEscape(repo.Owner),
		url.PathEscape(repo.Name),
		url.PathEscape(sha),
	)
	data, err := doGet(ctx, reqURL, "application/vnd.github.v3.diff")
	if err != nil {
		return nil, "", err
	}
	short := sha
	if len(short) > 10 {
		short = short[:10]
	}
	return data, fmt.Sprintf("%s/%s@%s", repo.Owner, repo.Name, short), nil
}

// FetchComparePatch fetches a unified diff patch for base...head on GitHub.
func FetchComparePatch(ctx context.Context, spec, repoOverride, cwd string) (patch []byte, label string, err error) {
	var baseRef, headRef string
	if b, h, ok := strings.Cut(spec, "..."); ok {
		baseRef, headRef = b, h
	} else if b, h, ok := strings.Cut(spec, ".."); ok {
		baseRef, headRef = b, h
	}
	if baseRef == "" || headRef == "" {
		return nil, "", fmt.Errorf("Usage: gdiff gh compare <base>...<head> [--repo <[host/]owner/repo>]")
	}
	repo, err := resolveRepo(ctx, repoOverride, cwd)
	if err != nil {
		return nil, "", err
	}
	reqURL := fmt.Sprintf("%s/repos/%s/%s/compare/%s...%s",
		repo.APIBase(),
		url.PathEscape(repo.Owner),
		url.PathEscape(repo.Name),
		url.PathEscape(baseRef),
		url.PathEscape(headRef),
	)
	data, err := doGet(ctx, reqURL, "application/vnd.github.v3.diff")
	if err != nil {
		return nil, "", err
	}
	return data, fmt.Sprintf("%s/%s %s", repo.Owner, repo.Name, spec), nil
}

func resolveRepo(ctx context.Context, override, cwd string) (RepoRef, error) {
	if override != "" {
		return parseRepoSpec(override)
	}
	out, err := exec.CommandContext(ctx, "git", "-C", cwd, "remote", "get-url", "origin").Output()
	if err != nil {
		return RepoRef{}, fmt.Errorf("could not determine GitHub repo from origin remote; pass --repo <owner/repo>")
	}
	remote := strings.TrimSpace(string(out))
	for _, re := range []*regexp.Regexp{sshRemoteRe, sshURLRemoteRe, httpsRemoteRe} {
		if m := re.FindStringSubmatch(remote); m != nil {
			name := strings.TrimSuffix(m[3], ".git")
			if name != "" && name != "." && name != ".." {
				return RepoRef{Host: m[1], Owner: m[2], Name: name}, nil
			}
		}
	}
	return RepoRef{}, fmt.Errorf("origin remote %q is not a recognized GitHub URL; pass --repo <owner/repo>", remote)
}

func parseRepoSpec(spec string) (RepoRef, error) {
	parts := strings.Split(strings.Trim(spec, "/"), "/")
	host := normalizeGHHost(os.Getenv("GH_HOST"))
	if host == "" {
		host = "github.com"
	}
	switch len(parts) {
	case 2:
		owner, name := parts[0], strings.TrimSuffix(parts[1], ".git")
		if !isValidRepoSegment(owner) || !isValidRepoSegment(name) {
			break
		}
		return RepoRef{Host: host, Owner: owner, Name: name}, nil
	case 3:
		h, owner, name := normalizeGHHost(parts[0]), parts[1], strings.TrimSuffix(parts[2], ".git")
		if h == "" || !isValidRepoSegment(owner) || !isValidRepoSegment(name) {
			break
		}
		return RepoRef{Host: h, Owner: owner, Name: name}, nil
	}
	return RepoRef{}, fmt.Errorf("invalid --repo %q (expected [host/]owner/repo)", spec)
}

func inferBranchPR(ctx context.Context, repo RepoRef, cwd string) (string, error) {
	brOut, err := exec.CommandContext(ctx, "git", "-C", cwd, "branch", "--show-current").Output()
	if err != nil {
		return "", fmt.Errorf("could not determine current branch; pass a PR number")
	}
	branch := strings.TrimSpace(string(brOut))
	if branch == "" {
		return "", fmt.Errorf("HEAD is detached; pass a PR number")
	}
	reqURL := fmt.Sprintf("%s/repos/%s/%s/pulls?state=open&head=%s",
		repo.APIBase(),
		url.PathEscape(repo.Owner),
		url.PathEscape(repo.Name),
		url.QueryEscape(repo.Owner+":"+branch),
	)
	data, err := doGet(ctx, reqURL, "application/vnd.github+json")
	if err != nil {
		return "", err
	}
	var prs []struct {
		Number int `json:"number"`
	}
	if err := json.Unmarshal(data, &prs); err != nil {
		return "", err
	}
	if len(prs) == 0 {
		return "", fmt.Errorf("no open pull request found for branch %q in %s/%s", branch, repo.Owner, repo.Name)
	}
	return fmt.Sprintf("%d", prs[0].Number), nil
}

func scrubRedirectAuth(next *http.Request, via []*http.Request) {
	if len(via) == 0 || next == nil || next.URL == nil {
		return
	}
	if !strings.EqualFold(next.URL.Scheme, "https") || !strings.EqualFold(next.URL.Hostname(), via[0].URL.Hostname()) {
		next.Header.Del("Authorization")
	}
}

func doGet(ctx context.Context, rawURL, accept string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", accept)
	req.Header.Set("User-Agent", "hunk-go")
	if tok := tokenForURL(req.URL); tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	client := &http.Client{
		CheckRedirect: func(next *http.Request, via []*http.Request) error {
			if len(via) >= 10 {
				return fmt.Errorf("stopped after 10 redirects")
			}
			scrubRedirectAuth(next, via)
			return nil
		},
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxGitHubResponseBytes+1))
	if err != nil {
		return nil, err
	}
	if len(body) > maxGitHubResponseBytes {
		return nil, fmt.Errorf("GitHub API %s response exceeds %d MiB limit", rawURL, maxGitHubResponseBytes>>20)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("GitHub API %s returned HTTP %d: %s", rawURL, resp.StatusCode, strings.TrimSpace(string(body)))
	}
	return body, nil
}

func tokenForURL(u *url.URL) string {
	if u == nil || !strings.EqualFold(u.Scheme, "https") {
		return ""
	}
	host := strings.ToLower(u.Hostname())
	if host == "api.github.com" || host == "github.com" {
		return token()
	}
	ghHost := strings.ToLower(normalizeGHHost(os.Getenv("GH_HOST")))
	if ghHost != "" && (host == ghHost || host == "api."+ghHost) {
		if t := strings.TrimSpace(os.Getenv("GH_ENTERPRISE_TOKEN")); t != "" {
			return t
		}
		return token()
	}
	return ""
}

func token() string {
	if t := strings.TrimSpace(os.Getenv("GH_TOKEN")); t != "" {
		return t
	}
	return strings.TrimSpace(os.Getenv("GITHUB_TOKEN"))
}

func isDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := range len(s) {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}
