// Package session implements the loopback HTTP/WebSocket session broker and CLI client.
package session

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/analytically/gdiff/core/config"
	"github.com/analytically/gdiff/core/version"
	"github.com/gorilla/websocket"
)

type liveSession struct {
	info *SessionInfo
	conn *websocket.Conn
	wmu  sync.Mutex
}

// Daemon is the local HTTP + WebSocket session broker.
type Daemon struct {
	cfg       BrokerConfig
	token     string
	startedAt time.Time
	upgrader  websocket.Upgrader

	mu           sync.RWMutex
	sessions     map[string]*liveSession
	nextID       int
	server       *http.Server
	lastActivity atomic.Int64
	idleTimeout  time.Duration
	noPIDFile    bool
}

// SetManagePIDFile controls whether Serve writes and cleans up global PIDPath()
// (true by default for the shared broker daemon; false for ephemeral --web servers).
func (d *Daemon) SetManagePIDFile(manage bool) {
	d.noPIDFile = !manage
}

// NewDaemon creates a Daemon bound to cfg.
func NewDaemon(cfg BrokerConfig, token string) *Daemon {
	idle := 10 * time.Minute
	if raw := os.Getenv("GDIFF_DAEMON_IDLE_TIMEOUT"); raw != "" {
		if d, err := time.ParseDuration(raw); err == nil && d > 0 {
			idle = d
		}
	}
	d := &Daemon{
		cfg:         cfg,
		token:       token,
		startedAt:   time.Now(),
		sessions:    make(map[string]*liveSession),
		idleTimeout: idle,
		upgrader: websocket.Upgrader{
			CheckOrigin: func(r *http.Request) bool {
				origin := r.Header.Get("Origin")
				if origin == "" {
					return true
				}
				return cfg.HTTPOrigin != "" && origin == cfg.HTTPOrigin
			},
		},
	}
	d.lastActivity.Store(time.Now().UnixNano())
	return d
}

func cloneSessionInfo(src *SessionInfo) SessionInfo {
	if src == nil {
		return SessionInfo{}
	}
	cp := *src
	if len(src.ExperimentalFeatures) > 0 {
		cp.ExperimentalFeatures = append([]string(nil), src.ExperimentalFeatures...)
	}
	if len(src.Files) > 0 {
		cp.Files = make([]FileSummary, len(src.Files))
		for i, f := range src.Files {
			cf := f
			if len(f.Hunks) > 0 {
				cf.Hunks = append([]HunkSummary(nil), f.Hunks...)
			}
			cp.Files[i] = cf
		}
	}
	if len(src.Comments) > 0 {
		cp.Comments = append([]Comment(nil), src.Comments...)
	}
	if len(src.Highlights) > 0 {
		cp.Highlights = append([]Highlight(nil), src.Highlights...)
	}
	return cp
}

// RegisterStatic registers a headless review session (used by `--web`).
func (d *Daemon) RegisterStatic(info *SessionInfo) {
	if info == nil || !config.IsValidSessionID(info.SessionID) {
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	cp := cloneSessionInfo(info)
	if cp.ConnectedAt.IsZero() {
		cp.ConnectedAt = time.Now().UTC()
	}
	cp.LastSeenAt = time.Now().UTC()
	d.sessions[cp.SessionID] = &liveSession{info: &cp}
}

// Handler returns the daemon HTTP mux.
func (d *Daemon) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc(CapabilitiesPath, d.handleCapabilities)
	mux.HandleFunc(APIPath, d.handleAPI)
	mux.HandleFunc(SocketPath, d.handleWS)
	mux.HandleFunc("/review/", d.handleReviewPage)
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		http.Redirect(w, r, "/review/", http.StatusFound)
	})
	return d.withHostGuard(mux)
}

