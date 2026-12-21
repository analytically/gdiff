package extension

import "testing"

func TestRound2NormalizeGitSourceAndNPMSpecValidation(t *testing.T) {
	u, ref, name := normalizeGitSource("owner/my-ext@feature/sub")
	if u != "https://github.com/owner/my-ext" || ref != "feature/sub" || name != "my-ext" {
		t.Fatalf("slash-branch @ref misparsed: url=%q ref=%q name=%q", u, ref, name)
	}
	u2, _, _ := normalizeGitSource("git://github.com/owner/my-ext.git")
	if u2 != "https://github.com/owner/my-ext.git" {
		t.Fatalf("git:// misnormalized to %q", u2)
	}
	u3, _, _ := normalizeGitSource("git:https://github.com/owner/my-ext.git")
	if u3 != "https://github.com/owner/my-ext.git" {
		t.Fatalf("git:https:// misnormalized to %q", u3)
	}
	if isValidNPMPackageName("../../../pwn") || isValidNPMPackageName("") || !isValidNPMPackageName("@scope/pkg-name") {
		t.Fatalf("isValidNPMPackageName validation failed")
	}
}
