// Package extension installs, lists, updates, and removes extension repositories.
package extension

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/analytically/gdiff/core/config"
)

// Record describes one managed extension installed via `gdiff extension install`.
type Record struct {
	Name         string    `json:"name"`
	Source       string    `json:"source"`
	Kind         string    `json:"kind"` // local, git, npm
	Version      string    `json:"version,omitempty"`
	Commit       string    `json:"commit,omitempty"`
	Path         string    `json:"path"`
	InstalledAt  time.Time `json:"installedAt"`
	ManifestPath string    `json:"-"`
}

const manifestFile = ".gdiff-install.json"

// Run dispatches `gdiff extension <subcommand>`.
func Run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		printUsage(stdout)
		return 0
	}
	sub := args[0]
	rest := args[1:]
	root := config.InstalledExtensionsRoot()
	if root == "" {
		fmt.Fprintln(stderr, "Could not resolve extension install directory.")
		return 1
	}

	switch sub {
	case "list", "ls":
		return runList(root, stdout, stderr)
	case "install", "add":
		pos, badFlag := stripExtensionFlags(rest)
		if badFlag != "" {
			_, _ = fmt.Fprintf(stderr, "Unknown option: %s\n", badFlag)
			return 2
		}
		if len(pos) == 0 {
			fmt.Fprintln(stderr, "Usage: gdiff extension install <source> [--yes]")
			return 2
		}
		return runInstall(ctx, root, pos[0], stdout, stderr)
	case "update":
		pos, badFlag := stripExtensionFlags(rest)
		if badFlag != "" {
			_, _ = fmt.Fprintf(stderr, "Unknown option: %s\n", badFlag)
			return 2
		}
		name := ""
		if len(pos) > 0 {
			name = pos[0]
		}
		return runUpdate(ctx, root, name, stdout, stderr)
	case "remove", "rm", "uninstall":
		pos, badFlag := stripExtensionFlags(rest)
		if badFlag != "" {
			_, _ = fmt.Fprintf(stderr, "Unknown option: %s\n", badFlag)
			return 2
		}
		if len(pos) == 0 {
			fmt.Fprintln(stderr, "Usage: gdiff extension remove <name>")
			return 2
		}
		return runRemove(root, pos[0], stdout, stderr)
	default:
		fmt.Fprintf(stderr, "Unknown extension subcommand: %s\n", sub)
		return 2
	}
}

func stripExtensionFlags(args []string) ([]string, string) {
	var pos []string
	afterDash := false
	for _, a := range args {
		if afterDash {
			pos = append(pos, a)
			continue
		}
		if a == "--" {
			afterDash = true
			continue
		}
		if a == "--yes" || a == "-y" {
			continue
		}
		if strings.HasPrefix(a, "-") {
			return nil, a
		}
		pos = append(pos, a)
	}
	return pos, ""
}

func runList(root string, stdout, stderr io.Writer) int {
	records, err := loadRecords(root)
	if err != nil {
		fmt.Fprintf(stderr, "Failed to list extensions: %v\n", err)
		return 1
	}
	if len(records) == 0 {
		fmt.Fprintln(stdout, "No managed extensions installed.")
		return 0
	}
	for _, r := range records {
		ver := r.Version
		if ver == "" {
			ver = "-"
		}
		commit := r.Commit
		if len(commit) > 10 {
			commit = commit[:10]
		}
		if commit == "" {
			commit = "-"
		}
		fmt.Fprintf(stdout, "%-28s  kind=%-5s  version=%-10s  commit=%-10s  %s\n",
			r.Name, r.Kind, ver, commit, r.Source)
	}
	return 0
}

