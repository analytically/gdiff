package tui

import (
	"strings"
	"testing"

	"github.com/analytically/gdiff/core/changeset"
	"github.com/gdamore/tcell/v2"
)

func TestSysStatsParsers(t *testing.T) {
	stat1 := "cpu  100 0 50 800 50 0 0 0 0 0\ncpu0 50 0 25 400 25 0 0 0 0 0\n"
	idle1, tot1, ok := parseProcStat(stat1)
	if !ok || idle1 != 850 || tot1 != 1000 {
		t.Fatalf("unexpected parseProcStat 1: idle=%d tot=%d ok=%v", idle1, tot1, ok)
	}
	stat2 := "cpu  150 0 100 850 50 0 0 0 0 0\n"
	idle2, tot2, ok := parseProcStat(stat2)
	if !ok || idle2 != 900 || tot2 != 1150 {
		t.Fatalf("unexpected parseProcStat 2: idle=%d tot=%d ok=%v", idle2, tot2, ok)
	}
	cpuPct, ok := computeCPUPercent(idle1, tot1, idle2, tot2)
	if !ok || cpuPct != 67 {
		t.Fatalf("expected CPU=67%%, got %d%% (ok=%v)", cpuPct, ok)
	}

	meminfo := "MemTotal:       16000000 kB\nMemFree:         2000000 kB\nMemAvailable:    8000000 kB\n"
	memPct, ok := parseProcMeminfo(meminfo)
	if !ok || memPct != 50 {
		t.Fatalf("expected MEM=50%%, got %d%% (ok=%v)", memPct, ok)
	}

	gpuPct, ok := parseNvidiaSMI("7\n")
	if !ok || gpuPct != 7 {
		t.Fatalf("expected GPU=7%%, got %d%% (ok=%v)", gpuPct, ok)
	}
	gpuPct2, ok := parseNvidiaSMI("84, 2048, 12288\n")
	if !ok || gpuPct2 != 84 {
		t.Fatalf("expected GPU=84%%, got %d%% (ok=%v)", gpuPct2, ok)
	}
	if _, ok := parseNvidiaSMI("N/A"); ok {
		t.Fatalf("expected invalid nvidia-smi output to fail")
	}
}

func TestSysStatsRenderBottomRightAligned(t *testing.T) {
	app := New(changeset.Options{
		Source:      changeset.SourceWorkingTree,
		Mode:        changeset.ModeUnified,
		ShowSidebar: true,
		Theme:       "github-dark-default",
	})
	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatal(err)
	}
	defer sim.Fini()
	sim.SetSize(130, 28)
	app.screen = sim
	app.width, app.height = 130, 28
	app.sysStats = sysStats{
		hasCPU:  true,
		cpuPct:  12,
		hasMem:  true,
		memPct:  48,
		hasDisk: true,
		diskPct: 63,
		hasGPU:  true,
		gpuPct:  7,
	}

	app.render()
	screenText := readSimScreen(sim, 130, 28)
	lines := strings.Split(strings.TrimSuffix(screenText, "\n"), "\n")
	promptLine := lines[len(lines)-3]
	footerLine := lines[len(lines)-1]

	for _, lbl := range []string{"CPU ", "GPU ", "MEM ", "DSK ", "NET "} {
		if !strings.Contains(footerLine, lbl) {
			t.Fatalf("expected %q in footer line, got:\n%s", lbl, footerLine)
		}
	}
	if strings.Contains(footerLine, ", . file") || strings.Contains(footerLine, "f find") {
		t.Fatalf("expected ', . file' and 'f find' removed from footer, got:\n%s", footerLine)
	}
	// Verify /proc/net/dev parser ignores loopback.
	netDev := "Inter-|\n face |bytes\n  lo: 999999 0 0 0 0 0 0 0 888888 0 0 0 0 0 0 0\neth0: 1000 0 0 0 0 0 0 0 2000 0 0 0 0 0 0 0\n"
	if got, ok := parseProcNetDev(netDev); !ok || got != 3000 {
		t.Fatalf("parseProcNetDev got (%d, %v), want (3000, true)", got, ok)
	}
	if !strings.Contains(footerLine, "▁") {
		t.Fatalf("expected sparkline glyphs in footer line, got:\n%s", footerLine)
	}
	if strings.Contains(promptLine, "CPU ") || strings.Contains(promptLine, "MEM ") {
		t.Fatalf("expected telemetry removed from prompt bar line, got:\n%s", promptLine)
	}
	if !strings.Contains(promptLine, "Enter") {
		t.Fatalf("expected prompt bar to retain 'Enter' hint, got:\n%s", promptLine)
	}
	// Verify sparkline ring buffer and block mapping.
	var s sysStatSeries
	for _, v := range []int{0, 20, 40, 60, 80, 100} {
		s.push(true, v)
	}
	if s.count != 5 || s.samples != [5]int{20, 40, 60, 80, 100} {
		t.Fatalf("unexpected ring buffer state: %+v", s)
	}
	if sparkBlockForPct(0) != '▁' || sparkBlockForPct(100) != '█' {
		t.Fatalf("unexpected sparkline block endpoints: 0->%q 100->%q", sparkBlockForPct(0), sparkBlockForPct(100))
	}
}
