package tui

import (
	"context"
	"github.com/gdamore/tcell/v2"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

const (
	sysStatsInterval    = 2 * time.Second
	sysStatsRowWidth    = 48 // "CPU ▁▂▃▄▅ GPU ▁▂▃▄▅ MEM ▁▂▃▄▅ DSK 92% NET ▁▂▃▄▅"
	nvidiaSMICmdTimeout = 1500 * time.Millisecond
)

type sysStatSeries struct {
	samples [5]int
	count   int
}

func (s *sysStatSeries) push(ok bool, pct int) {
	if !ok {
		return
	}
	pct = clampPct(pct)
	if s.count < len(s.samples) {
		s.samples[s.count] = pct
		s.count++
		return
	}
	copy(s.samples[:], s.samples[1:])
	s.samples[len(s.samples)-1] = pct
}

type sysStats struct {
	hasCPU  bool
	cpuPct  int
	hasMem  bool
	memPct  int
	hasDisk bool
	diskPct int
	hasGPU  bool
	gpuPct  int
	hasNet  bool
	netPct  int
	cpuHist sysStatSeries
	gpuHist sysStatSeries
	memHist sysStatSeries
	dskHist sysStatSeries
	netHist sysStatSeries
}

type sysStatsEvent struct {
	when  time.Time
	stats sysStats
}

func (e *sysStatsEvent) When() time.Time { return e.when }

func clampPct(v int) int {
	if v < 0 {
		return 0
	}
	if v > 100 {
		return 100
	}
	return v
}

func parseProcStat(content string) (idle, total uint64, ok bool) {
	line, _, _ := strings.Cut(content, "\n")
	fields := strings.Fields(line)
	if len(fields) < 5 || fields[0] != "cpu" {
		return 0, 0, false
	}
	for i := 1; i < len(fields); i++ {
		v, err := strconv.ParseUint(fields[i], 10, 64)
		if err != nil {
			return 0, 0, false
		}
		total += v
		// field 4 is idle, field 5 is iowait
		if i == 4 || i == 5 {
			idle += v
		}
	}
	return idle, total, total > 0
}

func computeCPUPercent(prevIdle, prevTotal, idle, total uint64) (int, bool) {
	if total <= prevTotal {
		return 0, false
	}
	dTotal := total - prevTotal
	dIdle := uint64(0)
	if idle > prevIdle {
		dIdle = idle - prevIdle
	}
	if dIdle > dTotal {
		dIdle = dTotal
	}
	busy := dTotal - dIdle
	pct := int((busy*100 + dTotal/2) / dTotal)
	return clampPct(pct), true
}

func parseProcMeminfo(content string) (int, bool) {
	var total, avail, free, buffers, cached uint64
	var hasAvail bool
	for _, line := range strings.Split(content, "\n") {
		key, rest, found := strings.Cut(line, ":")
		if !found {
			continue
		}
		fields := strings.Fields(rest)
		if len(fields) == 0 {
			continue
		}
		v, err := strconv.ParseUint(fields[0], 10, 64)
		if err != nil {
			continue
		}
		switch key {
		case "MemTotal":
			total = v
		case "MemAvailable":
			avail = v
			hasAvail = true
		case "MemFree":
			free = v
		case "Buffers":
			buffers = v
		case "Cached":
			cached = v
		}
	}
	if total == 0 {
		return 0, false
	}
	if !hasAvail {
		avail = free + buffers + cached
	}
	if avail > total {
		avail = total
	}
	used := total - avail
	pct := int((used*100 + total/2) / total)
	return clampPct(pct), true
}

func parseNvidiaSMI(output string) (int, bool) {
	line, _, _ := strings.Cut(strings.TrimSpace(output), "\n")
	line = strings.TrimSpace(line)
	if line == "" {
		return 0, false
	}
	// If multiple values are returned, take the first column.
	first, _, _ := strings.Cut(line, ",")
	v, err := strconv.Atoi(strings.TrimSpace(first))
	if err != nil {
		return 0, false
	}
	return clampPct(v), true
}

func readNvidiaGPU(ctx context.Context, nvidiaPath string) (int, bool) {
	if nvidiaPath == "" {
		return 0, false
	}
	cctx, cancel := context.WithTimeout(ctx, nvidiaSMICmdTimeout)
	defer cancel()
	out, err := exec.CommandContext(cctx, nvidiaPath, "--query-gpu=utilization.gpu", "--format=csv,noheader,nounits").Output()
	if err != nil {
		return 0, false
	}
	return parseNvidiaSMI(string(out))
}

func parseProcNetDev(content string) (totalBytes uint64, ok bool) {
	for _, line := range strings.Split(content, "\n") {
		iface, rest, found := strings.Cut(line, ":")
		if !found {
			continue
		}
		iface = strings.TrimSpace(iface)
		if iface == "" || iface == "lo" {
			continue
		}
		fields := strings.Fields(rest)
		if len(fields) < 9 {
			continue
		}
		rx, err1 := strconv.ParseUint(fields[0], 10, 64)
		tx, err2 := strconv.ParseUint(fields[8], 10, 64)
		if err1 != nil || err2 != nil {
			continue
		}
		totalBytes += rx + tx
		ok = true
	}
	return totalBytes, ok
}

// netBytesPerSecToPct maps throughput onto 0..100% with a responsive curve
// (0 B/s -> 0%, ~1 KB/s -> 15%, ~1 MB/s -> 50%, ~10 MB/s -> 75%, >=100 MB/s -> 100%).
func netBytesPerSecToPct(bps float64) int {
	if bps <= 0 {
		return 0
	}
	const (
		kb = 1024.0
		mb = 1024.0 * 1024.0
	)
	switch {
	case bps < 10*kb:
		return clampPct(int((bps / (10 * kb)) * 20))
	case bps < 100*kb:
		return clampPct(20 + int(((bps-10*kb)/(90*kb))*15))
	case bps < mb:
		return clampPct(35 + int(((bps-100*kb)/(900*kb))*15))
	case bps < 10*mb:
		return clampPct(50 + int(((bps-mb)/(9*mb))*25))
	case bps < 100*mb:
		return clampPct(75 + int(((bps-10*mb)/(90*mb))*25))
	default:
		return 100
	}
}

func (a *App) collectSysStats(ctx context.Context, diskPath, nvidiaPath string, prevIdle, prevTotal uint64, hasPrevCPU bool) (sysStats, uint64, uint64, bool) {
	var st sysStats
	var curIdle, curTotal uint64
	var curHasCPU bool
	if raw, err := os.ReadFile("/proc/stat"); err == nil {
		if idle, total, ok := parseProcStat(string(raw)); ok {
			curIdle, curTotal, curHasCPU = idle, total, true
			if hasPrevCPU {
				if pct, ok := computeCPUPercent(prevIdle, prevTotal, idle, total); ok {
					st.hasCPU = true
					st.cpuPct = pct
				}
			}
		}
	}
	if raw, err := os.ReadFile("/proc/meminfo"); err == nil {
		if pct, ok := parseProcMeminfo(string(raw)); ok {
			st.hasMem = true
			st.memPct = pct
		}
	}
	if pct, ok := readDiskPercent(diskPath); ok {
		st.hasDisk = true
		st.diskPct = pct
	}
	if pct, ok := readNvidiaGPU(ctx, nvidiaPath); ok {
		st.hasGPU = true
		st.gpuPct = pct
	}
	return st, curIdle, curTotal, curHasCPU
}

func (a *App) startSysStatsPoller(ctx context.Context) {
	if a.screen == nil {
		return
	}
	diskPath := a.opts.RepoDir
	if diskPath == "" {
		diskPath = "/"
	}
	nvidiaPath, _ := exec.LookPath("nvidia-smi")
	screen := a.screen
	a.wg.Add(1)
	go func() {
		defer a.wg.Done()
		var prevIdle, prevTotal uint64
		var hasPrevCPU bool
		var prevNetBytes uint64
		var prevNetAt time.Time
		var hasPrevNet bool
		var hist sysStats
		if raw, err := os.ReadFile("/proc/stat"); err == nil {
			if idle, total, ok := parseProcStat(string(raw)); ok {
				prevIdle, prevTotal, hasPrevCPU = idle, total, true
			}
		}
		if raw, err := os.ReadFile("/proc/net/dev"); err == nil {
			if b, ok := parseProcNetDev(string(raw)); ok {
				prevNetBytes, prevNetAt, hasPrevNet = b, time.Now(), true
			}
		}
		record := func(now time.Time) {
			st, id, tot, ok := a.collectSysStats(ctx, diskPath, nvidiaPath, prevIdle, prevTotal, hasPrevCPU)
			if ok {
				prevIdle, prevTotal, hasPrevCPU = id, tot, true
			}
			if raw, err := os.ReadFile("/proc/net/dev"); err == nil {
				if b, nok := parseProcNetDev(string(raw)); nok {
					if hasPrevNet && b >= prevNetBytes {
						if dt := now.Sub(prevNetAt).Seconds(); dt > 0 {
							st.hasNet = true
							st.netPct = netBytesPerSecToPct(float64(b-prevNetBytes) / dt)
						}
					}
					prevNetBytes, prevNetAt, hasPrevNet = b, now, true
				}
			}
			hist.hasCPU, hist.cpuPct = st.hasCPU, st.cpuPct
			hist.hasMem, hist.memPct = st.hasMem, st.memPct
			hist.hasDisk, hist.diskPct = st.hasDisk, st.diskPct
			hist.hasGPU, hist.gpuPct = st.hasGPU, st.gpuPct
			hist.hasNet, hist.netPct = st.hasNet, st.netPct
			hist.cpuHist.push(st.hasCPU, st.cpuPct)
			hist.gpuHist.push(st.hasGPU, st.gpuPct)
			hist.memHist.push(st.hasMem, st.memPct)
			hist.dskHist.push(st.hasDisk, st.diskPct)
			hist.netHist.push(st.hasNet, st.netPct)
			_ = screen.PostEvent(&sysStatsEvent{when: now, stats: hist})
		}
		// Short initial delay so CPU% has a real delta almost immediately on startup.
		initTimer := time.NewTimer(150 * time.Millisecond)
		select {
		case <-ctx.Done():
			initTimer.Stop()
			return
		case now := <-initTimer.C:
			record(now)
		}

		t := time.NewTicker(sysStatsInterval)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case now := <-t.C:
				record(now)
			}
		}
	}()
}

