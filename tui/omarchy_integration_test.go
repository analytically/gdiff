//go:build unix

package tui

import (
	"context"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/analytically/gdiff/agent/agents"
	"github.com/analytically/gdiff/core/changeset"
	"github.com/analytically/gdiff/core/theme"
	"github.com/gdamore/tcell/v2"
)

func setupFakeOmarchyState(t *testing.T, name, gen, bgHex, fgHex string) string {
	t.Helper()
	return setupFakeOmarchyStateMode(t, name, "dark", gen, bgHex, fgHex)
}

func setupFakeOmarchyStateMode(t *testing.T, name, mode, gen, bgHex, fgHex string) string {
	t.Helper()
	stateHome := t.TempDir()
	themeDir := filepath.Join(stateHome, "omarchy", "current", "theme")
	if err := os.MkdirAll(themeDir, 0o755); err != nil {
		t.Fatal(err)
	}
	colors := "mode = \"" + mode + "\"\nbackground = \"" + bgHex + "\"\nforeground = \"" + fgHex + "\"\naccent = \"#4493f8\"\n"
	if err := os.WriteFile(filepath.Join(themeDir, "colors.toml"), []byte(colors), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stateHome, "omarchy", "current", "theme.name"), []byte(name+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stateHome, "omarchy", "current", "theme.generation"), []byte(gen+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_STATE_HOME", stateHome)
	return stateHome
}

func TestTracksOmarchyTheme(t *testing.T) {
	for _, tc := range []struct {
		id   string
		want bool
	}{
		{theme.OmarchyThemeID, true},
		{theme.SystemThemeID, true},
		{"Omarchy", true},
		{"SYSTEM", true},
		{" omarchy ", true},
		{" System ", true},
		{"github-dark-default", false},
		{"tokyo-night", false},
		{"", false},
	} {
		if got := tracksOmarchyTheme(tc.id); got != tc.want {
			t.Fatalf("tracksOmarchyTheme(%q) = %v, want %v", tc.id, got, tc.want)
		}
	}
}

func TestApplyThemeStartsAndStopsOmarchyWatch(t *testing.T) {
	setupFakeOmarchyState(t, "tokyo-demo", "42", "#1a1b26", "#c0caf5")
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())

	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatal(err)
	}
	defer sim.Fini()

	runCtx, cancel := context.WithCancel(t.Context())
	defer cancel()

	app := New(changeset.Options{Source: changeset.SourceWorkingTree, Theme: "github-dark-default"})
	app.screen = sim
	app.runCtx = runCtx

	// 1. Selecting "system" must start Omarchy live watch, set generation, and display theme name.
	app.applyTheme(theme.SystemThemeID)
	if app.omarchyCancel == nil {
		t.Fatal("expected applyTheme(system) to start Omarchy watch")
	}
	if app.omarchyGen != "42" {
		t.Fatalf("expected omarchyGen=42, got %q", app.omarchyGen)
	}
	if app.statusMsg != "theme: system (tokyo-demo)" {
		t.Fatalf("expected status 'theme: system (tokyo-demo)', got %q", app.statusMsg)
	}
	if r, g, b := app.theme.BG.RGB(); r != 0x1a || g != 0x1b || b != 0x26 {
		t.Fatalf("expected system theme BG from Omarchy colors.toml (#1a1b26), got #%02x%02x%02x", r, g, b)
	}

	// 2. Switching to a static theme stops the watch cleanly.
	app.applyTheme("github-dark-default")
	if app.omarchyCancel != nil {
		t.Fatal("expected applyTheme(github-dark-default) to stop Omarchy watch")
	}
	if app.statusMsg != "theme: github-dark-default" {
		t.Fatalf("unexpected statusMsg: %q", app.statusMsg)
	}

	// 3. Selecting "omarchy" starts watch again.
	app.applyTheme(theme.OmarchyThemeID)
	if app.omarchyCancel == nil || app.statusMsg != "theme: omarchy (tokyo-demo)" {
		t.Fatalf("expected applyTheme(omarchy) to start watch with name status, cancel=%v status=%q",
			app.omarchyCancel != nil, app.statusMsg)
	}

	// 4. Clean shutdown of watcher goroutine.
	app.stopOmarchyWatch()
	cancel()
	app.wg.Wait()

	// 5. Missing Omarchy state dir with "system" theme must not start a watcher or panic.
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	app.applyTheme(theme.SystemThemeID)
	if app.omarchyCancel != nil {
		t.Fatal("expected no Omarchy watcher when XDG_STATE_HOME has no Omarchy colors.toml")
	}
}

