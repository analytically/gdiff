package completion

import (
	"strings"
	"testing"
)

func TestRenderCompletions(t *testing.T) {
	bash, err := Render("bash")
	if err != nil || !strings.Contains(bash, "_gdiff_complete") {
		t.Fatalf("bash failed: %v", err)
	}
	zsh, err := Render("zsh")
	if err != nil || !strings.Contains(zsh, "#compdef gdiff") {
		t.Fatalf("zsh failed: %v", err)
	}
	if strings.Contains(bash, "--extension ") || !strings.Contains(bash, "--commits") || !strings.Contains(zsh, "--commits") || !strings.Contains(zsh, "smart") {
		t.Error("wrong runtime options in completion")
	}
	if _, err := Render("fish"); err == nil {
		t.Fatal("expected unsupported shell error")
	}
	if !strings.Contains(bash, "-o bashdefault -o default") || !strings.Contains(bash, "--render-markdown") {
		t.Fatalf("bash completion missing default file fallback or --render-markdown")
	}
	for _, want := range []string{"review-pack)", "reviews)", "structural)", "send)", "resume)", "_files"} {
		if !strings.Contains(zsh, want) {
			t.Fatalf("zsh completion missing %q", want)
		}
	}
}