func (d *Daemon) withHostGuard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		d.lastActivity.Store(time.Now().UnixNano())
		// DNS-rebinding defense: reject non-loopback Host headers unless remote allowed.
		if os.Getenv("GDIFF_MCP_UNSAFE_ALLOW_REMOTE") != "1" {
			host := r.Host
			if h, _, err := net.SplitHostPort(host); err == nil {
				host = h
			}
			if !IsLoopbackHost(host) {
				http.Error(w, "forbidden host", http.StatusForbidden)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

// Serve runs the daemon until ctx is canceled.
func (d *Daemon) Serve(ctx context.Context) error {
	addr := net.JoinHostPort(d.cfg.Host, strconv.Itoa(d.cfg.Port))
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("failed to bind %s: %w", addr, err)
	}
	if !d.noPIDFile {
		myPID := strconv.Itoa(os.Getpid())
		_ = os.MkdirAll(RuntimeDir(), 0o700)
		_ = os.WriteFile(PIDPath(), []byte(myPID+"\n"), 0o600)
		defer func() {
			if data, err := os.ReadFile(PIDPath()); err == nil && strings.TrimSpace(string(data)) == myPID {
				_ = os.Remove(PIDPath())
			}
		}()
	}

	d.server = &http.Server{Handler: d.Handler()}
	serveCtx, stopServe := context.WithCancel(ctx)
	defer stopServe()
	go func() {
		<-serveCtx.Done()
		shCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = d.server.Shutdown(shCtx)
	}()
	// Auto-exit when idle with zero attached sessions so orphaned daemons cannot accumulate.
	if d.idleTimeout > 0 {
		tick := d.idleTimeout / 4
		if tick > 30*time.Second {
			tick = 30 * time.Second
		}
		if tick < 10*time.Millisecond {
			tick = 10 * time.Millisecond
		}
		go func() {
			t := time.NewTicker(tick)
			defer t.Stop()
			for {
				select {
				case <-serveCtx.Done():
					return
				case <-t.C:
					d.mu.RLock()
					n := len(d.sessions)
					d.mu.RUnlock()
					if n > 0 {
						d.lastActivity.Store(time.Now().UnixNano())
						continue
					}
					last := time.Unix(0, d.lastActivity.Load())
					if time.Since(last) >= d.idleTimeout {
						stopServe()
						return
					}
				}
			}
		}()
	}

	err = d.server.Serve(ln)
	if err == http.ErrServerClosed {
		return nil
	}
	return err
}

func (d *Daemon) handleCapabilities(w http.ResponseWriter, r *http.Request) {
	d.mu.RLock()
	count := len(d.sessions)
	d.mu.RUnlock()
	writeJSON(w, http.StatusOK, Capabilities{
		Version:          APIVersion,
		DaemonVersion:    version.SessionDaemonVersion,
		CLIVersion:       version.Version,
		Actions:          AllActions,
		PID:              os.Getpid(),
		UptimeMs:         time.Since(d.startedAt).Milliseconds(),
		AttachedSessions: count,
		HTTPOrigin:       d.cfg.HTTPOrigin,
	})
}

func (d *Daemon) handleAPI(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if d.token != "" {
		auth := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		if subtle.ConstantTimeCompare([]byte(auth), []byte(d.token)) != 1 {
			writeJSON(w, http.StatusUnauthorized, Response{
				OK:      false,
				Error:   "authentication-required",
				Message: "gdiff session API requires authentication; restart the daemon or use an upgraded gdiff CLI.",
				Code:    "authentication-required",
			})
			return
		}
	}
	var req Request
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<20)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, Response{OK: false, Error: "invalid JSON: " + err.Error(), Code: "bad-request"})
		return
	}
	resp := d.dispatch(req)
	code := http.StatusOK
	if !resp.OK {
		code = http.StatusBadRequest
	}
	writeJSON(w, code, resp)
}

