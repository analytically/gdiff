package tui

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/analytically/gdiff/agent/session"
	"github.com/analytically/gdiff/core/changeset"
	"github.com/analytically/gdiff/core/version"
	"github.com/analytically/gdiff/vcs/git"
)

// RunWeb serves a review in the browser (`--web`) using the embedded review page server.
func RunWeb(ctx context.Context, opts changeset.Options) error {
	entries, err := git.LoadIndex(ctx, opts)
	if err != nil {
		return err
	}
	cfg, err := session.ResolveConfig()
	if err != nil {
		return err
	}
	tok, err := session.LoadOrCreateToken()
	if err != nil {
		return err
	}

	files := make([]session.FileSummary, len(entries))
	for i, e := range entries {
		files[i] = session.FileSummary{
			Path:    e.Path,
			OldPath: e.OldPath,
			Status:  e.Status.Code(),
			Added:   e.Added,
			Deleted: e.Deleted,
			Binary:  e.Binary,
		}
		if i < 64 && !e.Binary {
			if raw := loadRawPatchText(ctx, opts, e); raw != "" {
				files[i].Patch = raw
			}
		}
	}

	notes := loadAgentContextNotes(opts.AgentContextPath)
	comments := make([]session.Comment, 0, len(notes))
	for i, n := range notes {
		comments = append(comments, session.Comment{
			ID:        fmt.Sprintf("sidecar-%d", i+1),
			FilePath:  n.FilePath,
			Side:      n.Side,
			Line:      n.Line,
			Hunk:      n.Hunk,
			Summary:   n.Summary,
			Rationale: n.Rationale,
			Markup:    n.Markup,
			Author:    n.Author,
			Kind:      "agent",
			CreatedAt: time.Now().UTC(),
		})
	}

	sessionID := fmt.Sprintf("web-%d", time.Now().UnixNano())
	cwd, _ := os.Getwd()
	repo := opts.RepoDir
	if repo == "" {
		repo = cwd
	}
	info := &session.SessionInfo{
		SessionID: sessionID,
		Path:      cwd,
		Repo:      repo,
		Source:    opts.Label,
		Title:     opts.Label,
		Files:     files,
		Comments:  comments,
	}
	if opts.Experimental {
		info.ExperimentalFeatures = []string{"stml"}
		info.NoteMarkupWidth = 56
	}

	// If the configured daemon host:port is already bound (e.g. by a background daemon or live TUI),
	// fall back to an ephemeral port on cfg.Host so `gdiff --web` never fails or overwrites daemon.pid.
	bindHost := cfg.Host
	if bindHost == "" {
		bindHost = "127.0.0.1"
	}
	if probe, err := net.Listen("tcp", net.JoinHostPort(bindHost, strconv.Itoa(cfg.Port))); err == nil {
		_ = probe.Close()
	} else if eph, err2 := net.Listen("tcp", net.JoinHostPort(bindHost, "0")); err2 == nil {
		p := eph.Addr().(*net.TCPAddr).Port
		_ = eph.Close()
		urlHost := bindHost
		if ip := net.ParseIP(bindHost); ip != nil && ip.To4() == nil {
			urlHost = "[" + bindHost + "]"
		}
		cfg.Port = p
		cfg.HTTPOrigin = fmt.Sprintf("http://%s:%d", urlHost, p)
		cfg.WSOrigin = fmt.Sprintf("ws://%s:%d", urlHost, p)
	}

	d := session.NewDaemon(cfg, tok)
	d.SetManagePIDFile(false)
	d.RegisterStatic(info)
	revURL := d.ReviewURL(sessionID)
	fmt.Println(revURL)
	if !opts.NoOpen {
		_ = session.OpenBrowser(revURL)
	}
	_ = version.Version
	return d.Serve(ctx)
}

func loadRawPatchText(ctx context.Context, opts changeset.Options, e changeset.FileEntry) string {
	fd := git.LoadFileDiff(ctx, opts, e)
	if !fd.Loaded || fd.Binary || fd.Skipped || len(fd.Hunks) == 0 {
		return ""
	}
	var out string
	for _, h := range fd.Hunks {
		out += h.Header + "\n"
		for _, ln := range h.Lines {
			switch ln.Kind {
			case changeset.LineAdd:
				out += "+" + ln.Text + "\n"
			case changeset.LineDelete:
				out += "-" + ln.Text + "\n"
			default:
				out += " " + ln.Text + "\n"
			}
		}
	}
	return out
}

