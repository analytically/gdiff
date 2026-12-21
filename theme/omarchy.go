package theme

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/gdamore/tcell/v2"
)

// OmarchyThemeID is the virtual theme ID that tracks Omarchy's live active theme.
const OmarchyThemeID = "omarchy"

// OmarchyStateDir returns $XDG_STATE_HOME/omarchy (or ~/.local/state/omarchy).
func OmarchyStateDir() string {
	if d := os.Getenv("XDG_STATE_HOME"); d != "" {
		return filepath.Join(d, "omarchy")
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ""
	}
	return filepath.Join(home, ".local", "state", "omarchy")
}

// HasOmarchy reports whether Omarchy's live theme colors.toml is present.
func HasOmarchy() bool {
	return hasOmarchyAt(OmarchyStateDir())
}

func hasOmarchyAt(stateDir string) bool {
	if stateDir == "" {
		return false
	}
	p := filepath.Join(stateDir, "current", "theme", "colors.toml")
	info, err := os.Stat(p)
	return err == nil && !info.IsDir()
}

// OmarchyThemeName returns the active Omarchy theme slug (e.g. "ristretto"), or "".
func OmarchyThemeName() string {
	dir := OmarchyStateDir()
	if dir == "" {
		return ""
	}
	return readTrimmedFile(filepath.Join(dir, "current", "theme.name"))
}

// OmarchyGeneration returns Omarchy's current theme generation stamp, or "".
func OmarchyGeneration() string {
	dir := OmarchyStateDir()
	if dir == "" {
		return ""
	}
	if gen := readTrimmedFile(filepath.Join(dir, "current", "theme.generation")); gen != "" {
		return gen
	}
	if info, err := os.Stat(filepath.Join(dir, "current", "theme", "colors.toml")); err == nil {
		return strconv.FormatInt(info.ModTime().UnixNano(), 10)
	}
	return ""
}

