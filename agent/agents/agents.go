// Package agents discovers local coding-agent sessions and dispatches review context.
package agents

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

// Provider identifies an installed coding-agent CLI or launcher.
type Provider string

const (
	ProviderOmarchy Provider = "omarchy"
	ProviderClaude  Provider = "claude"
	ProviderAGY     Provider = "agy"
	ProviderCodex   Provider = "codex"
	ProviderPi      Provider = "pi"
)

// Session describes one discovered agent session or launcher target.
type Session struct {
	Provider  Provider  `json:"provider"`
	ID        string    `json:"id,omitempty"`
	Title     string    `json:"title"`
	CWD       string    `json:"cwd,omitempty"`
	Branch    string    `json:"branch,omitempty"`
	UpdatedAt time.Time `json:"updatedAt,omitempty"`
	Path      string    `json:"path,omitempty"`
	SameRepo  bool      `json:"sameRepo,omitempty"`
}

// Config controls where local session metadata is read (defaults to user home).
type Config struct {
	HomeDir      string
	MaxPerSource int
	MaxTotal     int
}

func defaultConfig() Config {
	home, _ := os.UserHomeDir()
	return Config{
		HomeDir:      home,
		MaxPerSource: 12,
		MaxTotal:     32,
	}
}

// Discover lists Omarchy's default agent launcher plus recent Claude, AGY, Codex,
// and Pi sessions, ranking sessions matching repoDir first.
func Discover(ctx context.Context, repoDir string) []Session {
	return DiscoverWithConfig(ctx, repoDir, defaultConfig())
}

// DiscoverWithConfig is like Discover with explicit home/limit overrides (for tests).
func DiscoverWithConfig(ctx context.Context, repoDir string, cfg Config) []Session {
	if cfg.MaxPerSource <= 0 {
		cfg.MaxPerSource = 12
	}
	if cfg.MaxTotal <= 0 {
		cfg.MaxTotal = 32
	}
	cleanRepo := ""
	if repoDir != "" {
		if abs, err := filepath.Abs(repoDir); err == nil {
			cleanRepo = filepath.Clean(abs)
		} else {
			cleanRepo = filepath.Clean(repoDir)
		}
	}

	var out []Session
	if _, err := exec.LookPath("omarchy"); err == nil {
		out = append(out, Session{
			Provider: ProviderOmarchy,
			ID:       "default",
			Title:    "Omarchy default agent (new session)",
			CWD:      cleanRepo,
			SameRepo: true,
		})
	}

	var discovered []Session
	discovered = append(discovered, discoverClaude(cfg.HomeDir, cfg.MaxPerSource)...)
	discovered = append(discovered, discoverCodex(cfg.HomeDir, cfg.MaxPerSource)...)
	discovered = append(discovered, discoverPi(cfg.HomeDir, cfg.MaxPerSource)...)
	discovered = append(discovered, discoverAGY(ctx, cfg.HomeDir, cfg.MaxPerSource)...)

	repoRoot := sessionRepoRoot(cleanRepo)
	for i := range discovered {
		if cleanRepo != "" && discovered[i].CWD != "" {
			d := filepath.Clean(discovered[i].CWD)
			discovered[i].SameRepo = d == cleanRepo || (repoRoot != "" && sessionRepoRoot(d) == repoRoot)
		}
	}

	sort.SliceStable(discovered, func(i, j int) bool {
		if discovered[i].SameRepo != discovered[j].SameRepo {
			return discovered[i].SameRepo
		}
		return discovered[i].UpdatedAt.After(discovered[j].UpdatedAt)
	})

	if len(out) >= cfg.MaxTotal {
		return out[:cfg.MaxTotal]
	}
	rem := cfg.MaxTotal - len(out)
	if len(discovered) > rem {
		discovered = discovered[:rem]
	}
	return append(out, discovered...)
}