var sparkBlocks = [8]rune{'▁', '▂', '▃', '▄', '▅', '▆', '▇', '█'}

// btopGradientColor interpolates smoothly from green (0%) -> amber (50%) -> red (100%).
func btopGradientColor(pct int) tcell.Color {
	pct = clampPct(pct)
	if pct <= 50 {
		t := int32(pct * 2) // 0..100
		r := (0x3f*(100-t) + 0xd2*t) / 100
		g := (0xb9*(100-t) + 0x99*t) / 100
		b := (0x50*(100-t) + 0x22*t) / 100
		return tcell.NewRGBColor(r, g, b)
	}
	t := int32((pct - 50) * 2) // 0..100
	r := (0xd2*(100-t) + 0xf8*t) / 100
	g := (0x99*(100-t) + 0x51*t) / 100
	b := (0x22*(100-t) + 0x49*t) / 100
	return tcell.NewRGBColor(r, g, b)
}

func sparkBlockForPct(pct int) rune {
	pct = clampPct(pct)
	idx := (pct * 7) / 100
	if idx < 0 {
		idx = 0
	}
	if idx > 7 {
		idx = 7
	}
	return sparkBlocks[idx]
}

func (a *App) drawSysStatMeter(x, y, maxW int, rowSt tcell.Style, lbl string, ok bool, pct int, hist sysStatSeries) int {
	lblSt := rowSt.Foreground(a.theme.Muted)
	cx := drawText(a.screen, x, y, maxW, lbl+" ", lblSt)
	dimSt := rowSt.Foreground(a.theme.Border)
	// Fallback when callers populate *Pct directly without pushing into *Hist.
	if ok && hist.count == 0 {
		hist.push(true, pct)
	}
	pad := len(hist.samples) - hist.count
	for i := 0; i < len(hist.samples) && cx < maxW; i++ {
		if i < pad {
			a.screen.SetContent(cx, y, '▁', nil, dimSt)
		} else {
			v := hist.samples[i-pad]
			a.screen.SetContent(cx, y, sparkBlockForPct(v), nil, rowSt.Foreground(btopGradientColor(v)))
		}
		cx++
	}
	return cx
}

