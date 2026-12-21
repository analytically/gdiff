package gh

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"strings"
	"testing"
)

func TestParseRepoSpecAndValidation(t *testing.T) {
	r, err := parseRepoSpec("modem-dev/hunk")
	if err != nil || r.Host != "github.com" || r.Owner != "modem-dev" || r.Name != "hunk" {
		t.Fatalf("unexpected repo: %+v err=%v", r, err)
	}
	r2, err := parseRepoSpec("acme.ghe.com/org/repo.git")
	if err != nil || r2.APIBase() != "https://api.acme.ghe.com" || r2.Name != "repo" {
		t.Fatalf("unexpected ghe repo: %+v err=%v", r2, err)
	}
	if _, err := parseRepoSpec("bad"); err == nil {
		t.Fatal("expected error for invalid repo spec")
	}
	if _, _, err := FetchComparePatch(context.Background(), "no-dots", "o/r", "."); err == nil {
		t.Fatal("expected error for invalid compare range")
	}
	if _, _, err := FetchCommitPatch(context.Background(), "", "o/r", "."); err == nil {
		t.Fatal("expected error for empty commit")
	}
}

func TestDoGetDoesNotLeakGitHubTokenToUntrustedHost(t *testing.T) {
	t.Setenv("GH_TOKEN", "ghp_super_secret_token")
	t.Setenv("GITHUB_TOKEN", "")
	t.Setenv("GH_HOST", "")

	var gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		_, _ = w.Write([]byte("diff --git a/a b/a\n"))
	}))
	defer srv.Close()

	_, err := doGet(context.Background(), srv.URL+"/repos/o/r/pulls/1", "application/vnd.github.v3.diff")
	if err != nil {
		t.Fatalf("doGet returned unexpected error: %v", err)
	}
	if gotAuth != "" {
		t.Fatalf("doGet leaked Authorization header %q to untrusted host %s, want empty", gotAuth, srv.URL)
	}
}

func TestResolveRepoSupportsDottedNamesAndSSHURLs(t *testing.T) {
	tests := []struct {
		name   string
		remote string
		want   RepoRef
	}{
		{
			name:   "scp_dotted_repo",
			remote: "git@github.com:acme/widget.cli.git",
			want:   RepoRef{Host: "github.com", Owner: "acme", Name: "widget.cli"},
		},
		{
			name:   "https_dotted_repo",
			remote: "https://github.com/vercel/next.js.git",
			want:   RepoRef{Host: "github.com", Owner: "vercel", Name: "next.js"},
		},
		{
			name:   "ssh_scheme_dotted_repo",
			remote: "ssh://git@github.com:22/org/org.github.io.git",
			want:   RepoRef{Host: "github.com", Owner: "org", Name: "org.github.io"},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			dir := t.TempDir()
			if out, err := exec.Command("git", "-C", dir, "init").CombinedOutput(); err != nil {
				t.Fatalf("git init: %v (%s)", err, out)
			}
			if out, err := exec.Command("git", "-C", dir, "remote", "add", "origin", test.remote).CombinedOutput(); err != nil {
				t.Fatalf("git remote add: %v (%s)", err, out)
			}
			got, err := resolveRepo(context.Background(), "", dir)
			if err != nil {
				t.Fatalf("resolveRepo(%q) error = %v, want %+v", test.remote, err, test.want)
			}
			if got != test.want {
				t.Fatalf("resolveRepo(%q) = %+v, want %+v", test.remote, got, test.want)
			}
		})
	}
}

func TestFetchPRPatchRejectsNonNumericPRTarget(t *testing.T) {
	if _, _, err := FetchPRPatch(context.Background(), "12/../../secret", "owner/repo", "."); err == nil || !strings.Contains(err.Error(), "pull request") {
		t.Fatalf("FetchPRPatch(path traversal) err = %v, want invalid pull request number error", err)
	}
}

func TestTokenForURLHostAndSchemeScoping(t *testing.T) {
	t.Setenv("GH_TOKEN", "ghp_pub")
	t.Setenv("GH_ENTERPRISE_TOKEN", "ghe_priv")
	t.Setenv("GH_HOST", "ghe.internal")

	tests := []struct {
		name string
		raw  string
		want string
	}{
		{name: "github_api_https", raw: "https://api.github.com/repos/o/r", want: "ghp_pub"},
		{name: "github_api_http_blocked", raw: "http://api.github.com/repos/o/r", want: ""},
		{name: "ghe_configured_https", raw: "https://api.ghe.internal/repos/o/r", want: "ghe_priv"},
		{name: "evil_host_blocked", raw: "https://api.evil.example/repos/o/r", want: ""},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			req, err := http.NewRequest(http.MethodGet, test.raw, nil)
			if err != nil {
				t.Fatal(err)
			}
			if got := tokenForURL(req.URL); got != test.want {
				t.Fatalf("tokenForURL(%q) = %q, want %q", test.raw, got, test.want)
			}
		})
	}
}