func (d *Daemon) dispatch(req Request) Response {
	if req.Action == "list" {
		d.mu.RLock()
		list := make([]SessionInfo, 0, len(d.sessions))
		for _, ls := range d.sessions {
			list = append(list, cloneSessionInfo(ls.info))
		}
		d.mu.RUnlock()
		sort.Slice(list, func(i, j int) bool { return list[i].SessionID < list[j].SessionID })
		return Response{OK: true, Data: map[string]any{"sessions": list}}
	}

	d.mu.Lock()
	ls, err := d.selectLocked(req.Selector)
	if err != nil {
		d.mu.Unlock()
		return Response{OK: false, Error: err.Error(), Code: "session-not-found"}
	}

	var resp Response
	forward := false

	switch req.Action {
	case "get":
		cp := cloneSessionInfo(ls.info)
		resp = Response{OK: true, Data: map[string]any{"session": cp}}

	case "context":
		curFile := ls.info.CurrentFile
		if curFile == "" && len(ls.info.Files) > 0 {
			curFile = ls.info.Files[0].Path
		}
		feats := append([]string(nil), ls.info.ExperimentalFeatures...)
		resp = Response{OK: true, Data: map[string]any{
			"context": map[string]any{
				"sessionId":            ls.info.SessionID,
				"path":                 ls.info.Path,
				"repo":                 ls.info.Repo,
				"source":               ls.info.Source,
				"selectedFile":         map[string]any{"path": curFile},
				"selectedHunk":         map[string]any{"index": ls.info.CurrentHunk},
				"showAgentNotes":       ls.info.ShowAgentNotes,
				"experimentalFeatures": feats,
				"noteMarkupWidth":      maxVal(ls.info.NoteMarkupWidth, 56),
			},
		}}

	case "review":
		files := make([]FileSummary, len(ls.info.Files))
		for i, f := range ls.info.Files {
			cp := f
			if len(f.Hunks) > 0 {
				cp.Hunks = append([]HunkSummary(nil), f.Hunks...)
			}
			if !req.IncludePatch {
				cp.Patch = ""
			}
			files[i] = cp
		}
		data := map[string]any{
			"sessionId": ls.info.SessionID,
			"repo":      ls.info.Repo,
			"source":    ls.info.Source,
			"files":     files,
		}
		if req.IncludeNotes {
			notes := make([]Comment, len(ls.info.Comments))
			copy(notes, ls.info.Comments)
			data["notes"] = notes
		}
		resp = Response{OK: true, Data: data}

	case "navigate":
		if req.CommentDirection == "next" || req.CommentDirection == "prev" {
			target, ok := stepCommentLocked(ls.info, req.CommentDirection == "next")
			if !ok {
				resp = Response{OK: false, Error: "No review comments available to navigate"}
				break
			}
			req.CommentID = target.ID
			req.FilePath = target.FilePath
			req.Line = target.Line
			req.Side = target.Side
		}
		if req.CommentID != "" {
			foundComment := false
			for _, c := range ls.info.Comments {
				if c.ID == req.CommentID {
					ls.info.CurrentFile = c.FilePath
					ls.info.CurrentLine = c.Line
					req.FilePath = c.FilePath
					req.Line = c.Line
					req.Side = c.Side
					if c.Hunk > 0 {
						ls.info.CurrentHunk = c.Hunk - 1
						req.HunkNumber = c.Hunk
					} else if hi := findHunkForLine(ls.info, c.FilePath, c.Side, c.Line); hi >= 0 {
						ls.info.CurrentHunk = hi
						req.HunkNumber = hi + 1
					}
					foundComment = true
					break
				}
			}
			if !foundComment {
				resp = Response{OK: false, Error: fmt.Sprintf("No comment matches %q", req.CommentID)}
				break
			}
		} else {
			if req.FilePath != "" {
				if !hasFile(ls.info, req.FilePath) {
					resp = Response{OK: false, Error: fmt.Sprintf("No diff file matches %q", req.FilePath)}
					break
				}
				ls.info.CurrentFile = req.FilePath
			} else if req.Line > 0 || req.HunkNumber > 0 {
				if ls.info.CurrentFile == "" && len(ls.info.Files) > 0 {
					ls.info.CurrentFile = ls.info.Files[0].Path
				}
				if ls.info.CurrentFile == "" {
					resp = Response{OK: false, Error: "--file is required when no active file is selected"}
					break
				}
				req.FilePath = ls.info.CurrentFile
			}
			if req.HunkNumber > 0 {
				ls.info.CurrentHunk = req.HunkNumber - 1
			}
			if req.Line > 0 {
				ls.info.CurrentLine = req.Line
				if hi := findHunkForLine(ls.info, ls.info.CurrentFile, req.Side, req.Line); hi >= 0 {
					ls.info.CurrentHunk = hi
					if req.HunkNumber <= 0 {
						req.HunkNumber = hi + 1
					}
				}
			}
		}
		forward = true
		resp = Response{OK: true, Data: map[string]any{
			"result": map[string]any{
				"sessionId": ls.info.SessionID,
				"filePath":  ls.info.CurrentFile,
				"hunkIndex": ls.info.CurrentHunk,
				"line":      ls.info.CurrentLine,
				"side":      req.Side,
			},
		}}

	case "reload":
		inputKind := "diff"
		if len(req.ReloadArgs) > 0 {
			inputKind = req.ReloadArgs[0]
		}
		reloadRoot := ls.info.Repo
		if reloadRoot == "" {
			reloadRoot = ls.info.Path
		}
		// Reject reload targets or magic pathspecs that escape the live session repository root.
		if err := validateReloadPaths(reloadRoot, req.SourcePath, req.ReloadArgs); err != nil {
			resp = Response{OK: false, Error: err.Error(), Code: "invalid-reload"}
			break
		}
		selFile := ""
		if len(ls.info.Files) > 0 {
			selFile = ls.info.Files[0].Path
		}
		for i, a := range req.ReloadArgs {
			if a == "--files" && i+2 < len(req.ReloadArgs) {
				selFile = filepath.Base(req.ReloadArgs[i+2])
				break
			}
		}
		forward = true
		resp = Response{OK: true, Data: map[string]any{
			"result": map[string]any{
				"sessionId":         ls.info.SessionID,
				"inputKind":         inputKind,
				"fileCount":         maxVal(len(ls.info.Files), 1),
				"selectedFilePath":  selFile,
				"selectedHunkIndex": 0,
			},
		}}

	case "comment-add":
		if req.Summary == "" {
			resp = Response{OK: false, Error: "--summary is required"}
			break
		}
		c := Comment{
			ID:        d.nextIDLocked("comment"),
			FilePath:  req.FilePath,
			Side:      req.Side,
			Line:      req.Line,
			ReplyTo:   req.ReplyTo,
			ParentID:  req.ReplyTo,
			Summary:   req.Summary,
			Body:      req.Summary,
			Rationale: req.Rationale,
			Markup:    req.Markup,
			Author:    req.Author,
			Kind:      "agent",
			CreatedAt: time.Now().UTC(),
		}
		if req.ReplyTo != "" {
			parentFound := false
			for _, existing := range ls.info.Comments {
				if existing.ID == req.ReplyTo {
					c.FilePath = existing.FilePath
					c.Side = existing.Side
					c.Line = existing.Line
					parentFound = true
					break
				}
			}
			if !parentFound {
				resp = Response{OK: false, Error: fmt.Sprintf("No comment matches reply target %q", req.ReplyTo)}
				break
			}
		} else if !hasFile(ls.info, req.FilePath) {
			resp = Response{OK: false, Error: fmt.Sprintf("No diff file matches %q", req.FilePath)}
			break
		}
		ls.info.Comments = append(ls.info.Comments, c)
		hunkIdx := findHunkForLine(ls.info, c.FilePath, c.Side, c.Line)
		if hunkIdx < 0 {
			hunkIdx = 0
		}
		if req.Reveal {
			ls.info.CurrentFile = c.FilePath
			ls.info.CurrentHunk = hunkIdx
			ls.info.CurrentLine = c.Line
			ls.info.ShowAgentNotes = true
		}
		req.CommentID = c.ID
		forward = true
		resp = Response{OK: true, Data: map[string]any{
			"result": map[string]any{
				"commentId": c.ID,
				"filePath":  c.FilePath,
				"hunkIndex": hunkIdx,
				"side":      c.Side,
				"line":      c.Line,
				"summary":   c.Summary,
				"rationale": c.Rationale,
				"author":    c.Author,
				"kind":      c.Kind,
				"createdAt": c.CreatedAt,
			},
		}}

	case "comment-apply":
		var added []Comment
		var applied []map[string]any
		for i, item := range req.Comments {
			if item.Summary == "" {
				resp = Response{OK: false, Error: "every batch comment requires summary"}
				break
			}
			filePath := item.FilePath
			side := item.Side
			line := item.Line
			hunk := item.Hunk
			if hunk == 0 {
				hunk = item.HunkNumber
			}
			hunkIdx := 0
			if item.ReplyTo != "" {
				parentFound := false
				for _, existing := range ls.info.Comments {
					if existing.ID == item.ReplyTo {
						filePath = existing.FilePath
						side = existing.Side
						line = existing.Line
						hunk = existing.Hunk
						parentFound = true
						break
					}
				}
				if !parentFound {
					resp = Response{OK: false, Error: fmt.Sprintf("No comment matches reply target %q", item.ReplyTo)}
					break
				}
				if hunk > 0 {
					hunkIdx = hunk - 1
				} else if hi := findHunkForLine(ls.info, filePath, side, line); hi >= 0 {
					hunkIdx = hi
					hunk = hi + 1
				}
			} else {
				if filePath == "" || !hasFile(ls.info, filePath) {
					resp = Response{OK: false, Error: fmt.Sprintf("No diff file matches %q", filePath)}
					break
				}
				if item.NewLine > 0 {
					side = "new"
					line = item.NewLine
				} else if item.OldLine > 0 {
					side = "old"
					line = item.OldLine
				}
				if hunk > 0 {
					hunkIdx = hunk - 1
					if line == 0 || side == "" {
						if hs, ok := lookupHunk(ls.info, filePath, hunkIdx); ok {
							if hs.FirstChangedLine > 0 && hs.FirstChangedSide != "" {
								side = hs.FirstChangedSide
								line = hs.FirstChangedLine
							} else {
								side = "new"
								line = hs.NewStart
								if line == 0 {
									side = "old"
									line = hs.OldStart
								}
							}
						}
					}
				} else if line > 0 {
					if hi := findHunkForLine(ls.info, filePath, side, line); hi >= 0 {
						hunkIdx = hi
						hunk = hi + 1
					}
				}
			}
			if side == "" {
				side = "new"
			}
			c := Comment{
				ID:        d.nextIDLocked("comment"),
				FilePath:  filePath,
				Side:      side,
				Line:      line,
				Hunk:      hunk,
				ReplyTo:   item.ReplyTo,
				ParentID:  item.ReplyTo,
				Summary:   item.Summary,
				Body:      item.Summary,
				Rationale: item.Rationale,
				Markup:    item.Markup,
				Author:    item.Author,
				Kind:      "agent",
				CreatedAt: time.Now().UTC(),
			}
			added = append(added, c)
			req.Comments[i].ID = c.ID
			req.Comments[i].FilePath = c.FilePath
			req.Comments[i].Side = c.Side
			req.Comments[i].Line = c.Line
			req.Comments[i].Hunk = c.Hunk
			applied = append(applied, map[string]any{
				"commentId": c.ID,
				"filePath":  c.FilePath,
				"hunkIndex": hunkIdx,
				"side":      c.Side,
				"line":      c.Line,
				"summary":   c.Summary,
				"rationale": c.Rationale,
				"author":    c.Author,
			})
		}
		if resp.Error != "" {
			break
		}
		ls.info.Comments = append(ls.info.Comments, added...)
		if req.Reveal && len(applied) > 0 {
			ls.info.CurrentFile = added[0].FilePath
			if hi, ok := applied[0]["hunkIndex"].(int); ok {
				ls.info.CurrentHunk = hi
			}
			ls.info.CurrentLine = added[0].Line
			ls.info.ShowAgentNotes = true
		}
		forward = true
		resp = Response{OK: true, Data: map[string]any{"result": map[string]any{"applied": applied}}}

	case "comment-list":
		var filtered []Comment
		t := strings.ToLower(req.CommentType)
		if t == "" {
			t = "live"
		}
		for _, c := range ls.info.Comments {
			if req.FilePath != "" && c.FilePath != req.FilePath {
				continue
			}
			switch t {
			case "all":
				filtered = append(filtered, c)
			case "user":
				if c.Kind == "user" {
					filtered = append(filtered, c)
				}
			default: // live, ai, agent
				if c.Kind == "agent" {
					filtered = append(filtered, c)
				}
			}
		}
		if filtered == nil {
			filtered = []Comment{}
		}
		resp = Response{OK: true, Data: map[string]any{"comments": filtered}}

	case "comment-rm":
		removed := false
		out := make([]Comment, 0, len(ls.info.Comments))
		for _, c := range ls.info.Comments {
			if c.ID == req.CommentID {
				removed = true
				continue
			}
			out = append(out, c)
		}
		ls.info.Comments = out
		if !removed {
			resp = Response{OK: false, Error: fmt.Sprintf("No comment matches %q", req.CommentID)}
			break
		}
		forward = true
		resp = Response{OK: true, Data: map[string]any{"removed": req.CommentID}}

	case "comment-clear":
		includeUser := req.IncludeUser || req.All
		removed := 0
		var kept []Comment
		for _, c := range ls.info.Comments {
			matchFile := req.FilePath == "" || c.FilePath == req.FilePath
			matchKind := includeUser || c.Kind == "agent"
			if matchFile && matchKind {
				removed++
				continue
			}
			kept = append(kept, c)
		}
		ls.info.Comments = kept
		forward = true
		resp = Response{OK: true, Data: map[string]any{"removed": removed}}

	case "highlight-add":
		if !hasFile(ls.info, req.FilePath) {
			resp = Response{OK: false, Error: fmt.Sprintf("No diff file matches %q", req.FilePath)}
			break
		}
		if req.End <= req.Start {
			resp = Response{OK: false, Error: "Highlight --end must be greater than --start"}
			break
		}
		tone := req.Tone
		if tone == "" {
			tone = "match"
		}
		if !IsValidTone(tone) {
			resp = Response{OK: false, Error: fmt.Sprintf("Invalid tone %q (expected: %s)", tone, strings.Join(HighlightTones, ", "))}
			break
		}
		hl := Highlight{
			ID:       d.nextIDLocked("hl"),
			FilePath: req.FilePath,
			Side:     req.Side,
			Line:     req.Line,
			Start:    req.Start,
			End:      req.End,
			Tone:     tone,
		}
		ls.info.Highlights = append(ls.info.Highlights, hl)
		forward = true
		resp = Response{OK: true, Data: hl}

	case "highlight-clear":
		removed := 0
		var kept []Highlight
		for _, hl := range ls.info.Highlights {
			if req.FilePath == "" || hl.FilePath == req.FilePath {
				removed++
				continue
			}
			kept = append(kept, hl)
		}
		ls.info.Highlights = kept
		forward = true
		resp = Response{OK: true, Data: map[string]any{"removed": removed}}

	case "open":
		revURL := d.ReviewURL(ls.info.SessionID)
		if !req.NoOpen {
			_ = OpenBrowser(revURL)
		}
		resp = Response{OK: true, Data: map[string]any{"sessionId": ls.info.SessionID, "url": revURL}}

	default:
		resp = Response{OK: false, Error: fmt.Sprintf("Unknown action %q", req.Action)}
	}

	var conn *websocket.Conn
	var wsSessionID string
	if forward && resp.OK && ls.conn != nil {
		conn = ls.conn
		wsSessionID = ls.info.SessionID
	}
	d.mu.Unlock()

	if conn != nil {
		ls.wmu.Lock()
		_ = conn.WriteJSON(WSMessage{Type: "command", SessionID: wsSessionID, Request: &req})
		ls.wmu.Unlock()
	}
	return resp
}