func runInstall(ctx context.Context, root, source string, stdout, stderr io.Writer) int {
	if strings.HasPrefix(source, "-") || strings.TrimSpace(source) == "" {
		fmt.Fprintf(stderr, "Invalid extension source %q\n", source)
		return 2
	}
	if err := os.MkdirAll(root, 0o755); err != nil {
		fmt.Fprintf(stderr, "Failed to create extension dir: %v\n", err)
		return 1
	}

	stage, err := os.MkdirTemp(root, ".install-*")
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.RemoveAll(stage)
		}
	}()
	next := filepath.Join(stage, "next")
	var rec Record
	switch {
	case strings.HasPrefix(source, "npm:"):
		spec := strings.TrimPrefix(source, "npm:")
		if spec == "" || strings.HasPrefix(spec, "-") {
			fmt.Fprintf(stderr, "Invalid npm package spec %q\n", source)
			return 2
		}
		name := npmPackageName(spec)
		if !isValidNPMPackageName(name) {
			fmt.Fprintf(stderr, "Invalid npm package name %q\n", name)
			return 2
		}
		dirName := safeDirName("npm-" + name)
		dest, ok := confinedChild(root, dirName)
		if !ok {
			fmt.Fprintf(stderr, "Invalid npm package name %q\n", name)
			return 2
		}
		if err := os.MkdirAll(next, 0o755); err != nil {
			fmt.Fprintf(stderr, "Failed to create dir: %v\n", err)
			return 1
		}
		cmd := exec.CommandContext(ctx, "npm", "install", "--prefix", next, "--ignore-scripts", "--no-audit", "--no-fund", "--", spec)
		cmd.Stdout = stdout
		cmd.Stderr = stderr
		if err := cmd.Run(); err != nil {
			fmt.Fprintf(stderr, "npm install failed: %v\n", err)
			return 1
		}
		rec = Record{Name: "npm:" + name, Source: source, Kind: "npm", Version: readPkgVersion(filepath.Join(next, "node_modules", name, "package.json")), Path: dest, InstalledAt: time.Now().UTC()}

	case isLocalPath(source):
		expanded := expandHomePath(source)
		abs, err := filepath.Abs(expanded)
		if err != nil {
			fmt.Fprintf(stderr, "Invalid path %q: %v\n", source, err)
			return 1
		}
		if _, err := os.Stat(abs); err != nil {
			fmt.Fprintf(stderr, "Source path not found: %s\n", abs)
			return 1
		}
		name := filepath.Base(abs)
		dest, ok := confinedChild(root, safeDirName(name))
		if !ok {
			fmt.Fprintf(stderr, "Invalid extension directory name %q\n", name)
			return 2
		}
		if err := os.Symlink(abs, next); err != nil {
			fmt.Fprintf(stderr, "Failed to link extension: %v\n", err)
			return 1
		}
		rec = Record{Name: name, Source: abs, Kind: "local", Version: readPkgVersion(filepath.Join(abs, "package.json")), Path: dest, InstalledAt: time.Now().UTC()}

	default:
		gitURL, ref, name := normalizeGitSource(source)
		if !isAllowedGitURL(gitURL) || strings.HasPrefix(ref, "-") {
			fmt.Fprintf(stderr, "Invalid or unsupported git extension URL %q\n", source)
			return 2
		}
		dest, ok := confinedChild(root, safeDirName(name))
		if !ok {
			fmt.Fprintf(stderr, "Invalid extension name %q\n", name)
			return 2
		}
		args := []string{"clone", "--depth", "1"}
		if ref != "" {
			args = append(args, "--branch", ref)
		}
		args = append(args, "--", gitURL, next)
		cmd := exec.CommandContext(ctx, "git", args...)
		cmd.Stdout = stdout
		cmd.Stderr = stderr
		if err := cmd.Run(); err != nil {
			fmt.Fprintf(stderr, "git clone failed: %v\n", err)
			return 1
		}
		commit := gitHead(ctx, next)
		rec = Record{Name: name, Source: source, Kind: "git", Version: readPkgVersion(filepath.Join(next, "package.json")), Commit: commit, Path: dest, InstalledAt: time.Now().UTC()}
	}

	// Keep the previous install recoverable until both replacements succeed.
	backup := filepath.Join(stage, "previous")
	hadPrevious := true
	if err := os.Rename(rec.Path, backup); os.IsNotExist(err) {
		hadPrevious = false
	} else if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	if err = os.Rename(next, rec.Path); err == nil {
		if err = saveRecord(root, rec); err != nil {
			if moveErr := os.Rename(rec.Path, next); moveErr != nil {
				cleanup = false
				fmt.Fprintf(stderr, "Failed to move replacement aside: %v (backup %s)\n", moveErr, backup)
			}
		}
	}
	if err != nil {
		fmt.Fprintf(stderr, "Failed to install %s: %v\n", rec.Name, err)
		if hadPrevious {
			if restoreErr := os.Rename(backup, rec.Path); restoreErr != nil {
				cleanup = false
				fmt.Fprintf(stderr, "Failed to restore installation from %s: %v\n", backup, restoreErr)
			}
		}
		return 1
	}
	fmt.Fprintf(stdout, "Installed %s (%s)\n", rec.Name, rec.Source)
	return 0
}

