package version

import "testing"

func TestSemverHelpers(t *testing.T) {
	if !IsStable(Version) {
		t.Fatalf("expected current Version %q to be stable semver", Version)
	}
	if Version != "1.2.0" {
		t.Fatalf("expected Version 1.2.0, got %q", Version)
	}
	if !IsStable("0.26.0") || IsStable("0.26.0-beta.1") {
		t.Fatal("IsStable mismatch")
	}
	if !IsPrerelease("0.26.0-beta.1") || IsPrerelease("0.26.0") {
		t.Fatal("IsPrerelease mismatch")
	}
	if !IsNewer("0.25.0", "0.26.0") || IsNewer("0.26.0", "0.26.0") || IsNewer("0.26.0", "0.26.0-beta.1") {
		t.Fatal("IsNewer mismatch")
	}
	if !IsNewer("0.26.0-beta.1", "0.26.0-beta.2") || !IsNewer("0.26.0-beta.1", "0.26.0") {
		t.Fatal("prerelease IsNewer mismatch")
	}
	if got := ReleaseNotesURL("0.26.0"); got != "https://github.com/analytically/gdiff/releases/tag/v0.26.0" {
		t.Fatalf("unexpected url: %s", got)
	}
	if IsPrerelease("1.0.0-..") || IsPrerelease("1.0.0-.alpha") {
		t.Fatal("expected empty prerelease dot identifiers to be rejected")
	}
	if !IsNewer("0.26.0-beta.0", "0.26.0-beta.-1") {
		t.Fatal("expected alphanumeric '-1' identifier to sort after numeric '0' per SemVer 2.0")
	}
}