func (d *Daemon) nextIDLocked(prefix string) string {
	d.nextID++
	return fmt.Sprintf("%s-%d", prefix, d.nextID)
}

func (d *Daemon) selectLocked(sel Selector) (*liveSession, error) {
	if len(d.sessions) == 0 {
		return nil, fmt.Errorf("No active gdiff sessions")
	}
	if sel.SessionID != "" {
		ls, ok := d.sessions[sel.SessionID]
		if !ok {
			return nil, fmt.Errorf("No active session matches ID %q", sel.SessionID)
		}
		return ls, nil
	}
	if sel.Repo != "" {
		abs, _ := filepath.Abs(sel.Repo)
		var matches []*liveSession
		for _, ls := range d.sessions {
			if filepath.Clean(ls.info.Repo) == filepath.Clean(abs) {
				matches = append(matches, ls)
			}
		}
		if len(matches) == 1 {
			return matches[0], nil
		}
		if len(matches) > 1 {
			return nil, fmt.Errorf("Multiple active sessions match repo %q; specify a session ID", sel.Repo)
		}
		return nil, fmt.Errorf("No active session matches repoRoot %q", sel.Repo)
	}
	if sel.SessionPath != "" {
		abs, _ := filepath.Abs(sel.SessionPath)
		for _, ls := range d.sessions {
			if filepath.Clean(ls.info.Path) == filepath.Clean(abs) {
				return ls, nil
			}
		}
		return nil, fmt.Errorf("No active session matches session path %q", sel.SessionPath)
	}
	if len(d.sessions) == 1 {
		for _, ls := range d.sessions {
			return ls, nil
		}
	}
	return nil, fmt.Errorf("Multiple active sessions match; specify a session ID or --repo")
}