func loadAgentContextNotes(path string) []changeset.Note {
	if path == "" {
		return nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var list []changeset.Note
	if json.Unmarshal(data, &list) == nil {
		return list
	}
	var wrapped struct {
		Notes    []changeset.Note `json:"notes"`
		Comments []changeset.Note `json:"comments"`
	}
	if json.Unmarshal(data, &wrapped) == nil {
		if len(wrapped.Notes) > 0 {
			return wrapped.Notes
		}
		return wrapped.Comments
	}
	return nil
}

// buildSessionSnapshot constructs a SessionInfo snapshot for live daemon registration.
func (a *App) buildSessionSnapshot(sessionID string) session.SessionInfo {
	cwd, _ := os.Getwd()
	repo := a.opts.RepoDir
	if repo == "" {
		repo = cwd
	}
	repo, _ = filepath.Abs(repo)
	cwd, _ = filepath.Abs(cwd)

	files := make([]session.FileSummary, len(a.slots))
	for i := range a.slots {
		e := a.slots[i].entry
		fs := session.FileSummary{
			Path:    e.Path,
			OldPath: e.OldPath,
			Status:  e.Status.Code(),
			Added:   e.Added,
			Deleted: e.Deleted,
			Binary:  e.Binary,
		}
		if a.slots[i].diff != nil {
			for hi, h := range a.slots[i].diff.Hunks {
				firstSide, firstLine := "", 0
				for _, ln := range h.Lines {
					if ln.Kind == changeset.LineAdd {
						firstSide, firstLine = "new", ln.NewNum
						break
					}
				}
				if firstLine == 0 {
					for _, ln := range h.Lines {
						if ln.Kind == changeset.LineDelete {
							firstSide, firstLine = "old", ln.OldNum
							break
						}
					}
				}
				fs.Hunks = append(fs.Hunks, session.HunkSummary{
					Number:           hi + 1,
					Header:           h.Header,
					OldStart:         h.OldStart,
					OldCount:         h.OldCount,
					NewStart:         h.NewStart,
					NewCount:         h.NewCount,
					FirstChangedSide: firstSide,
					FirstChangedLine: firstLine,
				})
			}
			// Populate Patch for loaded text files (up to 64 files) so `session review --include-patch`
			// and `/review/<id>` render actual diff hunks for live TUI sessions.
			if i < 64 && !e.Binary && a.slots[i].diff.Loaded && len(a.slots[i].diff.Hunks) > 0 {
				var pb strings.Builder
				for _, h := range a.slots[i].diff.Hunks {
					pb.WriteString(h.Header)
					pb.WriteByte('\n')
					for _, ln := range h.Lines {
						switch ln.Kind {
						case changeset.LineAdd:
							pb.WriteByte('+')
						case changeset.LineDelete:
							pb.WriteByte('-')
						default:
							pb.WriteByte(' ')
						}
						pb.WriteString(ln.Text)
						pb.WriteByte('\n')
					}
				}
				fs.Patch = pb.String()
			}
		}
		files[i] = fs
	}

	curFile := ""
	if cur := a.activeFileIdx(); cur >= 0 && cur < len(a.slots) {
		curFile = a.slots[cur].entry.Path
	}
	inputKind := "diff"
	switch a.opts.Source {
	case changeset.SourceShow:
		inputKind = "show"
	case changeset.SourcePatch:
		inputKind = "patch"
	}
	comments := make([]session.Comment, 0, len(a.notes))
	for i, n := range a.notes {
		id := n.ID
		if id == "" {
			id = fmt.Sprintf("note-%d", i+1)
		}
		kind := n.Kind
		if kind == "" {
			kind = "agent"
		}
		comments = append(comments, session.Comment{
			ID:        id,
			FilePath:  n.FilePath,
			Side:      n.Side,
			Line:      n.Line,
			Hunk:      n.Hunk,
			Summary:   n.Summary,
			Rationale: n.Rationale,
			Markup:    n.Markup,
			Author:    n.Author,
			Kind:      kind,
		})
	}
	curHunk := 0
	if len(a.slots) > 0 && a.selectedHunk >= 0 {
		curHunk = a.selectedHunk + 1
	}
	info := session.SessionInfo{
		SessionID:       sessionID,
		Path:            cwd,
		Repo:            repo,
		Source:          a.opts.Label,
		InputKind:       inputKind,
		Title:           a.opts.Label,
		CurrentFile:     curFile,
		CurrentHunk:     curHunk,
		CurrentLine:     a.currentLine,
		ShowAgentNotes:  a.opts.AgentNotes,
		NoteMarkupWidth: 56,
		Files:           files,
		Comments:        comments,
	}
	if a.opts.Experimental {
		info.ExperimentalFeatures = []string{"stml"}
	}
	return info
}
