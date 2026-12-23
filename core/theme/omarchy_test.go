package theme

import (
	"os"
	"path/filepath"
	"testing"
)

func TestThemeFromOmarchyColorsDarkAndLight(t *testing.T) {
	darkTOML := []byte(`
# sample comment
mode = "dark"
accent = "#f38d70"
selection = "#403e41"
muted = "#72696a"
background = "#2c2525"
dark_background = "#211b1b"
darker_background = "#181414"
lighter_background = "#3d2f2a"
foreground = "#e6d9db"
dark_foreground = "#72696a"
light_foreground = "#c3b7b8"
bright_foreground = "#e6d9db"
red = "#fd6883"
yellow = "#f9cc6c"
green = "#adda78"
cyan = "#85dacc"
blue = "#f38d70"
magenta = "#a8a9eb"
`)
	th, ok := ThemeFromOmarchyColors(darkTOML)
	if !ok {
		t.Fatal("expected dark omarchy colors to parse")
	}
	if th.Name != OmarchyThemeID || th.Light || th.ChromaStyle != "github-dark" {
		t.Fatalf("unexpected dark metadata: name=%q light=%v chroma=%q", th.Name, th.Light, th.ChromaStyle)
	}
	if r, g, b := th.BG.RGB(); r != 0x2c || g != 0x25 || b != 0x25 {
		t.Fatalf("unexpected BG RGB: %x %x %x", r, g, b)
	}
	if th.AddGutterBG == 0 || th.DelGutterBG == 0 {
		t.Fatal("expected derived gutter colors to be populated")
	}

	lightTOML := []byte(`
mode = "light"
background = "#FFFCF0"
foreground = "#100F0F"
accent = "#205EA6"
green = "#879A39"
red = "#D14D41"
`)
	lth, ok := ThemeFromOmarchyColors(lightTOML)
	if !ok || !lth.Light || lth.ChromaStyle != "github" {
		t.Fatalf("unexpected light theme: ok=%v light=%v chroma=%q", ok, lth.Light, lth.ChromaStyle)
	}
	if cr := contrastRatio(lth.SearchFG, lth.SearchBG); cr < 4.5 {
		t.Fatalf("light omarchy SearchFG/SearchBG contrast %.2f < 4.5", cr)
	}

	// Inline comments after hex colors, single-quoted TOML strings, and Everforest-light separation.
	inlineTOML := []byte(`
mode = 'light' # active mode
background = "#fdf6e3" # warm cream
foreground = '#5c6a72' # dim slate
red = "#f1706f" # soft coral
green = "#8da101"
yellow = "#dfa000"
`)
	ef, ok := ThemeFromOmarchyColors(inlineTOML)
	if !ok {
		t.Fatal("expected inline-comment and single-quoted Omarchy TOML to parse")
	}
	if sep := colorDistance(ef.DelBG, ef.DelStrongBG); sep < 25 {
		t.Fatalf("expected Omarchy Everforest-light DelBG/DelStrongBG separation >= 25, got %.1f", sep)
	}
	if cr := contrastRatio(ef.SearchFG, ef.SearchBG); cr < 4.5 {
		t.Fatalf("expected Omarchy Everforest-light SearchFG/SearchBG contrast >= 4.5, got %.2f", cr)
	}

	// Missing foreground returns ok=false cleanly.
	if _, ok := ThemeFromOmarchyColors([]byte(`background = "#000000"`)); ok {
		t.Fatal("expected incomplete colors.toml to return ok=false")
	}

	// Low-contrast Omarchy muted/dark_foreground tokens (e.g. matte-black 1.48:1) and
	// olive-green light themes (e.g. flexoki-light) must meet dim readability and green hue.
	lowDimTOML := []byte(`
mode = "dark"
background = "#121212"
foreground = "#bebebe"
muted = "#333333"
dark_foreground = "#333333"
green = "#879a39"
red = "#d14d41"
`)
	ld, ok := ThemeFromOmarchyColors(lowDimTOML)
	if !ok {
		t.Fatal("expected lowDimTOML to parse")
	}
	if cr := contrastRatio(ld.Muted, ld.BG); cr < 3.0 {
		t.Fatalf("Omarchy Muted contrast %.2f < 3.0", cr)
	}
	if cr := contrastRatio(ld.LineNumFG, ld.BG); cr < 3.0 {
		t.Fatalf("Omarchy LineNumFG contrast %.2f < 3.0", cr)
	}
	ar, ag, _ := lth.AddBG.RGB()
	if ag <= ar {
		t.Fatalf("expected flexoki-light AddBG green channel (%d) > red channel (%d), got beige/yellow", ag, ar)
	}
}