var pctLabels = func() [101]string {
	var tbl [101]string
	for i := range tbl {
		s := strconv.Itoa(i) + "%"
		for len(s) < 4 {
			s = " " + s
		}
		tbl[i] = s
	}
	return tbl
}()

func (a *App) drawSysStatPct(x, y, maxW int, rowSt tcell.Style, lbl string, ok bool, pct int) int {
	lblSt := rowSt.Foreground(a.theme.Muted)
	cx := drawText(a.screen, x, y, maxW, lbl, lblSt)
	cx = drawText(a.screen, cx, y, maxW, " ", lblSt)
	val := " --%"
	valSt := rowSt.Foreground(a.theme.Muted)
	if ok {
		pct = clampPct(pct)
		val = pctLabels[pct]
		valSt = rowSt.Foreground(btopGradientColor(pct))
	}
	return drawText(a.screen, cx, y, maxW, val, valSt)
}

func (a *App) drawSysStatsRow(x, y, maxW int, rowSt tcell.Style) int {
	cx := a.drawSysStatMeter(x, y, maxW, rowSt, "CPU", a.sysStats.hasCPU, a.sysStats.cpuPct, a.sysStats.cpuHist)
	cx = drawText(a.screen, cx, y, maxW, " ", rowSt)
	cx = a.drawSysStatMeter(cx, y, maxW, rowSt, "GPU", a.sysStats.hasGPU, a.sysStats.gpuPct, a.sysStats.gpuHist)
	cx = drawText(a.screen, cx, y, maxW, " ", rowSt)
	cx = a.drawSysStatMeter(cx, y, maxW, rowSt, "MEM", a.sysStats.hasMem, a.sysStats.memPct, a.sysStats.memHist)
	cx = drawText(a.screen, cx, y, maxW, " ", rowSt)
	cx = a.drawSysStatPct(cx, y, maxW, rowSt, "DSK", a.sysStats.hasDisk, a.sysStats.diskPct)
	cx = drawText(a.screen, cx, y, maxW, " ", rowSt)
	cx = a.drawSysStatMeter(cx, y, maxW, rowSt, "NET", a.sysStats.hasNet, a.sysStats.netPct, a.sysStats.netHist)
	return cx
}
