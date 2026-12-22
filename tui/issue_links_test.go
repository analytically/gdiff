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
	got := findIssueRefs("Fix #3134, PR #123, pull request #456, expr #789, (#4992), ignore #ff7b72 and foo#123", base)
	if len(got) != 5 {
		t.Fatalf("expected 5 issue/PR refs, got %+v", got)
	}
	wants := []string{
		base + "/issues/3134",
		base + "/pull/123",
		base + "/pull/456",
		base + "/issues/789",
		base + "/issues/4992",
	}
	for i, w := range wants {
		if got[i].url != w {
			t.Fatalf("ref[%d] = %q, want %q", i, got[i].url, w)
		}
	}
}