func runUpdate(ctx context.Context, root, name string, stdout, stderr io.Writer) int {
	records, err := loadRecords(root)
	if err != nil {
		fmt.Fprintf(stderr, "Failed to read extensions: %v\n", err)
		return 1
	}
	updated := 0
	for _, r := range records {
		if name != "" && r.Name != name {
			continue
		}
		if r.Kind == "local" {
			fmt.Fprintf(stdout, "Skipping local extension %s\n", r.Name)
			continue
		}
		if code := runInstall(ctx, root, r.Source, stdout, stderr); code != 0 {
			return code
		}
		updated++
	}
	if name != "" && updated == 0 {
		fmt.Fprintf(stderr, "No installed extension named %q.\n", name)
		return 1
	}
	return 0
}

func runRemove(root, name string, stdout, stderr io.Writer) int {
	records, err := loadRecords(root)
	if err != nil {
		fmt.Fprintf(stderr, "Failed to read extensions: %v\n", err)
		return 1
	}
	cleanRoot := filepath.Clean(root)
	for _, r := range records {
		if r.Name == name || filepath.Base(r.Path) == name {
			cleanTarget := filepath.Clean(r.Path)
			if cleanTarget == cleanRoot || filepath.Dir(cleanTarget) != cleanRoot {
				fmt.Fprintf(stderr, "Refusing to remove unconfined extension path %q\n", r.Path)
				return 1
			}
			_ = os.RemoveAll(cleanTarget)
			if r.ManifestPath != "" {
				if cleanMF := filepath.Clean(r.ManifestPath); filepath.Dir(cleanMF) == cleanRoot {
					_ = os.Remove(cleanMF)
				}
			}
			if mf, ok := confinedChild(root, safeDirName(r.Name)+manifestFile); ok {
				_ = os.Remove(mf)
			}
			fmt.Fprintf(stdout, "Removed %s\n", r.Name)
			return 0
		}
	}
	fmt.Fprintf(stderr, "No installed extension named %q.\n", name)
	return 1
}