func TestLoadOmarchyFromDir(t *testing.T) {
	dir := t.TempDir()
	themeDir := filepath.Join(dir, "current", "theme")
	if err := os.MkdirAll(themeDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(themeDir, "colors.toml"), []byte("mode = \"dark\"\nbackground = \"#112233\"\nforeground = \"#ddeeff\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !hasOmarchyAt(dir) {
		t.Fatal("expected hasOmarchyAt=true")
	}
	th, ok := LoadOmarchyFrom(dir)
	if !ok || th.Name != OmarchyThemeID {
		t.Fatalf("expected LoadOmarchyFrom to succeed, ok=%v name=%q", ok, th.Name)
	}
}

func TestResolveOmarchyAlias(t *testing.T) {
	if HasOmarchy() {
		th := Resolve(OmarchyThemeID)
		if th.Name != OmarchyThemeID {
			t.Fatalf("expected Resolve(omarchy) to return omarchy theme, got %q", th.Name)
		}
		found := false
		for _, id := range IDs() {
			if id == OmarchyThemeID {
				found = true
				break
			}
		}
		if !found {
			t.Fatal("expected IDs() to include 'omarchy' when Omarchy is present")
		}
	}
}

func TestOmarchyGenerationNameAndLuminanceFallback(t *testing.T) {
	stateHome := t.TempDir()
	themeDir := filepath.Join(stateHome, "omarchy", "current", "theme")
	if err := os.MkdirAll(themeDir, 0o755); err != nil {
		t.Fatal(err)
	}
	colorsPath := filepath.Join(themeDir, "colors.toml")
	if err := os.WriteFile(colorsPath, []byte("background = \"#f5f5f0\"\nforeground = \"#202020\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_STATE_HOME", stateHome)

	// Missing theme.generation falls back to colors.toml mtime stamp.
	if gen := OmarchyGeneration(); gen == "" {
		t.Fatal("expected non-empty OmarchyGeneration mtime fallback")
	}
	// Explicit theme.generation takes precedence.
	genPath := filepath.Join(stateHome, "omarchy", "current", "theme.generation")
	if err := os.WriteFile(genPath, []byte("  gen-77 \n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if gen := OmarchyGeneration(); gen != "gen-77" {
		t.Fatalf("OmarchyGeneration() = %q, want 'gen-77'", gen)
	}
	// Theme name trims whitespace.
	if err := os.WriteFile(filepath.Join(stateHome, "omarchy", "current", "theme.name"), []byte("  nord \n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if name := OmarchyThemeName(); name != "nord" {
		t.Fatalf("OmarchyThemeName() = %q, want 'nord'", name)
	}
	// Missing mode infers light polarity from background luminance.
	th, ok := LoadOmarchy()
	if !ok || !th.Light {
		t.Fatalf("expected inferred light theme from #f5f5f0 BG, ok=%v light=%v", ok, th.Light)
	}
	// Malformed hex colors fail cleanly.
	if _, ok := ThemeFromOmarchyColors([]byte("background = \"#zzz\"\nforeground = \"#fff\"\n")); ok {
		t.Fatal("expected malformed hex colors to return ok=false")
	}
	// LoadOmarchy with empty state dir returns false.
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	if _, ok := LoadOmarchy(); ok {
		t.Fatal("expected LoadOmarchy=false when colors.toml missing")
	}
	if name := OmarchyThemeName(); name != "" {
		t.Fatalf("expected empty theme name when missing, got %q", name)
	}
	if gen := OmarchyGeneration(); gen != "" {
		t.Fatalf("expected empty generation when missing, got %q", gen)
	}
}
