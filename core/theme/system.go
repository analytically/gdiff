package theme

import (
	"os/exec"
	"runtime"
	"strings"
)

// SystemThemeID is the virtual theme ID that follows the host system theme
// (Omarchy live colors on Linux when available, macOS appearance on darwin).
const SystemThemeID = "system"

// SystemThemeInfo describes the currently active host system theme.
type SystemThemeInfo struct {
	Provider   string
	Name       string
	Generation string
	Light      bool
	Theme      Theme
}

// ParseMacOSAppearance reports whether `defaults read -g AppleInterfaceStyle`
// indicates light mode. macOS deletes AppleInterfaceStyle when in light mode,
// so a missing key (non-nil err) or empty output maps to light=true.
func ParseMacOSAppearance(out string, err error) bool {
	if err != nil {
		return true
	}
	return !strings.EqualFold(strings.TrimSpace(out), "dark")
}

// LoadSystem resolves the host system theme across supported platforms:
//  1. Omarchy live palette (when colors.toml exists under OmarchyStateDir).
//  2. macOS light/dark appearance (via `defaults read -g AppleInterfaceStyle`).
func LoadSystem() (SystemThemeInfo, bool) {
	if th, ok := LoadOmarchy(); ok {
		return SystemThemeInfo{
			Provider:   "omarchy",
			Name:       OmarchyThemeName(),
			Generation: OmarchyGeneration(),
			Light:      th.Light,
			Theme:      th,
		}, true
	}
	if runtime.GOOS == "darwin" {
		out, err := exec.Command("defaults", "read", "-g", "AppleInterfaceStyle").Output()
		light := ParseMacOSAppearance(string(out), err)
		if light {
			return SystemThemeInfo{
				Provider:   "macos",
				Name:       "light",
				Generation: "light",
				Light:      true,
				Theme:      Resolve("github-light-default"),
			}, true
		}
		return SystemThemeInfo{
			Provider:   "macos",
			Name:       "dark",
			Generation: "dark",
			Light:      false,
			Theme:      Resolve("github-dark-default"),
		}, true
	}
	return SystemThemeInfo{}, false
}
