// Package skills embeds and materializes bundled agent review skills.
package skills

import (
	"embed"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/analytically/gdiff/core/config"
)

//go:embed data/gdiff-review/SKILL.md
var bundled embed.FS

// Names lists all bundled skills.
var Names = []string{"gdiff-review"}

// DefaultSkill is used when no name is passed to `gdiff skill show|path`.
const DefaultSkill = "gdiff-review"

// Resolve normalizes a skill name or alias.
func Resolve(name string) (string, bool) {
	n := strings.TrimSpace(strings.ToLower(name))
	if n == "" {
		return DefaultSkill, true
	}
	switch n {
	case "gdiff-review", "review":
		return "gdiff-review", true
	default:
		return "", false
	}
}

// Read returns the embedded SKILL.md document for name.
func Read(name string) (string, error) {
	canonical, ok := Resolve(name)
	if !ok {
		return "", fmt.Errorf("Unknown skill: %s\nAvailable skills: %s", name, strings.Join(Names, ", "))
	}
	data, err := bundled.ReadFile("data/" + canonical + "/SKILL.md")
	if err != nil {
		return "", err
	}
	return string(data), nil
}

// Path returns a readable filesystem path containing the bundled SKILL.md,
// materializing it into the user's state directory if not already placed beside the binary.
func Path(name string) (string, error) {
	canonical, ok := Resolve(name)
	if !ok {
		return "", fmt.Errorf("Unknown skill: %s\nAvailable skills: %s", name, strings.Join(Names, ", "))
	}
	if exe, err := os.Executable(); err == nil {
		cand := filepath.Join(filepath.Dir(exe), "skills", canonical, "SKILL.md")
		if _, err := os.Stat(cand); err == nil {
			return cand, nil
		}
	}
	stateDir := config.UserStateDir()
	var baseDir string
	if stateDir != "" {
		baseDir = filepath.Join(stateDir, "gdiff")
	} else {
		baseDir = filepath.Join(os.TempDir(), fmt.Sprintf("gdiff-%d", os.Getuid()))
	}
	if err := os.MkdirAll(baseDir, 0o700); err != nil {
		return "", err
	}
	info, err := os.Lstat(baseDir)
	if err != nil {
		return "", err
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return "", fmt.Errorf("unsafe skills state directory %q", baseDir)
	}
	if err := os.Chmod(baseDir, 0o700); err != nil {
		return "", fmt.Errorf("failed to secure skills state directory %q: %w", baseDir, err)
	}
	if info, err = os.Lstat(baseDir); err != nil || info.Mode()&os.ModeSymlink != 0 || !info.IsDir() || info.Mode().Perm() != 0o700 {
		return "", fmt.Errorf("unsafe skills state directory permissions on %q", baseDir)
	}

	outPath := filepath.Join(baseDir, "skills", canonical, "SKILL.md")
	content, err := Read(canonical)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(outPath), 0o700); err != nil {
		return "", err
	}
	tmp, err := os.CreateTemp(filepath.Dir(outPath), ".skill-*")
	if err != nil {
		return "", err
	}
	tmpName := tmp.Name()
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return "", err
	}
	if _, err := tmp.WriteString(content); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return "", err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return "", err
	}
	if err := os.Rename(tmpName, outPath); err != nil {
		_ = os.Remove(tmpName)
		return "", err
	}
	return outPath, nil
}