func (d *Daemon) handleWS(w http.ResponseWriter, r *http.Request) {
	if d.token != "" {
		auth := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		if subtle.ConstantTimeCompare([]byte(auth), []byte(d.token)) != 1 {
			http.Error(w, "authentication-required", http.StatusUnauthorized)
			return
		}
	}
	conn, err := d.upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer func() { _ = conn.Close() }()
	conn.SetReadLimit(8 << 20)

	var sessionID string
	defer func() {
		if sessionID != "" {
			d.mu.Lock()
			if ls, ok := d.sessions[sessionID]; ok && ls.conn == conn {
				delete(d.sessions, sessionID)
			}
			d.mu.Unlock()
		}
	}()

	for {
		var msg WSMessage
		if err := conn.ReadJSON(&msg); err != nil {
			return
		}
		switch msg.Type {
		case "register", "state":
			if msg.Session == nil || !config.IsValidSessionID(msg.Session.SessionID) {
				continue
			}
			if sessionID != "" && msg.Session.SessionID != sessionID {
				continue
			}
			sessionID = msg.Session.SessionID
			cp := cloneSessionInfo(msg.Session)
			d.applyIncomingSessionState(cp, conn)
		}
	}
}

func (d *Daemon) applyIncomingSessionState(cp SessionInfo, conn *websocket.Conn) {
	d.mu.Lock()
	defer d.mu.Unlock()
	now := time.Now().UTC()
	// Convert 1-based TUI CurrentHunk to 0-based daemon CurrentHunk consistently.
	if cp.CurrentHunk > 0 {
		cp.CurrentHunk--
	}
	if existing, ok := d.sessions[cp.SessionID]; ok {
		merged := append([]Comment(nil), existing.info.Comments...)
		seenID := make(map[string]bool, len(merged))
		for _, c := range merged {
			if c.ID != "" {
				seenID[c.ID] = true
			}
		}
		for _, inc := range cp.Comments {
			if inc.Kind == "user" && (inc.ID == "" || !seenID[inc.ID]) {
				if inc.ID != "" {
					seenID[inc.ID] = true
				}
				merged = append(merged, inc)
			}
		}
		cp.Comments = merged
		cp.Highlights = append([]Highlight(nil), existing.info.Highlights...)
		// Preserve daemon-tracked CurrentLine while staying on the same file when TUI sends 0.
		if cp.CurrentLine == 0 && cp.CurrentFile != "" && cp.CurrentFile == existing.info.CurrentFile {
			cp.CurrentLine = existing.info.CurrentLine
		}
		// Preserve preloaded patches for files not re-transmitted in lightweight state updates.
		if len(existing.info.Files) > 0 && len(cp.Files) > 0 {
			patchByPath := make(map[string]string, len(existing.info.Files))
			for _, ef := range existing.info.Files {
				if ef.Patch != "" {
					patchByPath[ef.Path] = ef.Patch
				}
			}
			for i := range cp.Files {
				if cp.Files[i].Patch == "" {
					cp.Files[i].Patch = patchByPath[cp.Files[i].Path]
				}
			}
		}
		cp.ConnectedAt = existing.info.ConnectedAt
		cp.LastSeenAt = now
		existing.info = &cp
		if conn != nil {
			existing.conn = conn
		}
	} else {
		cp.ConnectedAt = now
		cp.LastSeenAt = now
		d.sessions[cp.SessionID] = &liveSession{info: &cp, conn: conn}
	}
}

