package main_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReviewCLI(t *testing.T) {
	bin := gdiffBin(t)
	makeRepo := func(t *testing.T) (string, func(*testing.T, string, ...string) string, func(string, string)) {
		t.Helper()
		d := t.TempDir()
		home := t.TempDir()
		env := []string{
			"GDIFF_MCP_DISABLE=1",
			"HOME=" + home,
			"XDG_CONFIG_HOME=" + home,
			"XDG_STATE_HOME=" + home,
			"GIT_CONFIG_NOSYSTEM=1",
			"GIT_AUTHOR_NAME=Test",
			"GIT_AUTHOR_EMAIL=test@example.org",
			"GIT_COMMITTER_NAME=Test",
			"GIT_COMMITTER_EMAIL=test@example.org",
			"GIT_AUTHOR_DATE=2026-03-01T10:00:00+0530",
			"GIT_COMMITTER_DATE=2026-03-01T10:00:00+0530",
		}
		run := func(t *testing.T, command string, args ...string) string {
			t.Helper()
			wd := d
			switch command {
			case "gdiff":
				command = bin
			case "sub/gdiff":
				command = bin
				wd = filepath.Join(d, "sub")
			}
			code, out, errOut := runCmd(t, wd, env, "", command, args...)
			if code != 0 {
				t.Fatalf("%v %v exited %d: %s", command, args, code, errOut)
			}
			return strings.TrimSpace(out)
		}
		write := func(name, text string) {
			t.Helper()
			if err := os.WriteFile(filepath.Join(d, name), []byte(text), 0644); err != nil {
				t.Fatal(err)
			}
		}
		run(t, "git", "init", "-qb", "main")
		write("file", "first\n")
		run(t, "git", "add", "file")
		run(t, "git", "commit", "-qm", "first")
		return d, run, write
	}
	t.Run("Compare", func(t *testing.T) {
		_, run, write := makeRepo(t)
		for n := 1; n <= 4; n++ {
			write("f.go", fmt.Sprintf("package p\nfunc F() int { return %d }\n", n))
			if n <= 3 {
				run(t, "git", "add", "f.go")
			}
			if n <= 2 {
				run(t, "git", "commit", "-qm", fmt.Sprint(n))
			}
		}
		sha := run(t, "git", "rev-parse", "HEAD")
		t.Run("StagedOrder", func(t *testing.T) {
			first := run(t, "gdiff", sha, "--staged", "--", "f.go")
			last := run(t, "gdiff", "--staged", sha, "--", "f.go")
			if first != last || !strings.Contains(first, "return 3") {
				t.Errorf("different staged reviews %q %q", first, last)
			}
		})
		t.Run("Order", func(t *testing.T) {
			a := run(t, "gdiff", sha, "--mode", "smart", "--", "f.go")
			b := run(t, "gdiff", "--mode", "smart", sha, "--", "f.go")
			if a != b {
				t.Errorf("SHA first:\n%s\n--mode first:\n%s", a, b)
			}
		})
		for _, c := range []struct {
			name string
			args []string
			want string
		}{{"WorkingTree", nil, "3"}, {"Staged", []string{"--staged", "HEAD^"}, "1"}} {
			t.Run(c.name, func(t *testing.T) {
				args := append([]string{"diff", "--structural"}, c.args...)
				out := run(t, "gdiff", append(args, "--", "f.go")...)
				if !strings.Contains(out, "-func F() int { return "+c.want+" }") {
					t.Errorf("expected old value %s, got\n%s", c.want, out)
				}
			})
		}
	})
	t.Run("Pathspec", func(t *testing.T) {
		dir, run, write := makeRepo(t)
		if err := os.Mkdir(filepath.Join(dir, "sub"), 0755); err != nil {
			t.Fatal(err)
		}
		write("a.txt", "root\n")
		write("sub/b.txt", "sub\n")
		write("sub/exclude.txt", "ignored\n")
		run(t, "git", "add", ".")
		run(t, "git", "commit", "-qm", "text")
		top := run(t, "sub/gdiff", "show", "HEAD", "--", ":(glob,top)*.txt")
		if !strings.Contains(top, "a.txt") || strings.Contains(top, "b.txt") {
			t.Errorf("invalid top match: %s", top)
		}
		out := run(t, "sub/gdiff", "show", "HEAD", "--", ":(glob)*.txt", ":(exclude,glob)ex*.txt")
		if !strings.Contains(out, "b.txt") || strings.Contains(out, "a.txt") || strings.Contains(out, "exclude.txt") {
			t.Errorf("expected only sub/b.txt, got\n%s", out)
		}
	})
	t.Run("Revision", func(t *testing.T) {
		dir, run, write := makeRepo(t)
		write("other", "second\n")
		run(t, "git", "add", "other")
		run(t, "git", "commit", "-qm", "second")
		home := t.TempDir()
		code, out, errOut := runCmd(t, dir, []string{"HOME=" + home, "XDG_CONFIG_HOME=" + home, "XDG_STATE_HOME=" + home, "GDIFF_MCP_DISABLE=1"}, "", bin, "reviews", "approve", "file")
		if code == 0 {
			t.Errorf("approved a filename as a revision: %s %s", out, errOut)
		}
	})
	t.Run("ReviewPathBoundary", func(t *testing.T) {
		_, run, write := makeRepo(t)
		write("--record", "a\n")
		run(t, "git", "add", "--", "--record")
		run(t, "git", "commit", "-qm", "add")
		out := run(t, "gdiff", "review-pack", "--json", "--", "--record")
		if strings.Contains(out, "\"round\":") {
			t.Error("a path named --record wrote a sent round")
		}
	})
	t.Run("SessionID", func(t *testing.T) {
		d, _, _ := makeRepo(t)
		home := t.TempDir()
		path := filepath.Join(home, ".claude", "projects", "demo")
		if err := os.MkdirAll(path, 0700); err != nil {
			t.Fatal(err)
		}
		id := "12345678-9abc-4def-8123-a123456789ab"
		if err := os.WriteFile(filepath.Join(path, id+".jsonl"), []byte("{}\n"), 0600); err != nil {
			t.Fatal(err)
		}
		code, out, errOut := runCmd(t, d, []string{"HOME=" + home, "PATH=" + home, "ANTIGRAVITY_LS_ADDRESS="}, "", bin, "send", "--list")
		if code != 0 || !strings.Contains(out, id) {
			t.Errorf("unusable ID %q %q", out, errOut)
		}
	})
	t.Run("Help", func(t *testing.T) {
		_, run, _ := makeRepo(t)
		for _, c := range []struct{ name, word string }{{"feedback", "preview"}, {"send", "required"}, {"update", "check only"}, {"diff", "--commits"}} {
			if !strings.Contains(run(t, "gdiff", c.name, "--help"), c.word) {
				t.Errorf("%s help must explain %s", c.name, c.word)
			}
		}
		if strings.Contains(run(t, "gdiff", "diff", "--help"), "--extension <path>") {
			t.Error("unavailable extension loader advertised")
		}
	})
	t.Run("Extra", func(t *testing.T) {
		dir, run, write := makeRepo(t)
		write("old.go", "package x\nimport _ \"embed\"\n//go:embed a.txt\nvar f string\n")
		write("new.go", "package x\nimport _ \"embed\"\n//go:embed b.txt\nvar f string\n")
		if out := run(t, "gdiff", "diff", "--structural", "--ignore-comments", "--files", "old.go", "new.go"); !strings.Contains(out, "b.txt") {
			t.Errorf("missing directive: %s", out)
		}
		write("a.txt", "x\n")
		write("b.txt", "x")
		if out := run(t, "gdiff", "diff", "--files", "a.txt", "b.txt"); !strings.Contains(out, "No newline") {
			t.Errorf("lost newline: %s", out)
		}
		for _, name := range []string{"left", "right"} {
			if err := os.Mkdir(filepath.Join(dir, name), 0755); err != nil {
				t.Fatal(err)
			}
			write(name+"/one", name)
		}
		home := t.TempDir()
		env := []string{"HOME=" + home, "XDG_CONFIG_HOME=" + home, "XDG_STATE_HOME=" + home, "GDIFF_MCP_DISABLE=1"}
		for _, cmd := range []string{
			"diff --files left right",
			"diff --mode=thing",
			"diff --tab-width=999",
			"diff --scroll-off 234",
			"diff --file-gap 99",
			"diff --hunk-gap 9",
			"show --staged",
			"status --foo",
			"status --static=bogus",
			"structural --nonsense",
			"review-pack --coverage missing.out",
			"diff --vcs jj",
			"log --vcs madeup",
			"diff --extension missing",
			"--extension missing diff",
			"--disable-extension bogus diff",
			"--no-extensions gh --help",
			"review-pack --coverage",
			"review-pack --invalid",
			"review-pack HEAD HEAD",
			"reviews approve HEAD extra",
			"reviews --invalid",
			"patch - b.txt",
			"show --files a.txt b.txt",
			"diff --files a.txt b.txt HEAD",
		} {
			code, _, _ := runCmd(t, dir, env, "", bin, strings.Fields(cmd)...)
			if code == 0 {
				t.Errorf("expected error for %q", cmd)
			}
		}
		for _, args := range [][]string{{"difftool", "--mode=thing", "missing", "missing2"}, {"open", "--tab-width=999", "missing"}, {"pager", "--mode=thing"}, {"difftool", "--scroll-off=41", "missing", "missing2"}, {"diff", "--cursor-line=bad"}} {
			code, _, msg := runCmd(t, dir, env, "", bin, args...)
			if code == 0 || !strings.Contains(msg, "invalid") {
				t.Errorf("expected validation for %v, got %d %q", args, code, msg)
			}
		}
		for _, cmd := range []string{"diff", "patch", "show", "pager"} {
			if !strings.Contains(run(t, "gdiff", cmd, "--help"), "smart") {
				t.Errorf("%s help missing smart", cmd)
			}
		}
		if out := run(t, "gdiff", "status", "--static", "--color", "always"); !strings.Contains(out, "\x1b[") {
			t.Errorf("missing status color: %q", out)
		}
	})
	t.Run("Iota", func(t *testing.T) {
		_, run, write := makeRepo(t)
		write("old.go", "package x\nconst (\n A = iota\n B\n C\n)\n")
		write("new.go", "package x\nconst (\n A = iota\n C\n B\n)\n")
		out := run(t, "gdiff", "diff", "--structural", "--files", "old.go", "new.go")
		if !strings.Contains(out, "@@") {
			t.Errorf("missing change to B and C: %s", out)
		}
	})
	t.Run("Untracked", func(t *testing.T) {
		_, run, write := makeRepo(t)
		write("other.txt", "a\nb\nc\nd\n")
		t.Run("Summary", func(t *testing.T) {
			if out := run(t, "gdiff", "status", "--summary"); out != "main ?1" {
				t.Errorf("want main ?1, got %s", out)
			}
		})
		t.Run("Count", func(t *testing.T) {
			if out := run(t, "gdiff", "diff", "--", "other.txt"); !strings.Contains(out, "+4 -0") {
				t.Errorf("want +4 -0, got\n%s", out)
			}
		})
	})
	t.Run("UTC", func(t *testing.T) {
		_, run, _ := makeRepo(t)
		out := run(t, "gdiff", "log", "--static", "--max-count", "1")
		if strings.Contains(out, "10:00:00Z") {
			t.Errorf("10:00 +0530 should be 04:30Z, got\n%s", out)
		}
	})
}