func discoverClaude(home string, limit int) []Session {
	if home == "" {
		return nil
	}
	files, _ := filepath.Glob(filepath.Join(home, ".claude", "projects", "*", "*.jsonl"))
	files = sortByMtimeDesc(files)
	if len(files) > limit {
		files = files[:limit]
	}
	var out []Session
	for _, f := range files {
		info, err := os.Stat(f)
		if err != nil {
			continue
		}
		s := Session{
			Provider:  ProviderClaude,
			ID:        strings.TrimSuffix(filepath.Base(f), ".jsonl"),
			Path:      f,
			UpdatedAt: info.ModTime().UTC(),
		}
		scanJSONLLines(f, 24, func(o map[string]any) bool {
			if id, ok := o["sessionId"].(string); ok && id != "" {
				s.ID = id
			}
			if cwd, ok := o["cwd"].(string); ok && cwd != "" && s.CWD == "" {
				s.CWD = cwd
			}
			if br, ok := o["gitBranch"].(string); ok && br != "" && s.Branch == "" {
				s.Branch = br
			}
			if s.Title == "" && o["type"] == "user" {
				if msg, ok := o["message"].(map[string]any); ok {
					s.Title = extractContentPreview(msg["content"])
				}
			}
			return s.CWD != "" && s.Title != ""
		})
		if s.Title == "" {
			s.Title = shortID(s.ID)
		}
		out = append(out, s)
	}
	return out
}

func discoverCodex(home string, limit int) []Session {
	if home == "" {
		return nil
	}
	files := walkJSONL(filepath.Join(home, ".codex", "sessions"), limit*2)
	files = sortByMtimeDesc(files)
	if len(files) > limit {
		files = files[:limit]
	}
	var out []Session
	for _, f := range files {
		info, err := os.Stat(f)
		if err != nil {
			continue
		}
		s := Session{
			Provider:  ProviderCodex,
			ID:        strings.TrimSuffix(filepath.Base(f), ".jsonl"),
			Path:      f,
			UpdatedAt: info.ModTime().UTC(),
		}
		scanJSONLLines(f, 8, func(o map[string]any) bool {
			if o["type"] == "session_meta" {
				if p, ok := o["payload"].(map[string]any); ok {
					if id, ok := p["id"].(string); ok && id != "" {
						s.ID = id
					}
					if cwd, ok := p["cwd"].(string); ok && cwd != "" {
						s.CWD = cwd
					}
				}
			}
			if s.Title == "" && o["type"] == "response_item" {
				if p, ok := o["payload"].(map[string]any); ok && p["role"] == "user" {
					s.Title = extractContentPreview(p["content"])
				}
			}
			return s.CWD != "" && s.Title != ""
		})
		if s.Title == "" {
			s.Title = shortID(s.ID)
		}
		out = append(out, s)
	}
	return out
}

func discoverPi(home string, limit int) []Session {
	if home == "" {
		return nil
	}
	files := walkJSONL(filepath.Join(home, ".pi", "agent", "sessions"), limit*2)
	files = sortByMtimeDesc(files)
	if len(files) > limit {
		files = files[:limit]
	}
	var out []Session
	for _, f := range files {
		info, err := os.Stat(f)
		if err != nil {
			continue
		}
		s := Session{
			Provider:  ProviderPi,
			ID:        strings.TrimSuffix(filepath.Base(f), ".jsonl"),
			Path:      f,
			UpdatedAt: info.ModTime().UTC(),
		}
		scanJSONLLines(f, 8, func(o map[string]any) bool {
			if o["type"] == "session" {
				if id, ok := o["id"].(string); ok && id != "" {
					s.ID = id
				}
				if cwd, ok := o["cwd"].(string); ok && cwd != "" {
					s.CWD = cwd
				}
			}
			if s.Title == "" && o["type"] == "message" {
				if msg, ok := o["message"].(map[string]any); ok && msg["role"] == "user" {
					s.Title = extractContentPreview(msg["content"])
				}
			}
			return s.CWD != "" && s.Title != ""
		})
		if s.Title == "" {
			s.Title = shortID(s.ID)
		}
		out = append(out, s)
	}
	return out
}