func readTrimmedFile(path string) string {
	if path == "" || filepath.Dir(path) == "." {
		return ""
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

// LoadOmarchy loads the currently active Omarchy theme from ~/.local/state/omarchy.
func LoadOmarchy() (Theme, bool) {
	return LoadOmarchyFrom(OmarchyStateDir())
}

// LoadOmarchyFrom loads an Omarchy theme from an explicit state directory.
func LoadOmarchyFrom(stateDir string) (Theme, bool) {
	if stateDir == "" {
		return Theme{}, false
	}
	data, err := os.ReadFile(filepath.Join(stateDir, "current", "theme", "colors.toml"))
	if err != nil {
		return Theme{}, false
	}
	return ThemeFromOmarchyColors(data)
}

// ThemeFromOmarchyColors parses Omarchy's flat colors.toml palette into a Theme.
func ThemeFromOmarchyColors(data []byte) (Theme, bool) {
	kv := parseOmarchyTOML(data)
	bg, okBG := parseHexColor(kv["background"])
	fg, okFG := parseHexColor(kv["foreground"])
	if !okBG || !okFG {
		return Theme{}, false
	}

	light := strings.EqualFold(kv["mode"], "light")
	if kv["mode"] == "" {
		light = relativeLuminance(bg) > 0.45
	}
	if light && contrastRatio(fg, bg) < 6.2 {
		fg = tcell.NewHexColor(0x2b3339)
	}
	colorOr := func(key string, fallback tcell.Color) tcell.Color {
		if c, ok := parseHexColor(kv[key]); ok {
			return c
		}
		return fallback
	}

	fg = readableForeground(fg, bg)
	darkBG := colorOr("dark_background", blendColor(bg, fg, 6))
	darkerBG := colorOr("darker_background", darkBG)
	lightBG := colorOr("lighter_background", blendColor(bg, fg, 10))
	sel := colorOr("selection", blendColor(bg, fg, 22))
	muted := readableDimForeground(colorOr("muted", blendColor(fg, bg, 45)), bg)
	darkFG := readableDimForeground(colorOr("dark_foreground", muted), bg)
	lightFG := readableDimForeground(colorOr("light_foreground", blendColor(fg, bg, 20)), darkBG)
	brightFG := readableForeground(colorOr("bright_foreground", fg), bg)

	red := readableDiffSign(colorOr("red", tcell.NewHexColor(0xf85149)), bg)
	green := readableDiffSign(colorOr("green", tcell.NewHexColor(0x3fb950)), bg)
	yellow := readableDiffSign(colorOr("yellow", tcell.NewHexColor(0xd29922)), bg)
	blue := readableDiffSign(colorOr("blue", tcell.NewHexColor(0x58a6ff)), bg)
	cyan := readableDiffSign(colorOr("cyan", blue), bg)
	magenta := readableDiffSign(colorOr("magenta", tcell.NewHexColor(0xbc8cff)), bg)
	accent := readableDiffSign(colorOr("accent", blue), bg)

	addTint := green
	if isYellowishOlive(addTint) {
		if light {
			addTint = blendColor(addTint, tcell.NewHexColor(0x16a34a), 80)
		} else {
			addTint = blendColor(addTint, tcell.NewHexColor(0x3fb950), 50)
		}
	}

	addPct := int32(16)
	addStrongPct := int32(34)
	delPct := int32(16)
	delStrongPct := int32(34)
	if light {
		addPct = 14
		addStrongPct = 28
		delPct = 14
		delStrongPct = 28
	}

	chromaStyle := "github-dark"
	if light {
		chromaStyle = "github"
	}

	th := Theme{
		Name:        OmarchyThemeID,
		ChromaStyle: chromaStyle,
		Light:       light,

		BG:          bg,
		FG:          fg,
		Muted:       muted,
		Border:      blendColor(bg, sel, 65),
		HeaderBG:    darkBG,
		HeaderFG:    brightFG,
		SidebarBG:   darkerBG,
		SidebarSel:  sel,
		SidebarAct:  lightBG,
		FileBarBG:   darkBG,
		FileBarFG:   accent,
		HunkBG:      blendColor(bg, blue, 14),
		HunkFG:      cyan,
		LineNumFG:   darkFG,
		AddBG:       blendColor(bg, addTint, addPct),
		AddStrongBG: blendColor(bg, addTint, addStrongPct),
		AddFG:       green,
		DelBG:       blendColor(bg, red, delPct),
		DelStrongBG: blendColor(bg, red, delStrongPct),
		DelFG:       red,
		ModFG:       yellow,
		RenFG:       magenta,
		Accent:      accent,
		CursorBG:    lightBG,
		SearchBG:    yellow,
		SearchFG:    bg,
		InfoBG:      blendColor(bg, blue, 15),
		InfoFG:      blue,
		WarnBG:      blendColor(bg, yellow, 15),
		WarnFG:      yellow,
		ErrBG:       blendColor(bg, red, 15),
		ErrFG:       red,
		FooterBG:    darkBG,
		FooterFG:    lightFG,
	}
	return fillDerivedColors(th), true
}

func stripTOMLComment(line string) string {
	var quote byte
	for i := 0; i < len(line); i++ {
		c := line[i]
		if quote != 0 {
			if c == '\\' && quote == '"' && i+1 < len(line) {
				i++
				continue
			}
			if c == quote {
				quote = 0
			}
			continue
		}
		if c == '"' || c == '\'' {
			quote = c
			continue
		}
		if c == '#' {
			return strings.TrimSpace(line[:i])
		}
	}
	return line
}

func parseOmarchyTOML(data []byte) map[string]string {
	out := make(map[string]string, 24)
	for _, raw := range strings.Split(string(data), "\n") {
		line := strings.TrimSpace(stripTOMLComment(raw))
		if line == "" {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		k = strings.TrimSpace(k)
		v = strings.TrimSpace(v)
		if len(v) >= 2 && ((v[0] == '"' && v[len(v)-1] == '"') || (v[0] == '\'' && v[len(v)-1] == '\'')) {
			v = v[1 : len(v)-1]
		}
		if k != "" && v != "" {
			out[k] = v
		}
	}
	return out
}

func parseHexColor(s string) (tcell.Color, bool) {
	s = strings.TrimSpace(strings.TrimPrefix(s, "#"))
	if len(s) != 6 {
		return 0, false
	}
	val, err := strconv.ParseUint(s, 16, 32)
	if err != nil {
		return 0, false
	}
	return tcell.NewHexColor(int32(val)), true
}
