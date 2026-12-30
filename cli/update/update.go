// Package update detects install method and checks for newer gdiff releases.
package update

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/analytically/gdiff/core/version"
)

// Source identifies how gdiff was installed.
type Source string

const (
	SourceNPM      Source = "npm"
	SourceHomebrew Source = "homebrew"
	SourceNix      Source = "nix"
	SourceMise     Source = "mise"
	SourcePacman   Source = "pacman"
	SourceCurl     Source = "curl"
	SourceLocal    Source = "local"
	SourceDev      Source = "dev"
)

// Options holds parsed `gdiff update` arguments.
type Options struct {
	Version string
	Method  string
	Check   bool
}

// ParseMethod validates `--method`.
func ParseMethod(val string) (Source, error) {
	switch strings.ToLower(strings.TrimSpace(val)) {
	case "npm":
		return SourceNPM, nil
	case "brew", "homebrew":
		return SourceHomebrew, nil
	case "curl":
		return SourceCurl, nil
	default:
		return "", fmt.Errorf("Unknown update method: %s\nSupported methods are `npm`, `brew`, and `curl`.", val)
	}
}

// ParseVersion validates an explicit target release version.
func ParseVersion(val string) (string, error) {
	v := strings.TrimPrefix(strings.TrimSpace(val), "v")
	if !version.IsComparable(v) {
		return "", fmt.Errorf("Invalid version: %s\nPass an exact release version such as `0.19.0`.", val)
	}
	return v, nil
}

// DetectSource classifies the running install.
func DetectSource() Source {
	if raw := strings.ToLower(strings.TrimSpace(os.Getenv("GDIFF_INSTALL_SOURCE"))); raw != "" {
		switch Source(raw) {
		case SourceNPM, SourceHomebrew, SourceNix, SourceMise, SourcePacman, SourceCurl, SourceLocal, SourceDev:
			return Source(raw)
		}
	}
	exe, err := os.Executable()
	if err != nil {
		return SourceDev
	}
	if real, err := filepath.EvalSymlinks(exe); err == nil {
		exe = real
	}
	// The installer and local source builds can share this directory.
	dir := os.Getenv("GDIFF_INSTALL_DIR")
	if dir == "" {
		if home, err := os.UserHomeDir(); err == nil {
			dir = filepath.Join(home, ".local", "bin")
		}
	}
	if real, err := filepath.EvalSymlinks(dir); dir != "" && err == nil && filepath.Dir(exe) == real {
		return SourceLocal
	}
	lower := strings.ToLower(filepath.ToSlash(exe))
	switch {
	case strings.Contains(lower, "/mise/installs/"):
		return SourceMise
	case strings.Contains(lower, "/.gdiff/bin/"):
		return SourceCurl
	case strings.Contains(lower, "/nix/store/"):
		return SourceNix
	case (strings.Contains(lower, "/cellar/") || strings.Contains(lower, "/homebrew/") || strings.Contains(lower, "/linuxbrew/")) && !strings.Contains(lower, "/node_modules/"):
		return SourceHomebrew
	case strings.Contains(lower, "/node_modules/"):
		return SourceNPM
	default:
		return SourceDev
	}
}

func describeSource(s Source) string {
	switch s {
	case SourceHomebrew:
		return "Homebrew"
	case SourceNix:
		return "Nix"
	case SourceLocal:
		return "a local binary"
	case SourceDev:
		return "a local source build"
	case SourceCurl:
		return "the install script"
	default:
		return string(s)
	}
}

// Run executes `gdiff update`. Returns the desired exit code.
func Run(ctx context.Context, opts Options, stdout, stderr io.Writer) int {
	var override Source
	if opts.Method != "" {
		m, err := ParseMethod(opts.Method)
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		override = m
	}

	target := ""
	if opts.Version != "" {
		v, err := ParseVersion(opts.Version)
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		target = v
	}

	src := DetectSource()
	if override != "" {
		src = override
	}

	if src == SourceNix || src == SourceMise || src == SourcePacman || (!opts.Check && (src == SourceDev || src == SourceLocal)) {
		fmt.Fprintf(stdout, "gdiff %s (installed with %s)\n", version.Version, describeSource(src))
		switch src {
		case SourceNix:
			fmt.Fprintln(stdout, "Update it through your Nix configuration.")
		case SourceMise:
			fmt.Fprintln(stdout, "Run `mise up gdiff` to update it.")
		case SourcePacman:
			fmt.Fprintln(stdout, "Run `pacman -Syu gdiff` to update it.")
		case SourceDev, SourceLocal:
			fmt.Fprintln(stdout, "Run `go install github.com/analytically/gdiff/cmd/gdiff@latest` to update it.")
		}
		if opts.Check {
			return 0
		}
		return 1
	}

	if src == SourceHomebrew && opts.Version != "" && !opts.Check {
		fmt.Fprintln(stderr, "Homebrew upgrades do not support pinning an explicit target version; omit <version> or use `go install`.")
		return 1
	}

	if target == "" {
		latest, err := fetchLatestVersion(ctx)
		if err != nil {
			fmt.Fprintf(stderr, "Failed to check latest version: %v\n", err)
			return 1
		}
		target = latest
	}

	fmt.Fprintf(stdout, "Installed: %s (via %s)\n", version.Version, describeSource(src))
	fmt.Fprintf(stdout, "Target:    %s\n", target)
	if !version.IsNewer(version.Version, target) && opts.Version == "" {
		fmt.Fprintln(stdout, "Already up to date.")
		return 0
	}
	if url := version.ReleaseNotesURL(target); url != "" {
		fmt.Fprintf(stdout, "Release notes: %s\n", url)
	}
	if opts.Check {
		return 0
	}

	var cmd *exec.Cmd
	switch src {
	case SourceNPM:
		fmt.Fprintln(stderr, "gdiff is distributed as a Go binary, not an npm package; update with `go install github.com/analytically/gdiff/cmd/gdiff@latest`.")
		return 1
	case SourceHomebrew:
		cmd = exec.CommandContext(ctx, "brew", "upgrade", "gdiff")
	case SourceCurl:
		fmt.Fprintln(stderr, "Refusing unverified remote `curl | sh` execution; update safely with `go install github.com/analytically/gdiff/cmd/gdiff@latest`.")
		return 1
	}
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	if err := cmd.Run(); err != nil {
		fmt.Fprintf(stderr, "Update failed: %v\n", err)
		return 1
	}
	return 0
}

var latestReleaseURL = "https://api.github.com/repos/analytically/gdiff/releases/latest"

func fetchLatestVersion(ctx context.Context) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, latestReleaseURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	var payload struct {
		TagName string `json:"tag_name"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&payload); err != nil {
		return "", err
	}
	v := strings.TrimPrefix(payload.TagName, "v")
	if !version.IsComparable(v) {
		return "", fmt.Errorf("unexpected release tag %q", payload.TagName)
	}
	return v, nil
}
