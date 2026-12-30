package update

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/analytically/gdiff/core/version"
)

func TestUpdateSourcesAndValidation(t *testing.T) {
	if _, err := ParseMethod("brew"); err != nil {
		t.Fatal(err)
	}
	if _, err := ParseMethod("apt"); err == nil {
		t.Fatal("expected error for apt")
	}
	if v, err := ParseVersion("v1.2.3"); err != nil || v != "1.2.3" {
		t.Fatalf("ParseVersion: %s %v", v, err)
	}
	if _, err := ParseVersion("bad"); err == nil {
		t.Fatal("expected error for bad version")
	}
	t.Setenv("GDIFF_INSTALL_SOURCE", "pacman")
	var out, errBuf bytes.Buffer
	code := Run(context.Background(), Options{Check: true}, &out, &errBuf)
	if code != 0 || !strings.Contains(out.String(), "pacman -Syu gdiff") {
		t.Fatalf("pacman check: code=%d out=%q err=%q", code, out.String(), errBuf.String())
	}

	// Explicit version under Homebrew must error cleanly instead of silently ignoring target.
	out.Reset()
	errBuf.Reset()
	code = Run(context.Background(), Options{Method: "brew", Version: "99.99.99"}, &out, &errBuf)
	if code == 0 || !strings.Contains(strings.ToLower(errBuf.String()), "homebrew") {
		t.Fatalf("expected explicit Homebrew version error, got code=%d out=%q err=%q", code, out.String(), errBuf.String())
	}

	// SourceCurl must refuse unverified remote curl|sh shell execution.
	out.Reset()
	errBuf.Reset()
	code = Run(context.Background(), Options{Method: "curl", Version: "99.99.99"}, &out, &errBuf)
	if code == 0 || !strings.Contains(strings.ToLower(errBuf.String()), "unverified") {
		t.Fatalf("expected curl|sh refusal error, got code=%d out=%q err=%q", code, out.String(), errBuf.String())
	}

	// SourceNPM must refuse npm execution.
	out.Reset()
	errBuf.Reset()
	code = Run(context.Background(), Options{Method: "npm", Version: "99.99.99"}, &out, &errBuf)
	if code == 0 || !strings.Contains(strings.ToLower(errBuf.String()), "go binary") {
		t.Fatalf("expected npm refusal error, got code=%d out=%q err=%q", code, out.String(), errBuf.String())
	}

	// DetectSource honors GDIFF_INSTALL_SOURCE and falls back to dev for test binary.
	for _, src := range []Source{SourceNPM, SourceHomebrew, SourceNix, SourceMise, SourcePacman, SourceCurl, SourceDev} {
		t.Setenv("GDIFF_INSTALL_SOURCE", string(src))
		if got := DetectSource(); got != src {
			t.Fatalf("DetectSource(%q) = %q", src, got)
		}
		if desc := describeSource(src); desc == "" {
			t.Fatalf("empty describeSource(%q)", src)
		}
	}
	t.Setenv("GDIFF_INSTALL_SOURCE", "")
	if got := DetectSource(); got != SourceDev {
		t.Fatalf("expected dev source for test binary, got %q", got)
	}

	// Check nix/mise/dev non-check return code is 1 with helpful instruction.
	for _, tc := range []struct {
		src  string
		want string
	}{
		{"nix", "Nix configuration"},
		{"mise", "mise up gdiff"},
		{"dev", "go install"},
	} {
		t.Setenv("GDIFF_INSTALL_SOURCE", tc.src)
		out.Reset()
		errBuf.Reset()
		code = Run(context.Background(), Options{}, &out, &errBuf)
		if code != 1 || !strings.Contains(out.String(), tc.want) {
			t.Fatalf("Run(%s): code=%d out=%q", tc.src, code, out.String())
		}
	}
}

func TestFetchLatestVersionAndCheckFlow(t *testing.T) {
	origURL := latestReleaseURL
	defer func() { latestReleaseURL = origURL }()

	var status int
	var body string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(status)
		_, _ = fmt.Fprint(w, body)
	}))
	defer srv.Close()
	latestReleaseURL = srv.URL

	// Already up to date.
	status = http.StatusOK
	body = fmt.Sprintf(`{"tag_name":"v%s"}`, version.Version)
	var out, errBuf bytes.Buffer
	code := Run(context.Background(), Options{Method: "brew", Check: true}, &out, &errBuf)
	if code != 0 || !strings.Contains(out.String(), "Already up to date") {
		t.Fatalf("up-to-date check failed: code=%d out=%q err=%q", code, out.String(), errBuf.String())
	}

	// Newer version available prints release notes URL.
	body = `{"tag_name":"v99.0.0"}`
	out.Reset()
	errBuf.Reset()
	code = Run(context.Background(), Options{Method: "brew", Check: true}, &out, &errBuf)
	if code != 0 || !strings.Contains(out.String(), "99.0.0") || !strings.Contains(out.String(), "Release notes:") {
		t.Fatalf("newer version check failed: code=%d out=%q err=%q", code, out.String(), errBuf.String())
	}

	t.Setenv("GDIFF_INSTALL_SOURCE", "dev")
	out.Reset()
	if code := Run(t.Context(), Options{Check: true}, &out, &errBuf); code != 0 || !strings.Contains(out.String(), "99.0.0") {
		t.Errorf("local install skipped release check: %q", out.String())
	}

	// Non-200 HTTP response errors cleanly.
	status = http.StatusInternalServerError
	out.Reset()
	errBuf.Reset()
	code = Run(context.Background(), Options{Method: "brew", Check: true}, &out, &errBuf)
	if code != 1 || !strings.Contains(errBuf.String(), "HTTP 500") {
		t.Fatalf("expected HTTP 500 error, got code=%d err=%q", code, errBuf.String())
	}

	// Invalid tag errors cleanly.
	status = http.StatusOK
	body = `{"tag_name":"not-a-semver"}`
	out.Reset()
	errBuf.Reset()
	code = Run(context.Background(), Options{Method: "brew", Check: true}, &out, &errBuf)
	if code != 1 || !strings.Contains(errBuf.String(), "unexpected release tag") {
		t.Fatalf("expected invalid tag error, got code=%d err=%q", code, errBuf.String())
	}
}

func TestScriptInstallLocation(t *testing.T) {
	if os.Getenv("GDIFF_TEST_INSTALL") == "1" {
		if DetectSource() == SourceDev {
			t.Fatal("installer path misidentified as development build")
		}
		return
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	path := filepath.Join(home, ".local", "bin", "gdiff")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, b, 0700); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(path, "-test.run=^TestScriptInstallLocation$")
	cmd.Env = append(os.Environ(), "GDIFF_TEST_INSTALL=1", "GDIFF_INSTALL_DIR=", "GDIFF_INSTALL_SOURCE=", "HOME="+home)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
}
