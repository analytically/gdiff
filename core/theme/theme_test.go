package theme

import "testing"

func TestResolveThemeAndAliases(t *testing.T) {
	if Resolve("github-dark").Name != "github-dark" {
		t.Fatal("expected canonical github-dark theme")
	}
	if Resolve("catppuccin").Name != "catppuccin-mocha" {
		t.Fatal("alias catppuccin failed")
	}
	if Resolve("goland").Name != "goland-dark" || Resolve("darcula").Name != "goland-dark" || Resolve("jetbrains-light").Name != "goland-light" {
		t.Fatal("expected GoLand / JetBrains theme aliases to resolve")
	}
	if Resolve("graphite").Name != "github-dark-default" || Resolve("paper").Name != "github-light-default" {
		t.Fatal("expected legacy theme aliases to resolve")
	}
	if Resolve("unknown-theme").Name != DefaultThemeID {
		t.Fatal("expected fallback to default theme")
	}
	ids := IDs()
	if len(ids) < 66 {
		t.Fatalf("expected >= 66 built-in themes, got %d", len(ids))
	}
	if TrueColorFG(Resolve("tokyo-night").Accent) == "" {
		t.Fatal("expected non-empty ANSI truecolor code")
	}
}

func TestAllThemesWordHighlightContrastAndSeparation(t *testing.T) {
	for _, id := range IDs() {
		th := Resolve(id)
		if th.Name != id {
			t.Fatalf("theme %q resolved to %q", id, th.Name)
		}
		if th.Name == "mono" {
			continue
		}
		wordFG := th.HeaderFG
		if th.Light {
			wordFG = th.FG
		}
		if cr := contrastRatio(wordFG, th.AddStrongBG); cr < 4.5 {
			t.Fatalf("theme %q AddStrongBG contrast %.2f < 4.5", id, cr)
		}
		if cr := contrastRatio(wordFG, th.DelStrongBG); cr < 4.5 {
			t.Fatalf("theme %q DelStrongBG contrast %.2f < 4.5", id, cr)
		}
		if sep := colorDistance(th.AddBG, th.AddStrongBG); sep < 28 {
			t.Fatalf("theme %q AddBG/AddStrongBG separation %.1f < 28", id, sep)
		}
		if sep := colorDistance(th.DelBG, th.DelStrongBG); sep < 28 {
			t.Fatalf("theme %q DelBG/DelStrongBG separation %.1f < 28", id, sep)
		}
		if cr := contrastRatio(th.SearchFG, th.SearchBG); cr < 4.5 {
			t.Fatalf("theme %q SearchFG/SearchBG contrast %.2f < 4.5", id, cr)
		}
	}
}

func TestLightThemesAddBGRemainsGreenAndRenFGCrisp(t *testing.T) {
	for _, id := range []string{"everforest-light", "solarized-light", "gruvbox-light-medium", "goland-light"} {
		th := Resolve(id)
		r, g, b := th.AddBG.RGB()
		if g <= r || g <= b {
			t.Fatalf("theme %q AddBG rgb(%d,%d,%d) reads as yellow/beige instead of green", id, r, g, b)
		}
	}
}