func TestHandleOmarchyThemeChangedEvent(t *testing.T) {
	stateHome := setupFakeOmarchyState(t, "first-theme", "1", "#101018", "#e0e0e8")
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())

	for _, id := range []string{theme.OmarchyThemeID, theme.SystemThemeID} {
		t.Run(id, func(t *testing.T) {
			app := New(changeset.Options{Source: changeset.SourceWorkingTree, Theme: id})
			app.omarchyGen = "1"
			app.theme = theme.Resolve(id)

			// Duplicate generation without force is ignored.
			if changed := app.handleOmarchyThemeChanged(&omarchyThemeChangedEvent{gen: "1", force: false}); changed {
				t.Fatal("expected duplicate generation without force to be ignored")
			}

			// Update Omarchy colors and generation.
			themeDir := filepath.Join(stateHome, "omarchy", "current", "theme")
			if err := os.WriteFile(filepath.Join(themeDir, "colors.toml"), []byte("mode = \"dark\"\nbackground = \"#223344\"\nforeground = \"#eef0f2\"\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(stateHome, "omarchy", "current", "theme.name"), []byte("second-theme\n"), 0o644); err != nil {
				t.Fatal(err)
			}

			// Preview active blocks live reload so dropdown preview isn't clobbered.
			app.themePreviewActive = true
			if changed := app.handleOmarchyThemeChanged(&omarchyThemeChangedEvent{gen: "2", force: true}); changed {
				t.Fatal("expected omarchyThemeChangedEvent ignored while themePreviewActive")
			}
			app.themePreviewActive = false

			// Static theme ignores event.
			app.opts.Theme = "github-dark-default"
			if changed := app.handleOmarchyThemeChanged(&omarchyThemeChangedEvent{gen: "2", force: true}); changed {
				t.Fatal("expected omarchyThemeChangedEvent ignored on static theme")
			}
			app.opts.Theme = id

			// New generation updates theme, omarchyGen, and statusMsg.
			if changed := app.handleOmarchyThemeChanged(&omarchyThemeChangedEvent{gen: "2", force: false}); !changed {
				t.Fatal("expected new generation to apply")
			}
			if app.omarchyGen != "2" {
				t.Fatalf("expected omarchyGen=2, got %q", app.omarchyGen)
			}
			if r, g, b := app.theme.BG.RGB(); r != 0x22 || g != 0x33 || b != 0x44 {
				t.Fatalf("expected updated Omarchy BG #223344, got #%02x%02x%02x", r, g, b)
			}
			wantStatus := "theme: " + id + " (second-theme)"
			if app.statusMsg != wantStatus {
				t.Fatalf("expected statusMsg=%q, got %q", wantStatus, app.statusMsg)
			}

			// Forced reload with same generation still applies.
			if changed := app.handleOmarchyThemeChanged(&omarchyThemeChangedEvent{gen: "2", force: true}); !changed {
				t.Fatal("expected forced reload with same generation to apply")
			}
		})
	}
}