func stepCommentLocked(info *SessionInfo, forward bool) (Comment, bool) {
	if info == nil || len(info.Comments) == 0 {
		return Comment{}, false
	}
	fileOrder := make(map[string]int, len(info.Files))
	for i, f := range info.Files {
		fileOrder[f.Path] = i
	}
	ordered := append([]Comment(nil), info.Comments...)
	sort.SliceStable(ordered, func(i, j int) bool {
		fi, okI := fileOrder[ordered[i].FilePath]
		if !okI {
			fi = len(info.Files)
		}
		fj, okJ := fileOrder[ordered[j].FilePath]
		if !okJ {
			fj = len(info.Files)
		}
		if fi != fj {
			return fi < fj
		}
		if ordered[i].Line != ordered[j].Line {
			return ordered[i].Line < ordered[j].Line
		}
		return ordered[i].ID < ordered[j].ID
	})

	curIdx := -1
	if info.CurrentFile != "" {
		for i, c := range ordered {
			if c.FilePath == info.CurrentFile && c.Line == info.CurrentLine {
				curIdx = i
			}
		}
	}
	if curIdx < 0 {
		if forward {
			return ordered[0], true
		}
		return ordered[len(ordered)-1], true
	}
	if forward {
		return ordered[(curIdx+1)%len(ordered)], true
	}
	return ordered[(curIdx-1+len(ordered))%len(ordered)], true
}

