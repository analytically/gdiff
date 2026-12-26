package tui

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

const (
	hotReloadStateEnv  = "GDIFF_HOT_RELOAD_STATE"
	hotReloadPollEvery = time.Second
)

var errHotReload = errors.New("hot reload requested")

type hotReloadEvent struct {
	when time.Time
}

func (e *hotReloadEvent) When() time.Time { return e.when }

type reloadState struct {
	CommitsMode         bool     `json:"commits_mode,omitempty"`
	CommitHash          string   `json:"commit_hash,omitempty"`
	CommitsCursor       int      `json:"commits_cursor,omitempty"`
	CommitsScroll       int      `json:"commits_scroll,omitempty"`
	CommitsManualScroll bool     `json:"commits_manual_scroll,omitempty"`
	CommitHdrCustomRows int      `json:"commit_hdr_custom_rows,omitempty"`
	CommitHdrScroll     int      `json:"commit_hdr_scroll,omitempty"`
	SidebarCustomW      int      `json:"sidebar_custom_w,omitempty"`
	SidebarCursor       int      `json:"sidebar_cursor,omitempty"`
	SidebarScroll       int      `json:"sidebar_scroll,omitempty"`
	FocusSidebar        *bool    `json:"focus_sidebar,omitempty"`
	FilePath            string   `json:"file_path,omitempty"`
	LocalOffset         int      `json:"local_offset,omitempty"`
	ScrollY             int      `json:"scroll_y,omitempty"`
	ScrollX             int      `json:"scroll_x,omitempty"`
	SidebarFilter       string   `json:"sidebar_filter,omitempty"`
	Structural          bool     `json:"structural,omitempty"`
	IgnoreComments      bool     `json:"ignore_comments,omitempty"`
	UnreadCommits       []string `json:"unread_commits,omitempty"`
}

func cleanExecutablePath(path string) string {
	return strings.TrimSuffix(path, " (deleted)")
}

func resolveExecutablePath() string {
	if exe, err := os.Executable(); err == nil && exe != "" {
		p := cleanExecutablePath(exe)
		if abs, aerr := filepath.Abs(p); aerr == nil {
			p = abs
		}
		if p != "" {
			return p
		}
	}
	if len(os.Args) > 0 && os.Args[0] != "" {
		if lp, err := exec.LookPath(os.Args[0]); err == nil && lp != "" {
			if abs, aerr := filepath.Abs(lp); aerr == nil {
				return abs
			}
			return lp
		}
	}
	return ""
}

func (a *App) captureReloadState() reloadState {
	focus := a.focusSidebar
	st := reloadState{
		CommitsMode:         a.showCommitsSidebar,
		CommitHash:          a.commitHash,
		CommitsCursor:       a.commitsCursor,
		CommitsScroll:       a.commitsScroll,
		CommitsManualScroll: a.commitsManualScroll,
		CommitHdrCustomRows: a.commitHdrCustomRows,
		CommitHdrScroll:     a.commitHdrScroll,
		SidebarCustomW:      a.sidebarCustomW,
		SidebarCursor:       a.sidebarCursor,
		SidebarScroll:       a.sidebarScroll,
		FocusSidebar:        &focus,
		ScrollY:             a.scrollY,
		ScrollX:             a.scrollX,
		SidebarFilter:       a.sidebarFilter,
		Structural:          a.opts.Structural,
		IgnoreComments:      a.opts.IgnoreComments,
	}
	if len(a.slots) > 0 && len(a.layout.offsets) > 0 {
		cur := a.activeFileIdx()
		if cur >= 0 && cur < len(a.slots) && cur < len(a.layout.offsets) {
			st.FilePath = a.slots[cur].entry.Path
			st.LocalOffset = a.scrollY - (a.streamCommitHeaderHeight() + a.layout.offsets[cur])
		}
	}
	if len(a.unreadCommits) > 0 {
		st.UnreadCommits = make([]string, 0, len(a.unreadCommits))
		for h, unread := range a.unreadCommits {
			if unread {
				st.UnreadCommits = append(st.UnreadCommits, h)
			}
		}
	}
	return st
}

func writeReloadState(st reloadState) (string, error) {
	data, err := json.Marshal(st)
	if err != nil {
		return "", err
	}
	f, err := os.CreateTemp("", "gdiff-hotreload-*.json")
	if err != nil {
		return "", err
	}
	path := f.Name()
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		_ = os.Remove(path)
		return "", err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(path)
		return "", err
	}
	return path, nil
}

