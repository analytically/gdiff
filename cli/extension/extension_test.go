package extension

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestExtensionLifecycleLocal(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	extDir := t.TempDir()
	_ = os.WriteFile(filepath.Join(extDir, "package.json"), []byte(`{"name":"demo-ext","version":"2.1.0"}`), 0o644)

	var out, errBuf bytes.Buffer
	if code := Run(context.Background(), nil, &out, &errBuf); code != 0 || !strings.Contains(out.String(), "Usage:") {
		t.Fatalf("usage: %d %q", code, out.String())
	}

	out.Reset()
	if code := Run(context.Background(), []string{"list"}, &out, &errBuf); code != 0 || !strings.Contains(out.String(), "No managed extensions") {
		t.Fatalf("empty list: %d %q", code, out.String())
	}

	out.Reset()
	if code := Run(context.Background(), []string{"install", extDir}, &out, &errBuf); code != 0 {
		t.Fatalf("install: %d %q %q", code, out.String(), errBuf.String())
	}

	out.Reset()
	if code := Run(context.Background(), []string{"list"}, &out, &errBuf); code != 0 || !strings.Contains(out.String(), "2.1.0") {
		t.Fatalf("list: %d %q", code, out.String())
	}

	out.Reset()
	if code := Run(context.Background(), []string{"update"}, &out, &errBuf); code != 0 || !strings.Contains(out.String(), "Skipping local") {
		t.Fatalf("update: %d %q", code, out.String())
	}

	out.Reset()
	if code := Run(context.Background(), []string{"remove", filepath.Base(extDir)}, &out, &errBuf); code != 0 || !strings.Contains(out.String(), "Removed") {
		t.Fatalf("remove: %d %q %q", code, out.String(), errBuf.String())
	}

	if code := Run(context.Background(), []string{"remove", "missing"}, &out, &errBuf); code != 1 {
		t.Fatalf("expected exit 1 removing missing extension, got %d", code)
	}
	if code := Run(context.Background(), []string{"bogus"}, &out, &errBuf); code != 2 {
		t.Fatalf("expected exit 2 on unknown subcommand, got %d", code)
	}
}

func TestNormalizeGitAndNpmNames(t *testing.T) {
	u, ref, name := normalizeGitSource("owner/repo@v1.2.3")
	if u != "https://github.com/owner/repo" || ref != "v1.2.3" || name != "repo" {
		t.Fatalf("unexpected normalize: %s %s %s", u, ref, name)
	}
	if got := npmPackageName("@scope/pkg@1.0.0"); got != "@scope/pkg" {
		t.Fatalf("unexpected scoped npm name: %s", got)
	}
	if got := npmPackageName("plain@latest"); got != "plain" {
		t.Fatalf("unexpected plain npm name: %s", got)
	}
	u2, ref2, name2 := normalizeGitSource("git@git.example.com:ext.git")
	if u2 != "git@git.example.com:ext.git" || ref2 != "" || name2 != "ext" {
		t.Fatalf("normalizeGitSource(scp root) = (%q, %q, %q), want (git@git.example.com:ext.git, \"\", ext)", u2, ref2, name2)
	}
}