func TestOmarchyWatchPostsGenerationAndSignalEvents(t *testing.T) {
	stateHome := setupFakeOmarchyState(t, "watch-theme", "10", "#111111", "#eeeeee")

	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatal(err)
	}
	defer sim.Fini()

	runCtx, cancel := context.WithCancel(t.Context())
	app := New(changeset.Options{Source: changeset.SourceWorkingTree, Theme: theme.SystemThemeID})
	app.screen = sim
	app.runCtx = runCtx
	app.omarchyGen = "10"
	app.ensureOmarchyWatch()
	if app.omarchyCancel == nil {
		t.Fatal("expected ensureOmarchyWatch to start watcher for system theme")
	}

	// Give signal registration a brief moment before sending SIGUSR2.
	time.Sleep(50 * time.Millisecond)
	if err := syscall.Kill(syscall.Getpid(), syscall.SIGUSR2); err != nil {
		t.Fatalf("SIGUSR2 failed: %v", err)
	}
	evCh := make(chan tcell.Event, 16)
	pollDone := make(chan struct{})
	go func() {
		defer close(pollDone)
		for {
			ev := sim.PollEvent()
			if ev == nil {
				return
			}
			select {
			case evCh <- ev:
			case <-runCtx.Done():
				return
			}
		}
	}()
	waitForEvent := func(wantForce bool, wantGen string) {
		t.Helper()
		deadline := time.After(3 * time.Second)
		for {
			select {
			case <-deadline:
				t.Fatalf("timed out waiting for omarchyThemeChangedEvent (force=%v gen=%q)", wantForce, wantGen)
			case ev := <-evCh:
				if oe, ok := ev.(*omarchyThemeChangedEvent); ok {
					if oe.force == wantForce && oe.gen == wantGen {
						return
					}
				}
			}
		}
	}
	waitForEvent(true, "10")

	// Bump generation and wait for ticker to detect it.
	if err := os.WriteFile(filepath.Join(stateHome, "omarchy", "current", "theme.generation"), []byte("11\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	waitForEvent(false, "11")

	cancel()
	app.wg.Wait()
	sim.Fini()
	<-pollDone
}

func TestDefaultOmarchyAgentAndModel(t *testing.T) {
	resetCache := func() {
		agentHintCacheMu.Lock()
		agentHintCacheAt = time.Time{}
		agentHintCacheName = ""
		agentHintCacheMod = ""
		agentHintCacheMu.Unlock()
	}
	resetCache()
	t.Cleanup(resetCache)

	cfgHome := t.TempDir()
	home := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfgHome)
	t.Setenv("HOME", home)

	// Missing files -> empty hint.
	if n, m := defaultOmarchyAgentAndModel(); n != "" || m != "" {
		t.Fatalf("expected empty hint with missing config, got (%q, %q)", n, m)
	}

	// agy reads model from ~/.gemini/antigravity-cli/settings.json.
	agentFile := filepath.Join(cfgHome, "omarchy", "defaults", "agent")
	if err := os.MkdirAll(filepath.Dir(agentFile), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(agentFile, []byte("agy\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	agySettings := filepath.Join(home, ".gemini", "antigravity-cli", "settings.json")
	if err := os.MkdirAll(filepath.Dir(agySettings), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(agySettings, []byte(`{"model":"Gemini Test"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	resetCache()
	if n, m := defaultOmarchyAgentAndModel(); n != "agy" || m != "Gemini Test" {
		t.Fatalf("expected (agy, Gemini Test), got (%q, %q)", n, m)
	}

	// Non-agy agent returns name without reading agy settings.
	if err := os.WriteFile(agentFile, []byte("claude\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	resetCache()
	if n, m := defaultOmarchyAgentAndModel(); n != "claude" || m != "" {
		t.Fatalf("expected (claude, ''), got (%q, %q)", n, m)
	}
}

func TestCancelThemePreviewSyncsOmarchyGen(t *testing.T) {
	stateHome := setupFakeOmarchyState(t, "base", "1", "#101018", "#e0e0e8")
	app := New(changeset.Options{Source: changeset.SourceWorkingTree, Theme: theme.SystemThemeID})
	app.omarchyGen = "1"
	app.beginThemePreview()
	app.previewTheme("github-light-default")

	// Generation advances while user is previewing another theme.
	if err := os.WriteFile(filepath.Join(stateHome, "omarchy", "current", "theme.generation"), []byte("99\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	app.cancelThemePreview()
	if app.omarchyGen != "99" {
		t.Fatalf("expected cancelThemePreview to sync omarchyGen=99, got %q", app.omarchyGen)
	}
}

func TestFormatAgentSendStatusChecksProviderNotSubstring(t *testing.T) {
	resetCache := func() {
		agentHintCacheMu.Lock()
		agentHintCacheAt = time.Time{}
		agentHintCacheName = ""
		agentHintCacheMod = ""
		agentHintCacheMu.Unlock()
	}
	resetCache()
	t.Cleanup(resetCache)

	cfgHome := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfgHome)
	agentFile := filepath.Join(cfgHome, "omarchy", "defaults", "agent")
	if err := os.MkdirAll(filepath.Dir(agentFile), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(agentFile, []byte("codex\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Non-Omarchy session whose message mentions "omarchy" must NOT be rewritten.
	claudeMsg := "sent to claude session omarchy-dotfiles"
	if got := formatAgentSendStatus(agents.Session{Provider: agents.ProviderClaude}, claudeMsg); got != claudeMsg {
		t.Fatalf("expected non-Omarchy status unchanged, got %q", got)
	}
	// Omarchy provider rewrites to default agent name.
	if got := formatAgentSendStatus(agents.Session{Provider: agents.ProviderOmarchy}, "sent to omarchy"); got != "sent to codex" {
		t.Fatalf("expected Omarchy status rewritten to 'sent to codex', got %q", got)
	}
}

func TestDispatchRoutesOmarchyAGYToACPInsteadOfArgv(t *testing.T) {
	cfgHome := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfgHome)
	agentDir := filepath.Join(cfgHome, "omarchy", "defaults")
	if err := os.MkdirAll(agentDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(agentDir, "agent"), []byte("agy\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Reset cached defaultOmarchyAgentAndModel value.
	agentHintCacheMu.Lock()
	agentHintCacheAt = time.Time{}
	agentHintCacheMu.Unlock()
	t.Cleanup(func() {
		agentHintCacheMu.Lock()
		agentHintCacheAt = time.Time{}
		agentHintCacheMu.Unlock()
	})

	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatal(err)
	}
	defer sim.Fini()
	app := New(changeset.Options{Mode: changeset.ModeUnified, Theme: "github-dark-default", RepoDir: t.TempDir()})
	app.screen = sim
	app.runCtx = t.Context()
	app.acpCommand = os.Args[0]
	app.acpArgs = []string{"-test.run=^TestHelperTUIACPServer$"}
	app.acpDisableFallback = true
	t.Setenv("GDIFF_TEST_TUI_ACP", "1")
	defer app.closeACP()

	// Even when the selected session is ProviderOmarchy, default=agy redirects straight to ACP.
	app.agentSessions = []agents.Session{{Provider: agents.ProviderOmarchy, ID: "default", SameRepo: true}}
	app.agentCursor = 0
	app.agentKind = sendKindMessage
	app.agentMessage = "review this huge diff"
	app.dispatchToSelectedAgent(t.Context())
	if !app.agentRespOpen || !app.agentRespLoading || app.agentRespCtx.target.Provider != agents.ProviderAGY {
		t.Fatalf("expected ProviderOmarchy with default=agy redirected to ProviderAGY/ACP, open=%v loading=%v prov=%q",
			app.agentRespOpen, app.agentRespLoading, app.agentRespCtx.target.Provider)
	}
	app.cancelAgentResponse()
	app.wg.Wait()
}

func TestDetectTermLightBGPrefersOmarchyOverStaleCOLORFGBG(t *testing.T) {
	// Light Omarchy overrides stale dark COLORFGBG.
	setupFakeOmarchyStateMode(t, "light-demo", "light", "1", "#fdf6e3", "#2b3339")
	t.Setenv("COLORFGBG", "15;0")
	if !detectTermLightBG() {
		t.Fatal("expected detectTermLightBG()=true for light Omarchy despite stale dark COLORFGBG")
	}

	// Dark Omarchy overrides stale light COLORFGBG.
	setupFakeOmarchyState(t, "dark-demo", "2", "#1a1b26", "#c0caf5")
	t.Setenv("COLORFGBG", "0;15")
	if detectTermLightBG() {
		t.Fatal("expected detectTermLightBG()=false for dark Omarchy despite stale light COLORFGBG")
	}

	// Without Omarchy, falls back to COLORFGBG and then false (dark).
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("COLORFGBG", "0;15")
	if !detectTermLightBG() {
		t.Fatal("expected detectTermLightBG()=true from COLORFGBG when Omarchy absent")
	}
	t.Setenv("COLORFGBG", "")
	if detectTermLightBG() {
		t.Fatal("expected detectTermLightBG()=false default when Omarchy and COLORFGBG absent")
	}
}

func TestAllowTransparencyForOmarchyAndLivePolaritySwitch(t *testing.T) {
	stateHome := setupFakeOmarchyState(t, "dark-demo", "1", "#1a1b26", "#c0caf5")
	app := New(changeset.Options{
		Source:        changeset.SourceWorkingTree,
		Theme:         theme.SystemThemeID,
		TransparentBG: true,
	})
	app.omarchyGen = "1"
	app.termCaps.LightBG = false

	// Switch Omarchy live to a light theme while app.termCaps.LightBG is still stale false.
	themeDir := filepath.Join(stateHome, "omarchy", "current", "theme")
	if err := os.WriteFile(filepath.Join(themeDir, "colors.toml"), []byte("mode = \"light\"\nbackground = \"#fdf6e3\"\nforeground = \"#2b3339\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !app.handleOmarchyThemeChanged(&omarchyThemeChangedEvent{gen: "2"}) {
		t.Fatal("expected Omarchy polarity switch event applied")
	}
	if !app.theme.Light || !app.termCaps.LightBG {
		t.Fatalf("expected theme.Light=true and termCaps.LightBG=true after live switch, got theme=%v term=%v", app.theme.Light, app.termCaps.LightBG)
	}
	if app.surface(app.theme.BG) != tcell.ColorDefault {
		t.Fatalf("expected transparency preserved on live Omarchy light theme, got %v", app.surface(app.theme.BG))
	}

	// Even if termCaps.LightBG were stale/opposite, Omarchy-tracked theme stays transparent.
	app.termCaps.LightBG = false
	if !app.allowTransparency() {
		t.Fatal("expected allowTransparency()=true when tracksOmarchyTheme && HasOmarchy()")
	}

	// Static theme on mismatched terminal polarity still stays opaque.
	app.opts.Theme = "everforest-light"
	app.theme = resolveTheme("everforest-light")
	app.termCaps.LightBG = false
	if app.allowTransparency() {
		t.Fatal("expected allowTransparency()=false for static light theme on dark terminal")
	}
}
