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
	got := findIssueRefs("Fix #3134 and (#4992), ignore #ff7b72 and foo#123", base)
	if len(got) != 2 {
		t.Fatalf("expected 2 issue refs, got %+v", got)
	}
	if got[0].url != base+"/issues/3134" || got[1].url != base+"/issues/4992" {
		t.Fatalf("unexpected issue URLs: %+v", got)
	}
}
