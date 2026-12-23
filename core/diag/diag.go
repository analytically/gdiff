// Package diag provides opt-in runtime observability for gdiff:
// loopback-only pprof HTTP server, CPU/execution trace recording,
// structured JSONL debug logging (safe for alt-screen TUIs), and
// lightweight atomic metrics exposed at /debug/gdiff/metrics.
package diag

import (
	"context"
	"encoding/json"
	"expvar"
	"fmt"
	"net"
	"net/http"
	"net/http/pprof"
	"os"
	"path/filepath"
	"runtime"
	"runtime/trace"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Options configures optional diagnostics for a gdiff process.
type Options struct {
	PprofAddr  string // e.g. "127.0.0.1:6060", ":0", or "1" (defaults to 127.0.0.1:6060)
	LogPath    string // JSONL log file path, or "1" (defaults to XDG state dir)
	CPUProfile string // output file path for runtime/pprof CPU profile
	TracePath  string // output file path for runtime/trace recording
}

// OptionsFromEnv reads diagnostic options from GDIFF_* environment variables.
func OptionsFromEnv() Options {
	return Options{
		PprofAddr:  strings.TrimSpace(os.Getenv("GDIFF_PPROF")),
		LogPath:    strings.TrimSpace(os.Getenv("GDIFF_DEBUG_LOG")),
		CPUProfile: strings.TrimSpace(os.Getenv("GDIFF_CPU_PROFILE")),
		TracePath:  strings.TrimSpace(os.Getenv("GDIFF_TRACE")),
	}
}

func defaultStateDir() string {
	if xdg := strings.TrimSpace(os.Getenv("XDG_STATE_HOME")); xdg != "" {
		return filepath.Join(xdg, "gdiff")
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		return filepath.Join(home, ".local", "state", "gdiff")
	}
	return filepath.Join(os.TempDir(), "gdiff")
}

// Session owns active diagnostics resources and closes them cleanly on Shutdown.
type Session struct {
	PprofURL string
	LogPath  string

	srv     *http.Server
	cpuFile *os.File
	trFile  *os.File
	logMu   sync.Mutex
	logFile *os.File
	urlFile string
	closed  atomic.Bool
}

var (
	logEnabled atomic.Bool
	activeMu   sync.RWMutex
	activeSess *Session
	startedAt  = time.Now()

	// Lightweight atomic counters (zero contention, safe from any goroutine).
	renderCount    atomic.Int64
	renderTotalNS  atomic.Int64
	renderMaxNS    atomic.Int64
	patchLoaded    atomic.Int64
	acpTurns       atomic.Int64
	acpErrors      atomic.Int64
	acpChunks      atomic.Int64
	acpToolCalls   atomic.Int64
	acpPermPrompts atomic.Int64
	keyEvents      atomic.Int64
	mouseEvents    atomic.Int64
)

// Metrics is the JSON payload served at /debug/gdiff/metrics.
type Metrics struct {
	UptimeSec      float64 `json:"uptimeSec"`
	Goroutines     int     `json:"goroutines"`
	HeapAllocBytes uint64  `json:"heapAllocBytes"`
	HeapSysBytes   uint64  `json:"heapSysBytes"`
	NumGC          uint32  `json:"numGC"`
	Renders        int64   `json:"renders"`
	RenderAvgMS    float64 `json:"renderAvgMs"`
	RenderMaxMS    float64 `json:"renderMaxMs"`
	PatchesLoaded  int64   `json:"patchesLoaded"`
	ACPTurns       int64   `json:"acpTurns"`
	ACPErrors      int64   `json:"acpErrors"`
	ACPChunks      int64   `json:"acpChunks"`
	ACPToolCalls   int64   `json:"acpToolCalls"`
	ACPPermPrompts int64   `json:"acpPermPrompts"`
	KeyEvents      int64   `json:"keyEvents"`
	MouseEvents    int64   `json:"mouseEvents"`
}

// Snapshot returns a point-in-time Metrics snapshot.
func Snapshot() Metrics {
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	rc := renderCount.Load()
	avgMS := 0.0
	if rc > 0 {
		avgMS = float64(renderTotalNS.Load()) / float64(rc) / 1e6
	}
	return Metrics{
		UptimeSec:      time.Since(startedAt).Seconds(),
		Goroutines:     runtime.NumGoroutine(),
		HeapAllocBytes: ms.HeapAlloc,
		HeapSysBytes:   ms.HeapSys,
		NumGC:          ms.NumGC,
		Renders:        rc,
		RenderAvgMS:    avgMS,
		RenderMaxMS:    float64(renderMaxNS.Load()) / 1e6,
		PatchesLoaded:  patchLoaded.Load(),
		ACPTurns:       acpTurns.Load(),
		ACPErrors:      acpErrors.Load(),
		ACPChunks:      acpChunks.Load(),
		ACPToolCalls:   acpToolCalls.Load(),
		ACPPermPrompts: acpPermPrompts.Load(),
		KeyEvents:      keyEvents.Load(),
		MouseEvents:    mouseEvents.Load(),
	}
}

// ResetCounters resets all atomic diagnostic counters (used by tests).
func ResetCounters() {
	renderCount.Store(0)
	renderTotalNS.Store(0)
	renderMaxNS.Store(0)
	patchLoaded.Store(0)
	acpTurns.Store(0)
	acpErrors.Store(0)
	acpChunks.Store(0)
	acpToolCalls.Store(0)
	acpPermPrompts.Store(0)
	keyEvents.Store(0)
	mouseEvents.Store(0)
}

func updateMax(target *atomic.Int64, val int64) {
	for {
		cur := target.Load()
		if val <= cur {
			return
		}
		if target.CompareAndSwap(cur, val) {
			return
		}
	}
}

// RecordRender records a single frame render duration.
func RecordRender(d time.Duration) {
	renderCount.Add(1)
	ns := d.Nanoseconds()
	renderTotalNS.Add(ns)
	updateMax(&renderMaxNS, ns)
	if logEnabled.Load() && d >= 16*time.Millisecond {
		Log("slow_render", map[string]any{"ms": float64(ns) / 1e6})
	}
}

// RecordPatchLoaded increments the patches-loaded counter.
func RecordPatchLoaded() { patchLoaded.Add(1) }

// RecordKeyEvent increments the handled key event counter.
func RecordKeyEvent() { keyEvents.Add(1) }

// RecordMouseEvent increments the handled mouse event counter.
func RecordMouseEvent() { mouseEvents.Add(1) }

// RecordACPTurn records an ACP turn start.
func RecordACPTurn() { acpTurns.Add(1) }

// RecordACPError records an ACP error.
func RecordACPError(err error) {
	acpErrors.Add(1)
	if err != nil {
		Log("acp_error", map[string]any{"err": err.Error()})
	}
}

// RecordACPChunk records a streamed ACP text/thought chunk.
func RecordACPChunk() { acpChunks.Add(1) }

// RecordACPToolCall records an ACP tool call update.
func RecordACPToolCall() { acpToolCalls.Add(1) }

// RecordACPPermPrompt records an ACP permission request prompt.
func RecordACPPermPrompt() { acpPermPrompts.Add(1) }

// Log writes a structured JSONL event when debug logging is enabled.
// It is a single atomic branch when disabled.
func Log(event string, fields map[string]any) {
	if !logEnabled.Load() {
		return
	}
	activeMu.RLock()
	s := activeSess
	activeMu.RUnlock()
	if s == nil {
		return
	}
	rec := make(map[string]any, len(fields)+2)
	rec["ts"] = time.Now().UTC().Format(time.RFC3339Nano)
	rec["event"] = event
	for k, v := range fields {
		rec[k] = v
	}
	data, err := json.Marshal(rec)
	if err != nil {
		return
	}
	data = append(data, '\n')
	s.logMu.Lock()
	if s.logFile != nil {
		_, _ = s.logFile.Write(data)
	}
	s.logMu.Unlock()
}

// Start activates any requested diagnostics. When all fields are empty it is a no-op returning nil.
func Start(opts Options) (*Session, error) {
	if opts.PprofAddr == "" && opts.LogPath == "" && opts.CPUProfile == "" && opts.TracePath == "" {
		return nil, nil
	}
	s := &Session{}
	cleanup := func() { _ = s.Close() }

	if opts.LogPath != "" {
		path := opts.LogPath
		if path == "1" || strings.EqualFold(path, "true") {
			path = filepath.Join(defaultStateDir(), "debug.log")
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			return nil, fmt.Errorf("diag log dir: %w", err)
		}
		f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
		if err != nil {
			return nil, fmt.Errorf("diag log open: %w", err)
		}
		s.logFile = f
		s.LogPath = path
		activeMu.Lock()
		activeSess = s
		activeMu.Unlock()
		logEnabled.Store(true)
	}

	if opts.CPUProfile != "" {
		if err := os.MkdirAll(filepath.Dir(opts.CPUProfile), 0o700); err != nil {
			cleanup()
			return nil, fmt.Errorf("diag cpu profile dir: %w", err)
		}
		f, err := os.Create(opts.CPUProfile)
		if err != nil {
			cleanup()
			return nil, fmt.Errorf("diag cpu profile create: %w", err)
		}
		if err := startCPUProfile(f); err != nil {
			_ = f.Close()
			cleanup()
			return nil, fmt.Errorf("diag cpu profile start: %w", err)
		}
		s.cpuFile = f
	}

	if opts.TracePath != "" {
		if err := os.MkdirAll(filepath.Dir(opts.TracePath), 0o700); err != nil {
			cleanup()
			return nil, fmt.Errorf("diag trace dir: %w", err)
		}
		f, err := os.Create(opts.TracePath)
		if err != nil {
			cleanup()
			return nil, fmt.Errorf("diag trace create: %w", err)
		}
		if err := trace.Start(f); err != nil {
			_ = f.Close()
			cleanup()
			return nil, fmt.Errorf("diag trace start: %w", err)
		}
		s.trFile = f
	}

	if opts.PprofAddr != "" {
		addr := opts.PprofAddr
		if addr == "1" || strings.EqualFold(addr, "true") {
			addr = "127.0.0.1:6060"
		} else if strings.HasPrefix(addr, ":") {
			// Default bare ":port" to loopback so local profiling isn't exposed on all interfaces.
			addr = "127.0.0.1" + addr
		}
		ln, err := net.Listen("tcp", addr)
		if err != nil {
			cleanup()
			return nil, fmt.Errorf("diag pprof listen %s: %w", addr, err)
		}
		mux := http.NewServeMux()
		mux.HandleFunc("/debug/pprof/", pprof.Index)
		mux.HandleFunc("/debug/pprof/cmdline", pprof.Cmdline)
		mux.HandleFunc("/debug/pprof/profile", pprof.Profile)
		mux.HandleFunc("/debug/pprof/symbol", pprof.Symbol)
		mux.HandleFunc("/debug/pprof/trace", pprof.Trace)
		mux.Handle("/debug/vars", expvar.Handler())
		mux.HandleFunc("/debug/gdiff/metrics", func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(Snapshot())
		})
		s.srv = &http.Server{
			Handler:           mux,
			ReadHeaderTimeout: 5 * time.Second,
		}
		s.PprofURL = "http://" + ln.Addr().String()
		// Persist the active URL so users can inspect a running alt-screen TUI even with :0.
		stateDir := defaultStateDir()
		if os.MkdirAll(stateDir, 0o700) == nil {
			urlPath := filepath.Join(stateDir, "diag.url")
			if os.WriteFile(urlPath, []byte(s.PprofURL+"\n"), 0o600) == nil {
				s.urlFile = urlPath
			}
		}
		go func() { _ = s.srv.Serve(ln) }()
	}

	Log("diag_started", map[string]any{
		"pid":      os.Getpid(),
		"pprofUrl": s.PprofURL,
		"logPath":  s.LogPath,
		"cpuProf":  opts.CPUProfile,
		"trace":    opts.TracePath,
	})
	return s, nil
}

// Close flushes profiles/traces, stops the HTTP server, and closes the log file.
func (s *Session) Close() error {
	if s == nil || !s.closed.CompareAndSwap(false, true) {
		return nil
	}
	Log("diag_stopped", map[string]any{"metrics": Snapshot()})
	if s.srv != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
		_ = s.srv.Shutdown(ctx)
		cancel()
	}
	if s.urlFile != "" {
		_ = os.Remove(s.urlFile)
	}
	if s.trFile != nil {
		trace.Stop()
		_ = s.trFile.Close()
		s.trFile = nil
	}
	if s.cpuFile != nil {
		stopCPUProfile()
		_ = s.cpuFile.Close()
		s.cpuFile = nil
	}
	if s.logFile != nil {
		logEnabled.Store(false)
		activeMu.Lock()
		if activeSess == s {
			activeSess = nil
		}
		activeMu.Unlock()
		s.logMu.Lock()
		_ = s.logFile.Close()
		s.logFile = nil
		s.logMu.Unlock()
	}
	return nil
}