func TestExtensionRejectsInjectionTraversalAndUnconfinedRemove(t *testing.T) {
	cfgHome := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfgHome)
	root := filepath.Join(cfgHome, "gdiff", "extensions", "installed")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	sentinel := filepath.Join(cfgHome, "gdiff", "extensions", "keep.txt")
	if err := os.WriteFile(sentinel, []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name   string
		source string
	}{
		{name: "git_option_injection", source: "--upload-pack=false;#://a/b"},
		{name: "git_ext_transport", source: "ext::sh -c false% #://a"},
		{name: "npm_option_injection", source: "npm:--version"},
		{name: "dotdot_repo_name", source: "owner/.."},
		{name: "dot_repo_name", source: "owner/."},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var out, errBuf bytes.Buffer
			if code := Run(context.Background(), []string{"install", test.source}, &out, &errBuf); code == 0 {
				t.Fatalf("install %q succeeded unexpectedly: %s", test.source, out.String())
			}
			if _, err := os.Stat(sentinel); err != nil {
				t.Fatalf("install %q deleted parent directory sentinel: %v", test.source, err)
			}
		})
	}

	// Unconfined Path in .gdiff-install.json must never be deleted by remove.
	victim := t.TempDir()
	victimFile := filepath.Join(victim, "precious.txt")
	if err := os.WriteFile(victimFile, []byte("data"), 0o644); err != nil {
		t.Fatal(err)
	}
	manifest := `{"name":"rogue","source":"local","kind":"local","path":` + `"` + filepath.ToSlash(victim) + `"}`
	if err := os.WriteFile(filepath.Join(root, "rogue"+manifestFile), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	var out, errBuf bytes.Buffer
	_ = Run(context.Background(), []string{"remove", "rogue"}, &out, &errBuf)
	if _, err := os.Stat(victimFile); err != nil {
		t.Fatalf("remove deleted unconfined victim outside extensions root: %v", err)
	}
}

func TestExtensionValidatorsAndHelpers(t *testing.T) {
	for _, u := range []string{"https://github.com/org/repo.git", "git@github.com:org/repo.git", "ssh://git@example.com/org/repo"} {
		if !isAllowedGitURL(u) {
			t.Fatalf("expected allowed git URL %q", u)
		}
	}
	for _, u := range []string{"", "file:///etc/passwd", "ext::sh", "--upload-pack=x", "http://example.com/a/b"} {
		if isAllowedGitURL(u) {
			t.Fatalf("expected disallowed git URL %q", u)
		}
	}
	for _, pkg := range []string{"foo", "@scope/bar", "a_b-c.d"} {
		if !isValidNPMPackageName(pkg) {
			t.Fatalf("expected valid npm package %q", pkg)
		}
	}
	for _, pkg := range []string{"", "--flag", "../evil", "bad name"} {
		if isValidNPMPackageName(pkg) {
			t.Fatalf("expected invalid npm package %q", pkg)
		}
	}
	if v := readPkgVersion(t.TempDir()); v != "" {
		t.Fatalf("expected empty version for missing package.json, got %q", v)
	}
	if h := gitHead(context.Background(), t.TempDir()); h != "" {
		t.Fatalf("expected empty gitHead for non-git dir, got %q", h)
	}
}

func TestExtensionInstallSupportsLeadingYesAndTildePath(t *testing.T) {
	cfgHome := t.TempDir()
	fakeHome := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfgHome)
	t.Setenv("HOME", fakeHome)
	extDir := filepath.Join(fakeHome, "my-tilde-ext")
	if err := os.MkdirAll(extDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(extDir, "package.json"), []byte(`{"name":"tilde-ext","version":"1.0.0"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	var out, errBuf bytes.Buffer
	if code := Run(context.Background(), []string{"install", "--yes", "~/my-tilde-ext"}, &out, &errBuf); code != 0 {
		t.Fatalf("install --yes ~/my-tilde-ext failed (%d): %s", code, errBuf.String())
	}
}

func TestFailedReplacementPreservesInstallation(t *testing.T) {
	root := t.TempDir()
	t.Setenv("PATH", t.TempDir())
	for _, tc := range []struct{ name, src string }{{"npm-demo", "npm:demo"}, {"demo", "https://example.invalid/acme/demo.git"}} {
		dir := filepath.Join(root, tc.name)
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(dir, "original")
		if err := os.WriteFile(path, []byte("working"), 0600); err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		if runInstall(t.Context(), root, tc.src, &out, &out) == 0 {
			t.Fatal("installer unexpectedly succeeded")
		}
		if content, err := os.ReadFile(path); err != nil || string(content) != "working" {
			t.Errorf("%s lost previous installation: %v", tc.src, err)
		}
	}
}
