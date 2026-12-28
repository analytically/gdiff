package vcs

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestStatusAndLogFormat(t *testing.T) {
	repo := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = repo
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=A", "GIT_AUTHOR_EMAIL=a@b", "GIT_COMMITTER_NAME=A", "GIT_COMMITTER_EMAIL=a@b")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	run("init", "-qb", "main")
	_ = os.WriteFile(filepath.Join(repo, "f.txt"), []byte("1\n"), 0o644)
	run("add", "f.txt")
	run("commit", "-qm", "first")
	_ = os.WriteFile(filepath.Join(repo, "f.txt"), []byte("2\n"), 0o644)

	snap, err := CollectStatus(context.Background(), repo, "")
	if err != nil || snap.ChangedPathCount != 1 || snap.SchemaVersion != 1 {
		t.Fatalf("CollectStatus: %+v err=%v", snap, err)
	}
	if !strings.Contains(FormatStatusText(snap), "1 changed path") {
		t.Fatal("FormatStatusText missing count")
	}
	// Bare repository and non-repository paths.
	bare := t.TempDir()
	bcmd := exec.Command("git", "init", "--bare", "-q", bare)
	if out, err := bcmd.CombinedOutput(); err != nil {
		t.Fatalf("git init --bare: %v\n%s", err, out)
	}
	if _, err := CollectStatus(context.Background(), bare, "git"); err == nil || !strings.Contains(err.Error(), "bare") {
		t.Fatalf("expected bare repo error, got %v", err)
	}
	if _, err := CollectStatus(context.Background(), t.TempDir(), "git"); err == nil {
		t.Fatal("expected error for non-git directory")
	}
	commits, err := LoadLog(context.Background(), LogOptions{Dir: repo, MaxCount: 1, HasMaxCount: true})
	if err != nil || len(commits) != 1 || commits[0].Subject != "first" {
		t.Fatalf("LoadLog: %+v err=%v", commits, err)
	}
	if !strings.Contains(FormatLog(commits, LogOptions{ASCII: true}, false), "*  commit") {
		t.Fatal("FormatLog ASCII bullet missing")
	}

	outFile := filepath.Join(t.TempDir(), "pwned")
	if _, err := LoadLog(context.Background(), LogOptions{Dir: repo, Target: "--output=" + outFile}); err == nil {
		t.Fatalf("expected LoadLog to reject option-like target")
	}
	if _, err := os.Stat(outFile); err == nil {
		t.Fatalf("LoadLog option injection created %s", outFile)
	}

	// mapXYState covers every git porcelain code.
	for code, want := range map[byte]string{
		'M': "modified", 'A': "added", 'D': "deleted", 'R': "renamed",
		'C': "copied", 'T': "typechange", 'U': "unmerged", ' ': "unchanged",
	} {
		if got := mapXYState(code); got != want {
			t.Fatalf("mapXYState(%q) = %q, want %q", code, got, want)
		}
	}

	// FormatStatusText handles detached HEAD, upstream ahead/behind, and sibling/bare worktrees.
	txt := FormatStatusText(StatusSnapshot{
		Head:             "0123456789abcdef",
		Upstream:         "origin/main",
		Ahead:            2,
		Behind:           1,
		ChangedPathCount: 2,
		Paths: []StatusPath{
			{Path: "a.go", Index: "modified", Worktree: "unchanged"},
			{Path: "b.go", Index: "added", Worktree: "unchanged"},
		},
		Siblings: SiblingWorktrees{
			Worktrees: []Worktree{
				{Path: "/repo", Current: true},
				{Path: "/repo-wt", Head: "abcdef0123456789"},
				{Path: "/repo-bare", Bare: true},
			},
		},
	})
	for _, want := range []string{"01234567 -> origin/main (+2 -1)", "2 changed paths", "/repo-wt  [abcdef01]", "/repo-bare  [(bare)]"} {
		if !strings.Contains(txt, want) {
			t.Fatalf("FormatStatusText missing %q in:\n%s", want, txt)
		}
	}

	// Detect identifies git, jj, and sapling repositories.
	if got := Detect(repo); got != ProviderGit {
		t.Fatalf("Detect git repo = %q, want %q", got, ProviderGit)
	}
	jjDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(jjDir, ".jj"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got := Detect(jjDir); got != ProviderJJ {
		t.Fatalf("Detect jj repo = %q, want %q", got, ProviderJJ)
	}
	slDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(slDir, ".sl"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got := Detect(slDir); got != ProviderSapling {
		t.Fatalf("Detect sapling repo = %q, want %q", got, ProviderSapling)
	}
	if got := Detect(t.TempDir()); got != ProviderGit {
		t.Fatalf("Detect default fallback = %q, want %q", got, ProviderGit)
	}
}

func TestLoadJJAndSaplingLogWithStubs(t *testing.T) {
	binDir := t.TempDir()
	jjScript := "#!/bin/sh\nprintf 'h1\\037s1\\037p1 p2\\037main\\037Alice\\037a@example.com\\0372026-01-01\\037jj subject\\037jj body\\036'\n"
	slScript := "#!/bin/sh\nprintf 'h2\\037s2\\037p3\\037bm\\037Bob\\037b@example.com\\0372026-01-02\\037sl subject\\037sl body\\036'\n"
	for name, body := range map[string]string{"jj": jjScript, "sl": slScript} {
		p := filepath.Join(binDir, name)
		if err := os.WriteFile(p, []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", binDir)

	jjCommits, err := loadJJLog(context.Background(), LogOptions{Dir: t.TempDir(), MaxCount: 5, HasMaxCount: true, Target: "@"})
	if err != nil || len(jjCommits) != 1 || jjCommits[0].Subject != "jj subject" || len(jjCommits[0].Parents) != 2 {
		t.Fatalf("loadJJLog: %+v err=%v", jjCommits, err)
	}
	if empty, err := loadJJLog(context.Background(), LogOptions{Dir: t.TempDir(), MaxCount: 0, HasMaxCount: true}); err != nil || empty != nil {
		t.Fatalf("loadJJLog(0): %+v err=%v", empty, err)
	}

	slCommits, err := loadSaplingLog(context.Background(), LogOptions{Dir: t.TempDir(), MaxCount: 5, HasMaxCount: true, Target: "."})
	if err != nil || len(slCommits) != 1 || slCommits[0].Subject != "sl subject" || slCommits[0].Author != "Bob" {
		t.Fatalf("loadSaplingLog: %+v err=%v", slCommits, err)
	}
	if empty, err := loadSaplingLog(context.Background(), LogOptions{Dir: t.TempDir(), MaxCount: 0, HasMaxCount: true}); err != nil || empty != nil {
		t.Fatalf("loadSaplingLog(0): %+v err=%v", empty, err)
	}
}
