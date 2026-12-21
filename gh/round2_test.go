package gh

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRound2GHRedirectSchemeDowngradeGHESAndDotSegments(t *testing.T) {
	// 1. GHES APIBase uses /api/v3 while *.ghe.com and github.com use api.<host>.
	ghes := RepoRef{Host: "git.corp.internal", Owner: "org", Name: "repo"}
	if got := ghes.APIBase(); got != "https://git.corp.internal/api/v3" {
		t.Fatalf("GHES APIBase() = %q, want https://git.corp.internal/api/v3", got)
	}
	gheCloud := RepoRef{Host: "acme.ghe.com", Owner: "org", Name: "repo"}
	if got := gheCloud.APIBase(); got != "https://api.acme.ghe.com" {
		t.Fatalf("ghe.com APIBase() = %q, want https://api.acme.ghe.com", got)
	}

	// 2. Reject "." and ".." in parseRepoSpec and FetchCommitPatch.
	if _, err := parseRepoSpec("owner/.."); err == nil {
		t.Fatalf("expected parseRepoSpec(owner/..) to fail")
	}
	if _, err := parseRepoSpec("../repo"); err == nil {
		t.Fatalf("expected parseRepoSpec(../repo) to fail")
	}
	if _, _, err := FetchCommitPatch(context.Background(), "..", "owner/repo", ""); err == nil {
		t.Fatalf("expected FetchCommitPatch(..) to fail")
	}

	// 3. Same-host https -> http redirect must strip Authorization header.
	var leakedAuth string
	httpTarget := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		leakedAuth = r.Header.Get("Authorization")
		_, _ = w.Write([]byte("ok"))
	}))
	defer httpTarget.Close()

	req, err := http.NewRequest(http.MethodGet, strings.Replace(httpTarget.URL, "http://", "https://", 1), nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer SECRET_TOKEN")
	next, err := http.NewRequest(http.MethodGet, httpTarget.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	next.Header.Set("Authorization", "Bearer SECRET_TOKEN")
	scrubRedirectAuth(next, []*http.Request{req})
	if got := next.Header.Get("Authorization"); got != "" || leakedAuth != "" {
		t.Fatalf("expected Authorization stripped on https->http downgrade, got %q", got)
	}
}