func lookupHunk(info *SessionInfo, filePath string, hunkIdx int) (HunkSummary, bool) {
	for _, f := range info.Files {
		if f.Path == filePath || f.OldPath == filePath {
			if hunkIdx >= 0 && hunkIdx < len(f.Hunks) {
				return f.Hunks[hunkIdx], true
			}
			return HunkSummary{}, false
		}
	}
	return HunkSummary{}, false
}

func findHunkForLine(info *SessionInfo, filePath, side string, line int) int {
	if line <= 0 {
		return -1
	}
	for _, f := range info.Files {
		if f.Path != filePath && f.OldPath != filePath {
			continue
		}
		for i, h := range f.Hunks {
			start, count := h.NewStart, h.NewCount
			if side == "old" {
				start, count = h.OldStart, h.OldCount
			}
			if count == 0 {
				count = 1
			}
			if line >= start && line < start+count {
				return i
			}
		}
	}
	return -1
}

func resolveNearestExistingRealPath(absTarget string) string {
	cur := filepath.Clean(absTarget)
	var tail []string
	for {
		if real, err := filepath.EvalSymlinks(cur); err == nil {
			for i := len(tail) - 1; i >= 0; i-- {
				real = filepath.Join(real, tail[i])
			}
			return real
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return filepath.Clean(absTarget)
		}
		tail = append(tail, filepath.Base(cur))
		cur = parent
	}
}

