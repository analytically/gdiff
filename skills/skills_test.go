package skills

import (
	"os"
	"strings"
	"testing"
)

func TestBundledSkills(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	doc, err := Read("review")
	if err != nil || !strings.Contains(doc, "gdiff Review") {
		t.Fatalf("Read review failed: %v", err)
	}
	if _, err := Read("extensions"); err == nil {
		t.Fatal("expected removed extensions skill to return an error")
	}
	if _, err := Read("nope"); err == nil {
		t.Fatal("expected error for unknown skill")
	}

	// State directory permissions must be owner-private (0700), not world-readable 0755.
	stateRoot := t.TempDir()
	t.Setenv("XDG_STATE_HOME", stateRoot)
	p2, err := Path("review")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(p2); err != nil {
		t.Fatalf("materialized skill missing: %v", err)
	}
	st, err := os.Stat(strings.TrimSuffix(p2, "/skills/gdiff-review/SKILL.md"))
	if err != nil {
		t.Fatal(err)
	}
	if st.Mode().Perm() != 0o700 {
		t.Fatalf("expected 0700 permissions on gdiff state dir, got %o", st.Mode().Perm())
	}

	// Unknown skill returns error from Path.
	if _, err := Path("unknown-skill"); err == nil {
		t.Fatal("expected Path error for unknown skill")
	}

	// Symlinked state dir must be refused.
	symRoot := t.TempDir()
	realTarget := t.TempDir()
	if err := os.Symlink(realTarget, symRoot+"/gdiff"); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_STATE_HOME", symRoot)
	if _, err := Path("review"); err == nil {
		t.Fatal("expected Path to reject symlinked state directory")
	}
}