func discoverAGY(ctx context.Context, home string, limit int) []Session {
	// Prefer documented local Antigravity ConversationService when running inside/with it.
	if addr, tok := os.Getenv("ANTIGRAVITY_LS_ADDRESS"), os.Getenv("ANTIGRAVITY_CSRF_TOKEN"); addr != "" && tok != "" {
		if list := queryAGYConversations(ctx, addr, tok, limit); len(list) > 0 {
			return list
		}
	}
	if home == "" {
		return nil
	}
	brain := filepath.Join(home, ".gemini", "antigravity-cli", "brain")
	entries, err := os.ReadDir(brain)
	if err != nil {
		return nil
	}
	type item struct {
		id  string
		mod time.Time
		dir string
	}
	var items []item
	for _, e := range entries {
		if !e.IsDir() || len(e.Name()) != 36 {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		items = append(items, item{id: e.Name(), mod: info.ModTime().UTC(), dir: filepath.Join(brain, e.Name())})
	}
	sort.Slice(items, func(i, j int) bool { return items[i].mod.After(items[j].mod) })
	if len(items) > limit {
		items = items[:limit]
	}
	out := make([]Session, 0, len(items))
	for _, it := range items {
		out = append(out, Session{
			Provider:  ProviderAGY,
			ID:        it.id,
			Title:     shortID(it.id),
			Path:      it.dir,
			UpdatedAt: it.mod,
		})
	}
	return out
}

func isLoopbackAddr(addr string) bool {
	host := addr
	if h, _, err := net.SplitHostPort(addr); err == nil {
		host = h
	}
	host = strings.Trim(strings.ToLower(strings.TrimSpace(host)), "[]")
	if host == "localhost" || host == "::1" {
		return true
	}
	if ip := net.ParseIP(host); ip != nil {
		return ip.IsLoopback()
	}
	return false
}

func queryAGYConversations(ctx context.Context, addr, csrfToken string, limit int) []Session {
	if !isLoopbackAddr(addr) {
		return nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	qCtx, cancel := context.WithTimeout(ctx, 750*time.Millisecond)
	defer cancel()
	body, _ := json.Marshal(map[string]any{"pageSize": limit, "includeArchived": false})
	req, err := http.NewRequestWithContext(qCtx, http.MethodPost, "http://"+addr+"/product.v1.ConversationService/ListConversations", bytes.NewReader(body))
	if err != nil {
		return nil
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Connect-Protocol-Version", "1")
	req.Header.Set("x-antigravity-csrf-token", csrfToken)
	client := &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil
	}
	var parsed struct {
		Conversations []struct {
			ConversationID string `json:"conversationId"`
			ID             string `json:"id"`
			Title          string `json:"title"`
			UpdatedAt      string `json:"updatedAt"`
			State          struct {
				Summary string `json:"summary"`
			} `json:"state"`
			Metadata struct {
				Title string `json:"title"`
			} `json:"metadata"`
		} `json:"conversations"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(&parsed); err != nil {
		return nil
	}
	var out []Session
	for _, c := range parsed.Conversations {
		id := c.ConversationID
		if id == "" {
			id = c.ID
		}
		if id == "" {
			continue
		}
		title := c.Title
		if title == "" {
			title = c.Metadata.Title
		}
		if title == "" {
			title = c.State.Summary
		}
		if title == "" {
			title = shortID(id)
		}
		var ts time.Time
		if c.UpdatedAt != "" {
			ts, _ = time.Parse(time.RFC3339, c.UpdatedAt)
		}
		out = append(out, Session{
			Provider:  ProviderAGY,
			ID:        id,
			Title:     truncateOneLine(title, 60),
			UpdatedAt: ts,
		})
	}
	return out
}

func validateAgentID(id string) error {
	if id == "" || strings.HasPrefix(id, "-") {
		return fmt.Errorf("invalid session id %q", id)
	}
	for i := range len(id) {
		if id[i] < 0x20 || id[i] == 0x7f {
			return fmt.Errorf("invalid control byte in session id")
		}
	}
	return nil
}

// BuildSendCommand constructs the exact argv (no shell interpolation) to send payload to target.
// Returns (argv, waitForExit, error).
func BuildSendCommand(target Session, payload string) ([]string, bool, error) {
	if strings.TrimSpace(payload) == "" {
		return nil, false, fmt.Errorf("empty payload")
	}
	switch target.Provider {
	case ProviderOmarchy:
		safe := payload
		if strings.HasPrefix(safe, "-") {
			safe = " " + safe
		}
		return []string{"omarchy", "agent", "prompt", safe}, false, nil
	case ProviderCodex:
		if err := validateAgentID(target.ID); err != nil {
			return nil, false, fmt.Errorf("codex session requires a valid id")
		}
		return []string{"codex", "queue", "--thread", target.ID, "--message", payload}, true, nil
	case ProviderClaude:
		if err := validateAgentID(target.ID); err != nil {
			return nil, false, fmt.Errorf("claude session requires a valid id")
		}
		return []string{"claude", "--bg", "--resume", target.ID, "-p", payload}, false, nil
	case ProviderAGY:
		if err := validateAgentID(target.ID); err != nil {
			return nil, false, fmt.Errorf("agy session requires a valid id")
		}
		return []string{"agy", "--conversation", target.ID, "--prompt", payload}, false, nil
	case ProviderPi:
		id := target.ID
		if id == "" {
			id = target.Path
		}
		if err := validateAgentID(id); err != nil {
			return nil, false, fmt.Errorf("pi session requires a valid id or path")
		}
		return []string{"pi", "--session", id, "-p", payload}, false, nil
	default:
		return nil, false, fmt.Errorf("unsupported agent provider %q", target.Provider)
	}
}

// SendOptions supplies optional model/effort/mode/agent/sandbox overrides for providers that accept them.
type SendOptions struct {
	Model   string
	Effort  string
	Mode    string
	Agent   string
	Sandbox bool
}

// ValidAGYEfforts lists the reasoning effort values accepted by `agy --effort`.
var ValidAGYEfforts = []string{"none", "low", "medium", "high", "xhigh", "max"}

// ValidAGYModes lists the execution mode values accepted by `agy --mode`.
var ValidAGYModes = []string{"accept-edits", "auto", "plan"}

// RunAGYSubcommand executes a read-only `agy` subcommand (such as "usage", "models", or "agents").
func RunAGYSubcommand(ctx context.Context, cwd string, args ...string) (string, error) {
	bin, err := exec.LookPath("agy")
	if err != nil {
		return "", fmt.Errorf("agy not found on PATH")
	}
	cmd := exec.CommandContext(ctx, bin, args...)
	if isExistingDir(cwd) {
		cmd.Dir = cwd
	}
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	err = cmd.Run()
	text := strings.TrimSpace(out.String())
	if err != nil {
		if text != "" {
			return text, fmt.Errorf("agy %s: %w", strings.Join(args, " "), err)
		}
		return "", fmt.Errorf("agy %s: %w", strings.Join(args, " "), err)
	}
	return text, nil
}

// BuildSendCommandWithOptions returns the argv, whether stdout/stderr should be
// captured (e.g. headless agy --print), and any validation error.
func BuildSendCommandWithOptions(target Session, payload string, opts SendOptions) (argv []string, capture bool, err error) {
	if target.Provider == ProviderAGY {
		if strings.TrimSpace(payload) == "" {
			return nil, false, fmt.Errorf("payload cannot be empty")
		}
		argv = []string{"agy"}
		if strings.TrimSpace(target.ID) != "" {
			if err := validateAgentID(target.ID); err != nil {
				return nil, false, fmt.Errorf("agy session requires a valid id")
			}
			argv = append(argv, "--conversation", target.ID)
		}
		if m := strings.TrimSpace(opts.Model); m != "" && !strings.HasPrefix(m, "-") {
			argv = append(argv, "--model", m)
		}
		if ef := strings.TrimSpace(opts.Effort); ef != "" && !strings.HasPrefix(ef, "-") {
			argv = append(argv, "--effort", ef)
		}
		if md := strings.TrimSpace(opts.Mode); md != "" && !strings.HasPrefix(md, "-") {
			argv = append(argv, "--mode", md)
		}
		if ag := strings.TrimSpace(opts.Agent); ag != "" && !strings.HasPrefix(ag, "-") {
			argv = append(argv, "--agent", ag)
		}
		if opts.Sandbox {
			argv = append(argv, "--sandbox")
		}
		argv = append(argv, "--prompt", payload)
		return argv, true, nil
	}
	argv, wait, err := BuildSendCommand(target, payload)
	return argv, wait, err
}

// SendCapturing runs target with opts and returns its combined stdout/stderr output.
// Large AGY payloads (>64 KiB) are spilled to a temp file to avoid Linux MAX_ARG_STRLEN (E2BIG).
func SendCapturing(ctx context.Context, target Session, payload string, opts SendOptions) (string, error) {
	if target.Provider == ProviderAGY && len(payload) > 64*1024 {
		f, err := os.CreateTemp("", "gdiff-agy-prompt-*.md")
		if err == nil {
			tmpPath := f.Name()
			defer func() { _ = os.Remove(tmpPath) }()
			if _, werr := f.WriteString(payload); werr == nil {
				_ = f.Close()
				payload = fmt.Sprintf("Read the complete prompt and diff context from %s and respond directly to the request inside it.", tmpPath)
			} else {
				_ = f.Close()
			}
		}
	}
	argv, _, err := BuildSendCommandWithOptions(target, payload, opts)
	if err != nil {
		return "", err
	}
	bin, err := exec.LookPath(argv[0])
	if err != nil {
		return "", fmt.Errorf("%s not found on PATH", argv[0])
	}
	cmd := exec.CommandContext(ctx, bin, argv[1:]...)
	if isExistingDir(target.CWD) {
		cmd.Dir = target.CWD
	}
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	err = cmd.Run()
	text := strings.TrimSpace(out.String())
	if err != nil {
		if text != "" {
			return text, fmt.Errorf("%s: %w", argv[0], err)
		}
		return "", fmt.Errorf("%s: %w", argv[0], err)
	}
	return text, nil
}

// Send dispatches payload to target via its documented CLI command.
func Send(ctx context.Context, target Session, payload string) (string, error) {
	msg, _, err := StartSend(ctx, target, payload)
	return msg, err
}

// StartSend returns a completion channel for background launchers. A nil
// channel means that the provider already acknowledged the queue request.
func StartSend(ctx context.Context, target Session, payload string) (string, <-chan error, error) {
	argv, wait, err := BuildSendCommand(target, payload)
	if err != nil {
		return "", nil, err
	}
	bin, err := exec.LookPath(argv[0])
	if err != nil {
		return "", nil, fmt.Errorf("%s not found on PATH", argv[0])
	}
	if wait {
		cCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		cmd := exec.CommandContext(cCtx, bin, argv[1:]...)
		if isExistingDir(target.CWD) {
			cmd.Dir = target.CWD
		}
		var out bytes.Buffer
		cmd.Stdout = &out
		cmd.Stderr = &out
		if err := cmd.Run(); err != nil {
			msg := strings.TrimSpace(out.String())
			if msg != "" {
				return "", nil, fmt.Errorf("%s: %s", argv[0], msg)
			}
			return "", nil, fmt.Errorf("%s: %w", argv[0], err)
		}
		return fmt.Sprintf("queued to %s (%s)", target.Provider, shortID(target.ID)), nil, nil
	}
	cmd := exec.Command(bin, argv[1:]...)
	if isExistingDir(target.CWD) {
		cmd.Dir = target.CWD
	}
	cmd.Stdin = nil
	cmd.Stdout = nil
	cmd.Stderr = nil
	if err := cmd.Start(); err != nil {
		return "", nil, fmt.Errorf("%s: %w", argv[0], err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	return fmt.Sprintf("started %s (%s)", target.Provider, shortID(target.ID)), done, nil
}

func isExistingDir(p string) bool {
	if p == "" {
		return false
	}
	info, err := os.Stat(p)
	return err == nil && info.IsDir()
}

// A parent and its submodule can share a path prefix but have separate sessions.
func sessionRepoRoot(dir string) string {
	if !filepath.IsAbs(dir) {
		return ""
	}
	dir, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return ""
	}
	for {
		if hasVCSMarkerDir(dir) {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return ""
		}
		dir = parent
	}
}

func hasVCSMarkerDir(dir string) bool {
	for _, marker := range []string{".git", ".jj", ".sl"} {
		if _, err := os.Lstat(filepath.Join(dir, marker)); err == nil {
			return true
		}
	}
	return false
}

// walkJSONL scans all .jsonl session transcripts under root and returns up to
// keepTop*4 most recently modified paths without aborting early on older dates.
func walkJSONL(root string, keepTop int) []string {
	type timedPath struct {
		p   string
		mod time.Time
	}
	var all []timedPath
	_ = filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if strings.HasSuffix(d.Name(), ".jsonl") {
			var mod time.Time
			if info, ierr := d.Info(); ierr == nil {
				mod = info.ModTime()
			}
			all = append(all, timedPath{p: p, mod: mod})
		}
		return nil
	})
	sort.Slice(all, func(i, j int) bool { return all[i].mod.After(all[j].mod) })
	capN := len(all)
	if keepTop > 0 && keepTop*4 < capN {
		capN = keepTop * 4
	}
	files := make([]string, capN)
	for i := range capN {
		files[i] = all[i].p
	}
	return files
}

func sortByMtimeDesc(files []string) []string {
	type pair struct {
		p   string
		mod time.Time
	}
	ps := make([]pair, 0, len(files))
	for _, f := range files {
		if info, err := os.Stat(f); err == nil {
			ps = append(ps, pair{p: f, mod: info.ModTime()})
		}
	}
	sort.Slice(ps, func(i, j int) bool { return ps[i].mod.After(ps[j].mod) })
	out := make([]string, len(ps))
	for i, x := range ps {
		out[i] = x.p
	}
	return out
}

func scanJSONLLines(path string, maxLines int, fn func(map[string]any) bool) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer func() { _ = f.Close() }()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 16*1024), 512*1024)
	for i := 0; i < maxLines && sc.Scan(); i++ {
		var o map[string]any
		if json.Unmarshal(sc.Bytes(), &o) == nil {
			if fn(o) {
				return
			}
		}
	}
}

func extractContentPreview(v any) string {
	switch c := v.(type) {
	case string:
		return truncateOneLine(c, 56)
	case []any:
		for _, it := range c {
			if m, ok := it.(map[string]any); ok {
				if txt, ok := m["text"].(string); ok && strings.TrimSpace(txt) != "" {
					return truncateOneLine(txt, 56)
				}
			}
		}
	}
	return ""
}

func truncateOneLine(s string, maxLen int) string {
	if maxLen <= 0 {
		return ""
	}
	s = strings.TrimSpace(s)
	if idx := strings.IndexByte(s, '\n'); idx >= 0 {
		s = strings.TrimSpace(s[:idx])
	}
	if utf8.RuneCountInString(s) > maxLen {
		r := []rune(s)
		if maxLen == 1 {
			return "…"
		}
		return string(r[:maxLen-1]) + "…"
	}
	return s
}

func shortID(id string) string {
	if utf8.RuneCountInString(id) > 8 {
		r := []rune(id)
		return string(r[:8])
	}
	return id
}