func stripMagicPathspecPrefix(ps string) string {
	if !strings.HasPrefix(ps, ":") {
		return ps
	}
	rest := ps[1:]
	if strings.HasPrefix(rest, "(") {
		if closeIdx := strings.IndexByte(rest, ')'); closeIdx >= 0 {
			return rest[closeIdx+1:]
		}
		return ""
	}
	return strings.TrimLeft(rest, "!^/")
}

func validateReloadPaths(sessionRoot, sourcePath string, args []string) error {
	if strings.TrimSpace(sessionRoot) == "" {
		return fmt.Errorf("reload refused: session has no repository root")
	}
	absRoot, err := filepath.Abs(sessionRoot)
	if err != nil {
		return fmt.Errorf("invalid session root %q: %w", sessionRoot, err)
	}
	absRoot = resolveNearestExistingRealPath(absRoot)

	check := func(target string) error {
		if target == "" {
			return nil
		}
		absT := target
		if !filepath.IsAbs(absT) {
			absT = filepath.Join(absRoot, absT)
		}
		absT = resolveNearestExistingRealPath(absT)
		rel, err := filepath.Rel(absRoot, absT)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return fmt.Errorf("reload path %q is outside the initial gdiff root %q", target, sessionRoot)
		}
		return nil
	}
	if err := check(sourcePath); err != nil {
		return err
	}
	if len(args) == 0 {
		return nil
	}
	cmd := args[0]
	if cmd != "diff" && cmd != "show" {
		return fmt.Errorf("unsupported reload command %q (expected diff or show)", cmd)
	}
	rest := args[1:]
	var flagPart, pathspecs []string
	for i, a := range rest {
		if a == "--" {
			flagPart = rest[:i]
			pathspecs = rest[i+1:]
			break
		}
	}
	if flagPart == nil {
		flagPart = rest
	}
	var pos []string
	filesMode := false
	for i := 0; i < len(flagPart); i++ {
		f := flagPart[i]
		switch {
		case f == "--files":
			filesMode = true
		case f == "--mode" && i+1 < len(flagPart):
			i++
		case !strings.HasPrefix(f, "-"):
			pos = append(pos, f)
		}
	}
	if filesMode || cmd == "patch" || cmd == "difftool" {
		if filesMode && len(pos) < 2 {
			return fmt.Errorf("reload --files requires two paths inside %q", sessionRoot)
		}
		for _, p := range pos {
			if err := check(p); err != nil {
				return err
			}
		}
	}
	for _, ps := range pathspecs {
		cand := stripMagicPathspecPrefix(ps)
		if cand != "" {
			if err := check(cand); err != nil {
				return err
			}
		}
	}
	return nil
}

func hasFile(info *SessionInfo, path string) bool {
	if path == "" || info == nil || len(info.Files) == 0 {
		return false
	}
	for _, f := range info.Files {
		if f.Path == path || f.OldPath == path {
			return true
		}
	}
	return false
}

func maxVal(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// OpenBrowser launches the system default browser for an http/https rawURL and reaps the child.
func OpenBrowser(rawURL string) error {
	rawURL = strings.TrimSpace(rawURL)
	if rawURL == "" || strings.HasPrefix(rawURL, "-") {
		return fmt.Errorf("invalid browser URL %q", rawURL)
	}
	for i := range len(rawURL) {
		if rawURL[i] < 0x20 || rawURL[i] == 0x7f {
			return fmt.Errorf("invalid control byte in browser URL")
		}
	}
	u, err := url.Parse(rawURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return fmt.Errorf("browser URL must be http:// or https:// with a non-empty host")
	}
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", rawURL)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", rawURL)
	default:
		cmd = exec.Command("xdg-open", rawURL)
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}
