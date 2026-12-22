package tui

import "testing"

func TestParseGitHubRepoBase(t *testing.T) {
	tests := []struct {
		in, want string
	}{
		{"https://github.com/junegunn/fzf.git", "https://github.com/junegunn/fzf"},
		{"https://github.com/analytically/gdiff", "https://github.com/analytically/gdiff"},
		{"git@github.com:analytically/gdiff.git", "https://github.com/analytically/gdiff"},
		{"ssh://git@github.com/junegunn/fzf.git", "https://github.com/junegunn/fzf"},
		{"https://gitlab.com/org/repo.git", ""},
		{"", ""},
	}
	for _, tc := range tests {
		if got := parseGitHubRepoBase(tc.in); got != tc.want {
			t.Fatalf("parseGitHubRepoBase(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestFindIssueRefs(t *testing.T) {
	base := "https://github.com/junegunn/fzf"
	text := "Fix #3134, PR #123, pull request #456, GH-77, octocat/Spoon-Knife#9, octocat/hello@a1b2c3d, see 9438a91, thanks @junegunn, docs https://example.com/a#b, ignore #ff7b72 foo#123 me@example.com 1234567"
	got := findIssueRefs(text, base)
	wants := []string{
		base + "/issues/3134",
		base + "/pull/123",
		base + "/pull/456",
		base + "/issues/77",
		"https://github.com/octocat/Spoon-Knife/issues/9",
		"https://github.com/octocat/hello/commit/a1b2c3d",
		base + "/commit/9438a91",
		"https://github.com/junegunn",
		"https://example.com/a#b",
	}
	if len(got) != len(wants) {
		t.Fatalf("expected %d refs, got %d: %+v", len(wants), len(got), got)
	}
	for i, w := range wants {
		if got[i].url != w {
			t.Fatalf("ref[%d] = %q, want %q", i, got[i].url, w)
		}
	}
}
