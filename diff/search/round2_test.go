package search

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestSearchScopeModifiedBlocksEscapingSymlinkViaRipgrep(t *testing.T) {
	outside := t.TempDir()
	secretFile := filepath.Join(outside, "secret.pem")
	if err := os.WriteFile(secretFile, []byte("PRIVATE_SSH_KEY_MATERIAL\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	repo := t.TempDir()
	if err := os.WriteFile(filepath.Join(repo, "safe.go"), []byte("package safe\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(secretFile, filepath.Join(repo, "leak.pem")); err != nil {
		t.Fatal(err)
	}

	matches, _ := Run(context.Background(), repo, "PRIVATE_SSH_KEY_MATERIAL", ScopeModified, []string{"safe.go", "leak.pem"}, nil, 50)
	if len(matches) != 0 {
		t.Fatalf("ScopeModified search dereferenced escaping symlink: %+v", matches)
	}
}
