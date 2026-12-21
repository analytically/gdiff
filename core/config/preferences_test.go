package config

import (
	"path/filepath"
	"testing"
)

func TestPreferencesRoundTrip(t *testing.T) {
	p := filepath.Join(t.TempDir(), "gdiff", "preferences.json")
	hm := true
	hg := true
	cm := true
	wr := false
	in := Preferences{
		Mode:          "smart",
		Theme:         "tokyo-night",
		CursorLine:    "number",
		CommitsMode:   &cm,
		HideMermaid:   &hm,
		HideGoImports: &hg,
		Wrap:          &wr,
	}
	if err := SavePreferencesTo(p, in); err != nil {
		t.Fatal(err)
	}
	got := LoadPreferencesFrom(p)
	if got.Mode != "smart" || got.Theme != "tokyo-night" || got.CursorLine != "number" {
		t.Fatalf("unexpected string prefs: %+v", got)
	}
	if got.CommitsMode == nil || !*got.CommitsMode || got.HideMermaid == nil || !*got.HideMermaid || got.HideGoImports == nil || !*got.HideGoImports || got.Wrap == nil || *got.Wrap {
		t.Fatalf("unexpected bool prefs: %+v", got)
	}
	// Missing file returns zero Preferences without error.
	empty := LoadPreferencesFrom(filepath.Join(t.TempDir(), "missing.json"))
	if empty.Mode != "" || empty.HideMermaid != nil {
		t.Fatalf("expected empty prefs for missing file, got %+v", empty)
	}
}