func loadRecords(root string) ([]Record, error) {
	entries, err := os.ReadDir(root)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var out []Record
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), manifestFile) {
			continue
		}
		data, err := os.ReadFile(filepath.Join(root, e.Name()))
		if err != nil {
			continue
		}
		var r Record
		if json.Unmarshal(data, &r) == nil {
			r.ManifestPath = filepath.Join(root, e.Name())
			out = append(out, r)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

func saveRecord(root string, r Record) error {
	mf, ok := confinedChild(root, safeDirName(r.Name)+manifestFile)
	if !ok {
		return fmt.Errorf("invalid extension record name %q", r.Name)
	}
	data, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(root, ".record-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	_, err = tmp.Write(data)
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(tmp.Name(), mf)
}

func isLocalPath(s string) bool {
	return strings.HasPrefix(s, ".") || strings.HasPrefix(s, "/") || strings.HasPrefix(s, "~/")
}

func expandHomePath(s string) string {
	if strings.HasPrefix(s, "~/") {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			return filepath.Join(home, s[2:])
		}
	}
	return s
}

func isAllowedGitURL(u string) bool {
	if u == "" || strings.HasPrefix(u, "-") {
		return false
	}
	for i := range len(u) {
		if u[i] < 0x20 || u[i] == 0x7f {
			return false
		}
	}
	if strings.HasPrefix(u, "https://") || strings.HasPrefix(u, "ssh://") {
		return true
	}
	if strings.HasPrefix(u, "git@") {
		colon := strings.IndexByte(u, ':')
		return colon > len("git@") && colon+1 < len(u)
	}
	return false
}

func normalizeGitSource(source string) (url, ref, name string) {
	s := strings.TrimSpace(source)
	switch {
	case strings.HasPrefix(s, "git://"):
		s = "https://" + strings.TrimPrefix(s, "git://")
	case strings.HasPrefix(s, "git:https://"), strings.HasPrefix(s, "git:ssh://"):
		s = strings.TrimPrefix(s, "git:")
	case strings.HasPrefix(s, "git:"):
		rest := strings.TrimLeft(strings.TrimPrefix(s, "git:"), "/")
		s = "https://" + rest
	case !strings.Contains(s, "://") && !strings.HasPrefix(s, "git@"):
		s = "https://github.com/" + s
	}

	// Locate start of repo name segment so "@ref" (including slash branches like "@feature/sub")
	// is split cleanly without matching the user@host prefix in ssh/git@ URLs.
	repoStart := 0
	if idx := strings.Index(s, "://"); idx >= 0 {
		afterScheme := idx + 3
		// Skip host/owner/ -> repo starts after second '/' following scheme.
		if s1 := strings.IndexByte(s[afterScheme:], '/'); s1 >= 0 {
			if s2 := strings.IndexByte(s[afterScheme+s1+1:], '/'); s2 >= 0 {
				repoStart = afterScheme + s1 + 1 + s2 + 1
			} else {
				repoStart = afterScheme + s1 + 1
			}
		}
	} else if strings.HasPrefix(s, "git@") {
		if colon := strings.IndexByte(s, ':'); colon >= 0 {
			repoStart = colon + 1
		}
	}
	if repoStart > 0 && repoStart < len(s) {
		if at := strings.IndexByte(s[repoStart:], '@'); at >= 0 {
			ref = s[repoStart+at+1:]
			s = s[:repoStart+at]
		}
	}
	url = s
	sep := strings.LastIndex(s, "/")
	if strings.HasPrefix(s, "git@") {
		if colon := strings.IndexByte(s, ':'); colon > sep {
			sep = colon
		}
	}
	tail := s
	if sep >= 0 && sep+1 < len(s) {
		tail = s[sep+1:]
	}
	base := filepath.Base(strings.TrimSuffix(tail, ".git"))
	return url, ref, base
}

func isValidNPMPackageName(name string) bool {
	if name == "" || len(name) > 214 || strings.HasPrefix(name, "-") || strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_") || strings.Contains(name, "..") || strings.Contains(name, "\\") {
		return false
	}
	checkSeg := func(seg string) bool {
		if seg == "" || seg == "." || seg == ".." || strings.HasPrefix(seg, "-") {
			return false
		}
		for i := 0; i < len(seg); i++ {
			c := seg[i]
			if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '_' || c == '.' {
				continue
			}
			return false
		}
		return true
	}
	if strings.HasPrefix(name, "@") {
		scope, pkg, ok := strings.Cut(name[1:], "/")
		return ok && !strings.Contains(pkg, "/") && checkSeg(scope) && checkSeg(pkg)
	}
	return !strings.Contains(name, "/") && checkSeg(name)
}

func npmPackageName(spec string) string {
	if strings.HasPrefix(spec, "@") {
		parts := strings.SplitN(spec[1:], "@", 2)
		return "@" + parts[0]
	}
	parts := strings.SplitN(spec, "@", 2)
	return parts[0]
}

func readPkgVersion(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	var pkg struct {
		Version string `json:"version"`
	}
	if json.Unmarshal(data, &pkg) != nil {
		return ""
	}
	return pkg.Version
}

func gitHead(ctx context.Context, dir string) string {
	out, err := exec.CommandContext(ctx, "git", "-C", dir, "rev-parse", "HEAD").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

func confinedChild(root, name string) (string, bool) {
	if name == "" || name == "." || name == ".." || strings.ContainsAny(name, `/\`) {
		return "", false
	}
	cleanRoot := filepath.Clean(root)
	dest := filepath.Join(cleanRoot, name)
	if dest == cleanRoot || filepath.Dir(dest) != cleanRoot {
		return "", false
	}
	return dest, true
}

func safeDirName(s string) string {
	s = strings.TrimSpace(s)
	if s == "" || s == "." || s == ".." {
		return ""
	}
	r := strings.NewReplacer("/", "__", "\\", "__", ":", "_", "@", "")
	out := r.Replace(s)
	if out == "." || out == ".." {
		return ""
	}
	return out
}

func printUsage(w io.Writer) {
	fmt.Fprintln(w, "Usage: gdiff extension <install|list|update|remove>")
}