func consumeReloadState() *reloadState {
	path := strings.TrimSpace(os.Getenv(hotReloadStateEnv))
	if path == "" {
		return nil
	}
	_ = os.Unsetenv(hotReloadStateEnv)
	defer func() { _ = os.Remove(path) }()
	const maxReloadBytes = 2 << 20
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxReloadBytes {
		return nil
	}
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(io.LimitReader(f, maxReloadBytes+1))
	if err != nil || len(data) > maxReloadBytes {
		return nil
	}
	var st reloadState
	if err := json.Unmarshal(data, &st); err != nil {
		return nil
	}
	return &st
}

func envWithReloadState(base []string, statePath string) []string {
	prefix := hotReloadStateEnv + "="
	out := make([]string, 0, len(base)+1)
	for _, kv := range base {
		if strings.HasPrefix(kv, prefix) {
			continue
		}
		out = append(out, kv)
	}
	if statePath != "" {
		out = append(out, prefix+statePath)
	}
	return out
}

func isExecutableFile(fi os.FileInfo) bool {
	return fi != nil && !fi.IsDir() && fi.Size() > 0 && fi.Mode()&0o111 != 0
}

func (a *App) applyReloadState(st *reloadState) {
	if st == nil {
		return
	}
	a.sidebarFilter = st.SidebarFilter
	a.filterDirty = true
	a.commitFilterDirty = true
	a.commitHdrCustomRows = st.CommitHdrCustomRows
	a.commitHdrScroll = st.CommitHdrScroll
	a.sidebarCustomW = st.SidebarCustomW
	a.sidebarCursor = st.SidebarCursor
	a.sidebarScroll = st.SidebarScroll
	a.scrollY = st.ScrollY
	a.scrollX = st.ScrollX
	a.opts.Structural = st.Structural
	a.opts.IgnoreComments = st.IgnoreComments
	if st.FocusSidebar != nil {
		a.focusSidebar = *st.FocusSidebar
	}
	if len(st.UnreadCommits) > 0 {
		a.unreadCommits = make(map[string]bool, len(st.UnreadCommits))
		for _, h := range st.UnreadCommits {
			a.unreadCommits[h] = true
		}
	}
	if st.CommitsMode && a.opts.RepoDir != "" {
		a.opts.CommitsMode = true
		a.setCommitsSidebarWithAnchor(true, false, st.CommitHash)
		// Restore anchor and scroll/focus AFTER setCommitsSidebarWithAnchor, which resets them.
		a.commitsCursor = st.CommitsCursor
		a.commitsScroll = st.CommitsScroll
		a.commitsManualScroll = st.CommitsManualScroll
		if st.FocusSidebar != nil {
			a.focusSidebar = *st.FocusSidebar
		}
		a.commitRestore = commitViewAnchor{
			active:        true,
			hash:          st.CommitHash,
			prevCursor:    st.CommitsCursor,
			prevListScrl:  st.CommitsScroll,
			prevManual:    st.CommitsManualScroll,
			filePath:      st.FilePath,
			localOffset:   st.LocalOffset,
			scrollY:       st.ScrollY,
			scrollX:       st.ScrollX,
			hdrScroll:     st.CommitHdrScroll,
			sidebarCursor: st.SidebarCursor,
			sidebarScroll: st.SidebarScroll,
		}
	}
	a.statusMsg = "reloaded"
}

func (a *App) startHotReloadWatcher(ctx context.Context) {
	if a.screen == nil {
		return
	}
	binPath := resolveExecutablePath()
	if binPath == "" {
		return
	}
	a.hotReloadBinPath = binPath
	initStat, _ := os.Stat(binPath)
	initID := fileIdentityOf(initStat)
	screen := a.screen
	a.wg.Add(1)
	go func() {
		defer a.wg.Done()
		sigCh, stopSig := notifyHotReloadSignal()
		defer stopSig()
		t := time.NewTicker(hotReloadPollEvery)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-sigCh:
				_ = screen.PostEvent(&hotReloadEvent{when: time.Now()})
				return
			case now := <-t.C:
				fi, err := os.Stat(binPath)
				if err != nil || !isExecutableFile(fi) {
					continue
				}
				if fileIdentityChanged(initID, fileIdentityOf(fi)) {
					_ = screen.PostEvent(&hotReloadEvent{when: now})
					return
				}
			}
		}
	}()
}
