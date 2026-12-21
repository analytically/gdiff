package agents

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestRound2DiscoverDoesNotMarkHomeAncestorAsSameRepo(t *testing.T) {
	home := t.TempDir()
	repo := filepath.Join(home, "Work", "myrepo")
	if err := os.MkdirAll(filepath.Join(repo, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	projDir := filepath.Join(home, ".claude", "projects", "home-sess")
	if err := os.MkdirAll(projDir, 0o755); err != nil {
		t.Fatal(err)
	}
	// Session started in $HOME (not a git repo) must NOT match SameRepo for ~/Work/myrepo!
	line := `{"sessionId":"sess-home","cwd":"` + home + `","message":{"role":"user","content":"general question"}}` + "\n"
	if err := os.WriteFile(filepath.Join(projDir, "sess-home.jsonl"), []byte(line), 0o644); err != nil {
		t.Fatal(err)
	}
	got := DiscoverWithConfig(context.Background(), repo, Config{
		HomeDir:      home,
		MaxPerSource: 10,
		MaxTotal:     20,
	})
	for _, s := range got {
		if s.ID == "sess-home" && s.SameRepo {
			t.Fatalf("session in non-repo ancestor $HOME falsely marked SameRepo=true: %+v", s)
		}
	}
}
