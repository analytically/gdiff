package diag

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDiagNoOpWhenDisabled(t *testing.T) {
	s, err := Start(Options{})
	if err != nil || s != nil {
		t.Fatalf("expected nil session when disabled, got s=%v err=%v", s, err)
	}
	Log("noop_event", map[string]any{"k": "v"})
}

func TestDiagPprofMetricsLogAndProfiles(t *testing.T) {
	ResetCounters()
	dir := t.TempDir()
	t.Setenv("XDG_STATE_HOME", dir)
	logPath := filepath.Join(dir, "debug.log")
	cpuPath := filepath.Join(dir, "cpu.pprof")
	tracePath := filepath.Join(dir, "trace.out")

	s, err := Start(Options{
		PprofAddr:  ":0",
		LogPath:    logPath,
		CPUProfile: cpuPath,
		TracePath:  tracePath,
	})
	if err != nil {
		t.Fatalf("Start diag: %v", err)
	}
	defer func() { _ = s.Close() }()

	if !strings.HasPrefix(s.PprofURL, "http://127.0.0.1:") {
		t.Fatalf("unexpected PprofURL: %q", s.PprofURL)
	}
	RecordRender(5 * time.Millisecond)
	RecordRender(20 * time.Millisecond)
	RecordPatchLoaded()
	RecordACPTurn()
	RecordACPChunk()
	RecordACPToolCall()
	RecordACPPermPrompt()
	RecordKeyEvent()
	RecordMouseEvent()
	Log("custom_event", map[string]any{"foo": "bar"})

	resp, err := http.Get(s.PprofURL + "/debug/gdiff/metrics")
	if err != nil {
		t.Fatalf("GET metrics: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("metrics status=%d", resp.StatusCode)
	}
	var m Metrics
	if err := json.NewDecoder(resp.Body).Decode(&m); err != nil {
		t.Fatalf("decode metrics: %v", err)
	}
	if m.Renders != 2 || m.PatchesLoaded != 1 || m.ACPTurns != 1 || m.ACPChunks != 1 || m.ACPToolCalls != 1 || m.ACPPermPrompts != 1 || m.KeyEvents != 1 || m.MouseEvents != 1 {
		t.Fatalf("unexpected metrics snapshot: %+v", m)
	}

	presp, err := http.Get(s.PprofURL + "/debug/pprof/")
	if err != nil || presp.StatusCode != http.StatusOK {
		t.Fatalf("GET pprof index: err=%v resp=%v", err, presp)
	}
	_ = presp.Body.Close()

	if err := s.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	logData, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatalf("read debug log: %v", err)
	}
	if !strings.Contains(string(logData), "custom_event") || !strings.Contains(string(logData), "slow_render") {
		t.Fatalf("expected custom_event and slow_render in debug log, got:\n%s", string(logData))
	}
	for _, p := range []string{cpuPath, tracePath} {
		fi, err := os.Stat(p)
		if err != nil || fi.Size() == 0 {
			t.Fatalf("expected non-empty profile/trace at %s: fi=%v err=%v", p, fi, err)
		}
	}
}
