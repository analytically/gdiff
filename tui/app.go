// Package tui implements the interactive terminal diff and commit review interface.
package tui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/analytically/gdiff/agent/acp"
	"github.com/analytically/gdiff/agent/agents"
	"github.com/analytically/gdiff/agent/session"
	"github.com/analytically/gdiff/core/changeset"
	"github.com/analytically/gdiff/core/config"
	"github.com/analytically/gdiff/core/diag"
	"github.com/analytically/gdiff/core/linguist"
	"github.com/analytically/gdiff/core/theme"
	"github.com/analytically/gdiff/diff"
	"github.com/analytically/gdiff/diff/coverage"
	"github.com/analytically/gdiff/diff/highlight"
	"github.com/analytically/gdiff/diff/proofs"
	"github.com/analytically/gdiff/diff/search"
	"github.com/analytically/gdiff/vcs/git"
	"github.com/analytically/gdiff/vcs/reviewlog"
	"github.com/analytically/gdiff/vcs/watch"
	"github.com/gdamore/tcell/v2"
	"golang.org/x/term"
)

type inputMode byte

const (
	inputNone inputMode = iota
	inputFilter
	inputNote
)

type workerJob struct {
	idx   int
	entry changeset.FileEntry
}

type patchLoadedEvent struct {
	when       time.Time
	gen        uint64
	idx        int
	diff       changeset.FileDiff
	totalLines int
}

func (e *patchLoadedEvent) When() time.Time { return e.when }

type watchFiredEvent struct {
	when time.Time
	ev   watch.Event
}

func (e *watchFiredEvent) When() time.Time { return e.when }

type indexRefreshedEvent struct {
	when      time.Time
	gen       uint64
	fromWatch bool
	seq       uint64
	next      *changeset.Options
	meta      *git.CommitMeta
	showRef   string
	entries   []changeset.FileEntry
	err       error
}

func (e *indexRefreshedEvent) When() time.Time { return e.when }

type sessionCmdEvent struct {
	when time.Time
	req  session.Request
}

func (e *sessionCmdEvent) When() time.Time { return e.when }

// App coordinates the lazy diff loader, watcher, highlighter, and tcell UI loop.
type App struct {
	opts   changeset.Options
	theme  Theme
	hl     *highlight.Highlighter
	screen tcell.Screen

	width  int
	height int

	slots        []fileSlot
	pathIndex    map[string]int
	layout       layoutIndex
	loadedCount  int
	totalAdded   int
	totalDeleted int
	generation   uint64
	refreshSeq   uint64
	showRef      string // symbolic target for manual reloads of an otherwise pinned review

	scrollY             int
	scrollX             int
	scrollCur           float64
	scrollVel           float64
	scrollOrigin        float64
	scrollStartVel      float64
	scrollTarget        float64
	scrollElapsed       float64
	scrollDuration      float64
	scrollLastTime      time.Time
	scrollLastWheelTime time.Time
	scrollWheelDir      int
	scrollWheelStreak   int
	lastJumpKey         rune
	lastJumpTime        time.Time
	momentumSidebar     bool
	momentumActive      bool
	darwinWheelOverride *bool
	wheelAxis           uint8
	wheelAxisLastAt     time.Time
	wheelCrossStreak    int
	wheelTailDir        int
	wheelTailAt         time.Time
	wheelMutedUntil     time.Time
	showSidebar         bool
	focusSidebar        bool
	sidebarCursor       int
	sidebarScroll       int
	sidebarCollapsed    bool
	sidebarCustomW      int
	prevSidebarW        int
	lastSidebarClick    time.Time
	draggingSidebar     bool
	sidebarManualScroll bool
	sidebarFilter       string
	filterStartScrollY  int
	collapsedDirs       map[string]bool
	filteredCache       []int
	filterDirty         bool
	sidebarRowsCache    []sidebarRow
	sidebarFileToRow    map[int]int
	sidebarTreeMode     bool
	sidebarRowsDirty    bool
	gitAttrs            *linguist.Attributes
	gitAttrsLoaded      bool
	commitForceReload   bool

	showHelp                 bool
	showPalette              bool
	paletteBuf               string
	paletteIdx               int
	paletteBox               [4]int
	paletteStart             int
	showAgentPicker          bool
	agentSessions            []agents.Session
	agentFilter              string
	agentCursor              int
	agentKind                sendPayloadKind
	agentMessage             string
	agentEditMsg             bool
	agentBox                 [4]int
	agentTabHits             [3][3]int // [i] = {startX, endX, kind}
	agentRowHits             []agentRowHit
	showSearchModal          bool
	searchScope              search.Scope
	searchBuf                string
	searchMatches            []search.Match
	searchCursor             int
	searchScroll             int
	searchBackend            string
	searchSeq                uint64
	searchCancel             context.CancelFunc
	peekOpen                 bool
	peekFile                 string
	peekLine                 int
	peekLines                []string
	peekScroll               int
	peekScrollX              int
	peekBox                  [4]int
	peekCache                map[string][]string
	activeMenu               menuID
	menuCursor               int
	menuScroll               int
	menuFollowCursor         bool
	lastMenuWheelAt          time.Time
	lastMenuWheelDir         int
	lastCtrlCAt              time.Time
	menuBox                  [4]int
	quitRequested            bool
	themePreviewOrig         string
	themePreviewActive       bool
	omarchyGen               string
	omarchyCancel            context.CancelFunc
	inputMode                inputMode
	inputBuf                 string
	searchQuery              string
	statusMsg                string
	statusMsgLast            string
	statusMsgAt              time.Time
	notes                    []changeset.Note
	highlights               []session.Highlight
	cov                      *coverage.Profile
	showCoverage             bool
	proofs                   *proofs.Manifest
	movedLines               map[diff.MovedLineKey]bool
	movedBlocks              []diff.MovedBlock
	showMoved                bool
	renderingCursor          bool
	activeMDSlot             *fileSlot
	activeMDHunkIdx          int
	activeMDLineIdx          int
	activeMDSplit            bool
	activeMDSplitOld         bool
	activeMDIsGap            bool
	activeLexState           highlight.LexState
	activeOldLexState        highlight.LexState
	activeNewLexState        highlight.LexState
	activeMDSplitNum         int
	activeMDRendered         bool
	gapHits                  []gapHit
	linkHits                 []linkHit
	fileActionHits           []fileActionHit
	fileBarHits              []fileBarHit
	ghRepoBaseChecked        bool
	ghRepoBase               string
	blameHits                []blameHit
	ctxMenuOpen              bool
	ctxMenuX                 int
	ctxMenuY                 int
	ctxMenuItems             []menuItem
	ctxMenuCursor            int
	ctxMenuBox               [4]int
	hoveredMenu              menuID
	themeSubOpen             bool
	themeSubBox              [4]int
	themeSubCursor           int
	themeSubScroll           int
	themeSubFollowCursor     bool
	modePillHits             []modePillHit
	astBtnHit                [2]int
	footerModeHit            [2]int
	footerMDHit              [2]int
	footerHelpHit            [2]int
	presetEffortOverrides    map[string]string
	agentSendOpts            agents.SendOptions
	agentRespOpen            bool
	agentRespLoading         bool
	agentRespAnchored        bool
	agentRespAnchor          inlineAgentAnchor
	pendingAgentAnchor       inlineAgentAnchor
	agentRespInlineSlot      int
	agentRespGen             uint64
	agentRespCancel          context.CancelFunc
	agentRespTitle           string
	agentRespExtractedTitle  string
	agentRespBody            string
	agentRespScroll          int
	agentRespAutoFollow      bool
	agentRespAnchorY         int
	agentRespLastScrollY     int
	agentRespBox             [4]int
	agentRespBtns            []agentRespBtnHit
	agentDrawerCustomH       int
	prevAgentDrawerH         int
	agentDrawerCollapsed     bool
	draggingAgentDrawer      bool
	lastAgentDrawerClick     time.Time
	pendingAgentDocked       bool
	persistedAgentCards      []persistedAgentCard
	persistedCardLinesCache  map[string]cachedCardLines
	agentRespCtx             agentRespContext
	agentRespCacheBody       string
	agentRespCacheLoading    bool
	agentRespCacheW          int
	agentRespCacheSig        string
	agentRespStreamBase      string
	agentRespStreamBuf       string
	agentRespThought         string
	agentRespThoughtExpanded bool
	agentRespToolCalls       []agyToolCall
	agentRespStartedAt       time.Time
	agentRespSpinnerFrame    int
	acpMu                    sync.Mutex
	acpClient                *acp.Client
	acpSessionID             string
	acpSpawnAgent            string
	acpSpawnSandbox          bool
	acpEffectiveMode         string
	acpActiveGen             uint64
	acpTurnGen               uint64
	acpTurnDone              <-chan struct{}
	acpTurnText              *strings.Builder
	commitAgentStates        map[string]commitAgentState
	acpCommands              []acp.CommandInfo
	acpPermReq               *acpPermEvent
	acpCommand               string
	acpArgs                  []string
	acpDisableFallback       bool
	agentRespCacheLines      []styledRespLine
	modelVerbosity           string
	lastBlameClickTime       time.Time
	lastBlameClickY          int
	lastBlameClickAuth       string
	lastFileClickTime        time.Time
	lastFileClickIdx         int
	lastFileClickArea        byte
	fileClickBtnDown         bool
	sidebarBtnDown           bool
	hasMousePos              bool
	lastMouseX               int
	lastMouseY               int
	lastMouseBtns            tcell.ButtonMask
	pdfTempDir               string
	filterClearHit           [2]int
	findPillOpenHit          [2]int
	findPillPrevHit          [2]int
	findPillNextHit          [2]int
	findPillClearHit         [2]int
	draggingScrollbar        bool
	scrollbarGrabOffset      int
	scrollbarLastY           int
	reviews                  *reviewlog.Store
	commitMeta               *git.CommitMeta
	commitHash               string
	commitShort              string
	commitIDHit              [2]int
	commitCopyHit            [2]int
	lastCommitIDClickTime    time.Time
	commitIDBtnDown          bool
	fileTypeSummary          string
	fileTypeItems            []fileTypeCount
	fileTypeOther            int
	selectedHunk             int
	currentLine              int
	termCaps                 termCaps
	lastTitleLabel           string
	lastTitleFiles           int
	sysStats                 sysStats
	pendingReloadState       string
	hotReloadBinPath         string
	searchBox                [4]int
	searchTabHits            [3]searchTabHit
	searchRowHits            []searchRowHit
	searchDiffCacheKey       string
	searchDiffCache          map[string]changeset.FileDiff
	searchCommitMetaCache    map[string]git.CommitMeta
	findPboard               findPasteboardBridge
	findPollInterval         time.Duration
	termFocused              bool
	findFocusLatched         bool
	liveFindSeq              uint64
	liveFindCancel           context.CancelFunc
	findQuery                string
	findMatches              []search.Match
	findCursor               int
	findLoading              bool
	findSessionActive        bool
	findUserScrolled         bool
	findOriginScrollY        int
	lastFindJumpY            int
	hasLastFindJump          bool
	showCommitsSidebar       bool
	commits                  []git.CommitMeta
	commitsCursor            int
	commitsRangeAnchor       int
	lastRewriteHead          string
	commitsScroll            int
	commitsManualScroll      bool
	commitsLoading           bool
	commitsListSeq           uint64
	commitsFetchLimit        int
	commitFilterCache        []int
	commitFilterDirty        bool
	commitDayCounts          map[string]int
	commitRemoteCount        int
	commitResolving          bool
	commitResolveQuery       string
	commitResolveCancel      context.CancelFunc
	commitHits               []commitHit
	unreadCommits            map[string]bool
	commitCache              map[string]*cachedCommitReview
	commitCacheOrder         []string
	commitLoadCancel         context.CancelFunc
	commitLoadSeq            uint64
	commitPrefetchSeq        uint64
	commitPromptBuf          string
	commitPromptFocused      bool
	promptCursor             int
	promptHistory            []string
	promptHistIdx            int
	promptHistDraft          string
	promptSlashIdx           int
	promptSlashDismissed     bool
	promptSlashBox           [4]int
	promptAGYOpts            agents.SendOptions
	promptAGYFresh           bool
	promptModelsCache        []string
	promptModelsLoaded       bool
	promptModelsLoading      bool
	promptAgentsCache        []string
	promptAgentsLoaded       bool
	promptAgentsLoading      bool
	commitCardCache          map[string]cachedCommitCard
	commitCardCacheW         int
	commitHdrCacheHash       string
	commitHdrCacheW          int
	commitHdrCacheLines      []string
	commitHdrScroll          int
	commitHdrCollapsed       bool
	commitHdrCustomRows      int
	prevCommitHdrRows        int
	lastCommitHdrClick       time.Time
	draggingCommitHdr        bool
	commitHdrBox             [4]int
	savedReview              *savedReviewState
	pendingDiffAnchor        diffScrollAnchor
	commitRestore            commitViewAnchor
	marqueeHash              string
	marqueeText              string
	marqueeTick              int
	marqueeOffset            int
	marqueeManual            bool
	marqueePaused            bool
	marqueeDragActive        bool
	marqueeDragMoved         bool
	marqueeDragStartX        int
	marqueeDragStartOff      int
	marqueeGap               [2]int
	marqueeActive            bool
	marqueeStop              bool
	menuBarConvTagShown      bool
	activeMDLinks            []lineLink
	activeBlameSlot          *fileSlot
	activeTabW               int
	codeRows                 []renderedCodeRow
	lastVisMaxScrollX        int
	lastVisPaneW             int
	lastVisSplit             bool
	lastVisScrollY           int
	lastVisLayoutSeq         uint64
	lastVisGutterSig         int
	lastVisRendered          bool
	hasRenderedDiff          bool
	sel                      textSelection
	pngCache                 map[string][]byte
	openViewerFn             func(string) error
	nowFn                    func() time.Time
	eventTimeFn              func(tcell.Event) time.Time
	lastAgesSig              string
	sessionID                string
	liveSession              *session.LiveClient
	stateCh                  chan session.SessionInfo
	runCtx                   context.Context

	// Async patch loader state (synchronized under mu; workers never read UI fields directly).
	mu                 sync.Mutex
	workGen            uint64
	workOpts           changeset.Options
	workQueue          []workerJob
	inFlight           map[int]bool
	dirtyInFlight      map[int]bool
	watchIndexInFlight bool
	watchIndexDirty    bool
	watchIndexGen      uint64
	watchIndexOpts     changeset.Options
	watchIndexScreen   tcell.Screen
	reqCh              chan struct{}
	bgSem              chan struct{}
	cancel             context.CancelFunc
	wg                 sync.WaitGroup
}

// New constructs an App for opts.
func New(opts changeset.Options) *App {
	if opts.TabWidth < 1 {
		opts.TabWidth = 4
	}
	if opts.ScrollOff < 0 {
		opts.ScrollOff = 0
	}
	if !opts.NoAgentNotes && !opts.AgentNotes {
		opts.AgentNotes = true
	}
	if !opts.NoItalicComments && !opts.ItalicComments {
		opts.ItalicComments = true
	}
	th := resolveTheme(opts.Theme)
	hl := newThemeHighlighter(th, opts)
	return &App{
		opts:               opts,
		theme:              th,
		hl:                 hl,
		termCaps:           detectTermCaps(),
		showSidebar:        opts.ShowSidebar && !opts.Pager,
		showMoved:          opts.ShowMoved,
		commitsRangeAnchor: -1,
		promptHistIdx:      -1,
		modelVerbosity:     config.LoadPreferences().ModelVerbosity,
		layout:             layoutIndex{fileGap: opts.FileGap, hunkGap: opts.HunkGap, smart: opts.Mode == changeset.ModeSmart},
		pathIndex:          make(map[string]int),
		inFlight:           make(map[int]bool),
		dirtyInFlight:      make(map[int]bool),
		reqCh:              make(chan struct{}, 1),
		bgSem:              make(chan struct{}, 4),
		filterDirty:        true,
		commitFilterDirty:  true,
		sidebarRowsDirty:   true,
		termFocused:        true,
		findFocusLatched:   true,
	}
}

// Run loads the initial file index, opens the terminal screen, and enters the event loop.
func (a *App) Run(ctx context.Context) error {
	if a.opts.Source == changeset.SourceShow {
		meta, err := git.LoadCommitMeta(ctx, a.opts.RepoDir, a.opts.Target)
		if err != nil {
			return err
		}
		a.showRef = a.opts.Target
		if a.showRef == "" {
			a.showRef = "HEAD"
		}
		a.opts.Target = meta.Hash
		a.commitMeta = &meta
		a.commitHash, a.commitShort = meta.Hash, meta.Short
	}
	entries, err := git.LoadIndex(ctx, a.opts)
	if err != nil {
		return err
	}

	stdinFD := int(os.Stdin.Fd())
	var origTermState *term.State
	if term.IsTerminal(stdinFD) {
		origTermState, _ = term.GetState(stdinFD)
	}

	screen, err := tcell.NewScreen()
	if err != nil {
		return err
	}
	if err := screen.Init(); err != nil {
		return err
	}
	screen.EnableMouse()
	screen.EnablePaste()
	screen.EnableFocus()

	activeScreen := screen
	if shouldUseFastScreen(screen) {
		activeScreen = newFastScreen(screen, os.Stdout)
	}
	err = a.RunWithScreen(ctx, activeScreen, entries)
	git.CloseCatFileCaches()
	if errors.Is(err, errHotReload) {
		statePath := a.pendingReloadState
		binPath := a.hotReloadBinPath
		finiScreenBounded(activeScreen, stdinFD, origTermState)
		return execHotReload(binPath, statePath)
	}
	activeScreen.Fini()
	return err
}

func finiScreenBounded(screen tcell.Screen, stdinFD int, origTermState *term.State) {
	if screen == nil {
		return
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		screen.Fini()
	}()
	select {
	case <-done:
	case <-time.After(400 * time.Millisecond):
		_, _ = os.Stdout.WriteString("\x1b]8;;\x07\x1b]9;4;0\x07\x1b[?9001l\x1b[<u\x1b[>4;0m\x1b[?1004l\x1b[?2004l\x1b[?1000l\x1b[?1002l\x1b[?1003l\x1b[?1006l\x1b[?2026l\x1b[0m\x1b[?25h\x1b[?1049l")
		if origTermState != nil && stdinFD >= 0 {
			_ = term.Restore(stdinFD, origTermState)
		}
	}
}

// RunWithScreen runs the viewer loop against an already-initialized tcell.Screen (used by Run and tests).
func (a *App) RunWithScreen(ctx context.Context, screen tcell.Screen, entries []changeset.FileEntry) error {
	a.screen = screen
	a.width, a.height = screen.Size()

	runCtx, cancel := context.WithCancel(ctx)
	a.cancel = cancel
	a.runCtx = runCtx
	defer func() {
		a.cancelLiveFind()
		a.closeACP()
		cancel()
		a.wg.Wait()
		if a.findPboard != nil {
			a.findPboard.Close()
		}
	}()

	a.applyEntries(entries)
	a.loadPersistedAgentCards()
	a.notes = loadAgentContextNotes(a.opts.AgentContextPath)
	if !a.opts.NoCoverage {
		covPath := a.opts.CoveragePath
		if covPath == "" {
			if p, ok := coverage.AutoDiscover(a.opts.RepoDir); ok {
				covPath = p
			}
		}
		if covPath != "" {
			if prof, err := coverage.LoadFile(covPath, a.opts.RepoDir); err == nil {
				a.cov = prof
				a.showCoverage = true
				if a.opts.ShowCoverage != nil {
					a.showCoverage = *a.opts.ShowCoverage
				}
			}
		}
	}
	if !a.opts.NoProofs {
		proofsPath := a.opts.ProofsPath
		if proofsPath == "" {
			if p, ok := proofs.AutoDiscover(a.opts.RepoDir); ok {
				proofsPath = p
			}
		}
		if proofsPath != "" {
			if mf, err := proofs.LoadFile(proofsPath); err == nil {
				a.proofs = mf
			}
		}
	}
	if a.opts.RepoDir != "" {
		if st, err := reviewlog.Open(runCtx, a.opts.RepoDir); err == nil {
			a.reviews = st
		}
	}
	if a.opts.Source == changeset.SourceShow && a.commitMeta == nil {
		if meta, err := git.LoadCommitMeta(runCtx, a.opts.RepoDir, a.opts.Target); err == nil {
			a.mu.Lock()
			a.commitMeta = &meta
			a.commitHash = meta.Hash
			a.commitShort = meta.Short
			a.mu.Unlock()
		}
	} else if a.opts.Source != changeset.SourceShow && a.opts.RepoDir != "" && a.opts.Source != changeset.SourcePatch && a.opts.Source != changeset.SourceFiles {
		ref := "HEAD"
		switch a.opts.Source {
		case changeset.SourceRef:
			if a.opts.Target != "" {
				ref = a.opts.Target
			}
		case changeset.SourceRange:
			if a.opts.To != "" {
				ref = a.opts.To
			}
		}
		if meta, err := git.LoadCommitMeta(runCtx, a.opts.RepoDir, ref); err == nil {
			a.mu.Lock()
			a.commitHash = meta.Hash
			a.commitShort = meta.Short
			a.mu.Unlock()
		}
	}
	a.startWorkers(runCtx)
	if tracksOmarchyTheme(a.opts.Theme) {
		a.omarchyGen = theme.OmarchyGeneration()
		a.ensureOmarchyWatch()
	}
	if a.opts.RepoDir != "" && a.opts.Source != changeset.SourcePatch && a.opts.Source != changeset.SourceFiles {
		a.startWatcher(runCtx, entries)
	}
	if !session.Disabled() {
		a.startLiveSession(runCtx)
		defer func() {
			a.mu.Lock()
			lc := a.liveSession
			a.mu.Unlock()
			if lc != nil {
				lc.Close()
			}
		}()
	}

	a.wg.Add(1)
	go func() {
		defer a.wg.Done()
		<-runCtx.Done()
		_ = screen.PostEvent(tcell.NewEventInterrupt(nil))
	}()
	a.wg.Add(1)
	go func() {
		defer a.wg.Done()
		t := time.NewTicker(5 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-runCtx.Done():
				return
			case now := <-t.C:
				_ = screen.PostEvent(&ageTickEvent{when: now})
			}
		}
	}()
	a.startSysStatsPoller(runCtx)
	a.startHotReloadWatcher(runCtx)
	a.startFindPasteboardWatcher(runCtx)

	if rs := consumeReloadState(); rs != nil {
		a.applyReloadState(rs)
		if !a.showCommitsSidebar {
			a.enqueueVisible()
		}
	} else if a.opts.CommitsMode && !a.showCommitsSidebar && a.opts.RepoDir != "" &&
		a.opts.Source == changeset.SourceWorkingTree && len(a.opts.Pathspecs) == 0 {
		a.setCommitsSidebar(true, false)
	} else {
		a.enqueueVisible()
	}
	a.render()

	for {
		if runCtx.Err() != nil {
			return nil
		}
		ev := a.screen.PollEvent()
		if ev == nil {
			return nil
		}
		dirty := false
		marqueeOnly := false
		commitsOnly := false
		// Drain already-queued scroll/wheel/patch bursts before repainting once.
		for {
			switch e := ev.(type) {
			case *tcell.EventInterrupt:
				if runCtx.Err() != nil {
					return nil
				}
			case *tcell.EventResize:
				a.screen.Sync()
				dirty = true

			case *patchLoadedEvent:
				if e.gen != a.generation || e.idx < 0 || e.idx >= len(a.slots) {
					break
				}
				if e.totalLines > 0 && a.slots[e.idx].totalLines == 0 {
					a.slots[e.idx].totalLines = e.totalLines
				}
				a.onPatchLoaded(e.idx, e.diff)
				dirty = true

			case *indexRefreshedEvent:
				if e.gen != a.generation || (!e.fromWatch && e.seq != a.refreshSeq) {
					break
				}
				if e.err != nil {
					if !e.fromWatch {
						a.statusMsg = "refresh error: " + e.err.Error()
						dirty = true
					}
					break
				}
				if e.fromWatch {
					if a.onWatchIndexRefreshed(e.entries) {
						dirty = true
					}
				} else {
					a.applyManualRefresh(e)
					dirty = true
				}

			case *watchFiredEvent:
				a.onWatchEvent(runCtx, e.ev)

			case *sessionCmdEvent:
				a.onSessionCommand(runCtx, e.req)
				dirty = true

			case *searchResultsEvent:
				if e.seq != a.searchSeq || !a.showSearchModal {
					break
				}
				a.searchMatches = e.matches
				a.searchBackend = e.backend
				if a.searchCursor >= len(a.searchMatches) {
					a.searchCursor = 0
					a.searchScroll = 0
				}
				dirty = true

			case *blameLoadedEvent:
				if e.gen != a.generation || e.idx < 0 || e.idx >= len(a.slots) {
					break
				}
				slot := &a.slots[e.idx]
				slot.blameLoading = false
				if e.blame != nil {
					slot.blame = e.blame
				} else {
					slot.blame = map[int]changeset.BlameLine{}
				}
				if e.oldBlame != nil {
					slot.oldBlame = e.oldBlame
				} else {
					slot.oldBlame = map[int]changeset.BlameLine{}
				}
				dirty = true

			case *structuralLoadedEvent:
				if e.ignoreComments != a.opts.IgnoreComments || e.gen != a.generation {
					break
				}
				a.onStructuralLoaded(e.idx, e.diff, e.ok)
				dirty = true

			case *commitsLoadedEvent:
				a.handleCommitsLoaded(e)
				dirty = true

			case *commitStatsLoadedEvent:
				a.handleCommitStatsLoaded(e)
				dirty = true

			case *commitDiffLoadedEvent:
				if !a.showCommitsSidebar {
					break
				}
				a.mu.Lock()
				stale := e.seq != 0 && e.seq != a.commitLoadSeq
				a.mu.Unlock()
				if stale {
					break
				}
				if a.commitPrefetchSeq == e.seq {
					a.commitPrefetchSeq = 0
				}
				if a.commitsCursor >= 0 && a.commitsCursor < len(a.commits) && a.commits[a.commitsCursor].Hash != e.meta.Hash {
					break
				}
				if e.optSig != "" && e.optSig != a.commitOptionsSig() {
					a.selectCommit(a.commitsCursor)
					break
				}
				if e.err != nil {
					a.statusMsg = "commit diff error: " + e.err.Error()
				} else {
					a.applyLoadedCommit(e.meta, e.entries, e.diffs, e.totalLines...)
				}
				dirty = true

			case *commitLineCountsLoadedEvent:
				if a.handleCommitLineCountsLoaded(e) {
					dirty = true
				}

			case *commitDeferredDiffsEvent:
				if a.handleCommitDeferredDiffs(e) {
					dirty = true
				}

			case *marqueeTickEvent:
				if !a.showCommitsSidebar || a.marqueeText == "" || a.marqueePaused {
					break
				}
				a.marqueeTick++
				marqueeOnly = true

			case *scrollTickEvent:
				if a.onScrollTick(e.when) {
					dirty = true
				}

			case *ageTickEvent:
				now := a.currentNow()
				if a.statusMsg != "" && !a.statusMsgAt.IsZero() && now.Sub(a.statusMsgAt) >= 4*time.Second {
					a.statusMsg = ""
					a.statusMsgLast = ""
					a.statusMsgAt = time.Time{}
					dirty = true
				}
				if a.visibleAgesChanged(now) {
					dirty = true
				}

			case *sysStatsEvent:
				if e.stats != a.sysStats {
					a.sysStats = e.stats
					dirty = true
				}

			case *hotReloadEvent:
				if statePath, werr := writeReloadState(a.captureReloadState()); werr == nil {
					a.pendingReloadState = statePath
				}
				return errHotReload

			case *agentRebaseEvent:
				a.applyAgentRebase(e)
				dirty = true

			case *acpStreamEvent:
				a.handleACPStreamEvent(e)
				dirty = true

			case *agySpinnerTickEvent:
				if e.gen == a.agentRespGen && a.agentRespLoading {
					a.agentRespSpinnerFrame++
					dirty = true
				}

			case *acpPermEvent:
				if a.acpPermReq != nil {
					a.resolvePendingACPPerm(acp.PermissionOutcome{Outcome: "cancelled"})
				}
				a.acpPermReq = e
				dirty = true

			case *agentHandoffEvent:
				a.finishHandoff(e)
				dirty = true

			case *agentResponseEvent:
				if e.gen != a.agentRespGen {
					break
				}
				a.agentRespCancel = nil
				a.agentRespLoading = false
				a.agentRespToolCalls = nil
				a.agentRespThought = ""
				a.agentRespThoughtExpanded = false
				a.agentRespStartedAt = time.Time{}
				streamBase := a.agentRespStreamBase
				a.agentRespStreamBase = ""
				a.agentRespStreamBuf = ""
				a.agentRespTitle = e.title
				if e.err != nil {
					if e.body != "" {
						a.agentRespBody = e.body + "\n\n(error: " + e.err.Error() + ")"
					} else {
						a.agentRespBody = "Error: " + e.err.Error()
					}
					a.statusMsg = "agent error: " + e.err.Error()
				} else if strings.TrimSpace(e.body) == "" {
					a.agentRespBody = "(empty response)"
					a.statusMsg = "agent returned empty response"
				} else {
					if e.append && strings.TrimSpace(streamBase) != "" {
						a.agentRespBody = streamBase + "\n\n---\n\n" + e.body
					} else if e.append && strings.TrimSpace(a.agentRespBody) != "" {
						a.agentRespBody += "\n\n---\n\n" + e.body
					} else {
						if t, rest := extractAgentTitle(e.body); t != "" {
							a.agentRespExtractedTitle = t
							a.agentRespBody = rest
						} else {
							a.agentRespExtractedTitle = ""
							a.agentRespBody = e.body
						}
					}
					savedNote := ""
					if a.agentRespAnchored && a.agentRespAnchor.filePath != "" {
						a.upsertPersistedAgentCard(a.agentRespAnchor, e.title, a.agentRespExtractedTitle, a.agentRespBody)
						// Card is now persisted and always shown; clear active transient state.
						a.agentRespOpen = false
						savedNote = " (saved)"
					}
					a.statusMsg = e.title + " replied" + savedNote
				}
				if record := a.agentRespCtx.record; record != nil {
					a.agentRespCtx.record = nil
					if e.err == nil && strings.TrimSpace(e.body) != "" {
						if err := record(); err != nil {
							a.statusMsg += " (review log: " + err.Error() + ")"
						}
					}
				}
				if a.agentRespAnchored {
					a.syncInlineAgentLayout(a.diffPaneWidth())
				}
				dirty = true

			case *agySubcmdEvent:
				a.handleAGYSubcmdEvent(e)
				dirty = true

			case *omarchyThemeChangedEvent:
				if a.handleOmarchyThemeChanged(e) {
					dirty = true
				}

			case *tcell.EventFocus:
				a.handleFocusEvent(e)

			case *findPasteboardEvent:
				if a.handleFindPasteboardEvent(runCtx, e) {
					dirty = true
				}

			case *liveFindResultsEvent:
				a.applyLiveFindResults(e)
				dirty = true

			case *tcell.EventMouse:
				if a.handleMouseWheelCommitsOnly(e) {
					commitsOnly = true
					break
				}
				wasDragging := a.marqueeDragActive || a.draggingScrollbar || a.draggingCommitHdr || a.draggingAgentDrawer || a.draggingSidebar || a.sel.dragging
				prevCtxCursor := a.ctxMenuCursor
				prevMenuCursor := a.menuCursor
				prevActiveMenu := a.activeMenu
				prevHoveredMenu := a.hoveredMenu
				prevThemeSubOpen := a.themeSubOpen
				prevThemeSubCursor := a.themeSubCursor
				a.handleMouse(e)
				if a.quitRequested {
					return nil
				}
				if e.Buttons() != tcell.ButtonNone || wasDragging ||
					(a.ctxMenuOpen && a.ctxMenuCursor != prevCtxCursor) ||
					a.activeMenu != prevActiveMenu ||
					a.hoveredMenu != prevHoveredMenu ||
					a.themeSubOpen != prevThemeSubOpen ||
					(a.themeSubOpen && a.themeSubCursor != prevThemeSubCursor) ||
					(a.activeMenu != menuNone && a.menuCursor != prevMenuCursor) {
					dirty = true
				}

			case *tcell.EventKey:
				if a.handleKeyEvent(runCtx, e) {
					return nil
				}
				dirty = true
			}
			if !a.screen.HasPendingEvent() {
				break
			}
			ev = a.screen.PollEvent()
			if ev == nil {
				return nil
			}
		}
		if a.statusMsg != a.statusMsgLast {
			a.statusMsgLast = a.statusMsg
			if a.statusMsg != "" {
				a.statusMsgAt = a.currentNow()
			} else {
				a.statusMsgAt = time.Time{}
			}
		}
		if dirty {
			a.enqueueVisible()
			if a.opts.Blame {
				a.enqueueBlameVisible()
			}
			if a.opts.Structural {
				a.enqueueStructuralVisible()
			}
			a.render()
		} else if commitsOnly {
			a.renderCommitsSidebarOnly()
		} else if marqueeOnly {
			a.renderMenuMarquee()
		}
	}
}

// BenchmarkResult captures startup and first-paint metrics without touching the terminal.
type BenchmarkResult struct {
	Files         int
	Added         int
	Deleted       int
	IndexTime     time.Duration
	FirstLoadTime time.Duration
	RenderTime    time.Duration
	AllocBytes    uint64
}

// RunBenchmark measures index, first-viewport patch load, and render time headlessly.
func RunBenchmark(ctx context.Context, opts changeset.Options) (BenchmarkResult, error) {
	var res BenchmarkResult
	t0 := time.Now()
	entries, err := git.LoadIndex(ctx, opts)
	if err != nil {
		return res, err
	}
	res.IndexTime = time.Since(t0)
	res.Files = len(entries)

	app := New(opts)
	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		return res, err
	}
	defer sim.Fini()
	sim.SetSize(160, 48)
	app.screen = sim
	app.width, app.height = 160, 48
	app.applyEntries(entries)
	res.Added = app.totalAdded
	res.Deleted = app.totalDeleted

	// Load only the files needed for the first viewport (like real first paint).
	t1 := time.Now()
	targets := app.visibleFileRange(0)
	for i := targets.start; i <= targets.end && i < len(app.slots); i++ {
		fd := git.LoadFileDiff(ctx, opts, app.slots[i].entry)
		app.onPatchLoaded(i, fd)
	}
	res.FirstLoadTime = time.Since(t1)

	t2 := time.Now()
	app.render()
	res.RenderTime = time.Since(t2)

	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	res.AllocBytes = ms.Alloc
	return res, nil
}

func (a *App) repoGitAttrs() *linguist.Attributes {
	if !a.gitAttrsLoaded {
		a.gitAttrs = linguist.LoadGitAttributes(a.opts.RepoDir)
		a.gitAttrsLoaded = true
	}
	return a.gitAttrs
}

func (a *App) ensureEntriesClassified(entries []changeset.FileEntry) {
	var attrs *linguist.Attributes
	attrsReady := false
	for i := range entries {
		e := &entries[i]
		if e.Generated || e.Vendored || e.GeneratedExplicitFalse || e.LanguageOverride != "" {
			continue
		}
		if !attrsReady {
			attrs = a.repoGitAttrs()
			attrsReady = true
		}
		linguist.ClassifyEntry(e, attrs)
	}
}

func (a *App) shouldAutoCollapseEntries(n int) bool {
	if !a.opts.CollapseGenerated || n <= 0 {
		return false
	}
	if n == 1 && (len(a.opts.Pathspecs) > 0 || a.opts.Source == changeset.SourceFiles) {
		return false
	}
	return true
}

func (a *App) syncWorkerGenerationLocked() {
	cp := a.opts
	cp.Pathspecs = slices.Clone(a.opts.Pathspecs)
	a.workGen = a.generation
	a.workOpts = cp
	a.watchIndexGen = a.generation
	a.watchIndexOpts = cp
}

func (a *App) applyEntries(entries []changeset.FileEntry) {
	a.ensureEntriesClassified(entries)
	autoCol := a.shouldAutoCollapseEntries(len(entries))
	a.slots = make([]fileSlot, len(entries))
	a.pathIndex = make(map[string]int, len(entries))
	a.totalAdded = 0
	a.totalDeleted = 0
	a.loadedCount = 0
	a.currentLine = 0
	a.pngCache = nil
	a.fileTypeSummary, a.fileTypeItems, a.fileTypeOther = buildFileTypeSummary(entries)
	for i, e := range entries {
		e.Index = i
		col := autoCol && (e.Generated || e.Vendored)
		a.slots[i] = fileSlot{entry: e, collapsed: col, autoCollapsed: col}
		a.pathIndex[e.Path] = i
		a.totalAdded += e.Added
		a.totalDeleted += e.Deleted
	}
	a.mu.Lock()
	a.generation++
	a.syncWorkerGenerationLocked()
	a.workQueue = nil
	clear(a.inFlight)
	clear(a.dirtyInFlight)
	a.mu.Unlock()
	a.filterDirty = true
	a.sidebarRowsDirty = true
	a.layout.offsets = nil
	a.agentRespInlineSlot = -1
	if a.agentRespOpen && a.agentRespAnchored && a.agentRespAnchor.commitHash != "" && a.agentRespAnchor.commitHash != a.commitHash {
		a.closeAgentResponse()
	}
	a.layout.rebuild(a.slots, a.currentSplit(), a.opts.HunkHeaders)
}

func (a *App) hasPendingLoadsThrough(maxIdx int) bool {
	if maxIdx >= len(a.slots) {
		maxIdx = len(a.slots) - 1
	}
	for i := 0; i <= maxIdx; i++ {
		s := &a.slots[i]
		if s.collapsed {
			continue
		}
		if s.diff == nil || !s.diff.Loaded {
			return true
		}
		if a.opts.Structural && !s.structuralReady && !s.entry.Binary && diff.SupportsStructuralDiff(s.entry.Path) {
			return true
		}
	}
	return false
}

func (a *App) applyPendingDiffAnchor(hdrH int) bool {
	if !a.pendingDiffAnchor.active || a.pendingDiffAnchor.gen != a.generation {
		return false
	}
	aIdx, ok := a.pathIndex[a.pendingDiffAnchor.filePath]
	if !ok {
		a.pendingDiffAnchor = diffScrollAnchor{}
		return true
	}
	a.scrollY = max(0, hdrH+a.layout.offsets[aIdx]+a.pendingDiffAnchor.localOffset)
	a.clampScroll(a.bodyH())
	if !a.hasPendingLoadsThrough(aIdx) {
		a.pendingDiffAnchor = diffScrollAnchor{}
	}
	return true
}
func (a *App) onPatchLoaded(idx int, fd changeset.FileDiff) {
	diag.RecordPatchLoaded()
	slot := &a.slots[idx]
	wasWatchReload := slot.watchReload
	slot.watchReload = false
	wasLoaded := slot.diff != nil && slot.diff.Loaded
	// Keep aggregate stats accurate when untracked files reveal exact line counts.
	a.totalAdded += fd.Entry.Added - slot.entry.Added
	a.totalDeleted += fd.Entry.Deleted - slot.entry.Deleted
	rawCopy := fd
	for hi := range rawCopy.Hunks {
		if len(rawCopy.Hunks[hi].SplitRows) == 0 && len(rawCopy.Hunks[hi].Lines) > 0 {
			rawCopy.Hunks[hi].SplitRows = diff.BuildSplitRows(rawCopy.Hunks[hi].Lines)
		}
	}
	linguist.ClassifyDiffContent(&rawCopy)
	slot.rawDiff = &rawCopy
	slot.entry = rawCopy.Entry
	if !wasLoaded && !slot.userToggledCollapse && !slot.collapsed &&
		a.shouldAutoCollapseEntries(len(a.slots)) && (slot.entry.Generated || slot.entry.Vendored) {
		slot.collapsed = true
		slot.autoCollapsed = true
	}
	a.fuseSlotSingleLineMiddleGaps(slot)
	a.applySlotFilters(slot)
	slot.loading = false
	slot.wordDiffs = nil
	slot.unifiedWordDiffs = nil
	if !wasLoaded {
		a.loadedCount++
	}

	hdrH := a.streamCommitHeaderHeight()
	activeBefore := a.activeFileIdx()
	oldLocal := 0
	if activeBefore >= 0 && activeBefore < len(a.layout.offsets) {
		oldLocal = a.scrollY - (hdrH + a.layout.offsets[activeBefore])
	}
	delta := a.layout.updateFile(a.slots, idx, a.currentSplit(), a.opts.HunkHeaders)
	if a.applyPendingDiffAnchor(hdrH) {
		// Re-anchored cleanly across progressive upstream loads.
	} else if delta != 0 && idx < activeBefore {
		// Preserve visual scroll position when a file above the viewport changes height.
		a.scrollY += delta
		if a.scrollY < 0 {
			a.scrollY = 0
		}
	} else if !wasLoaded && delta < 0 && idx == activeBefore && oldLocal > 0 {
		// When an unloaded file shrinks dramatically on load (e.g. a 150-line Mermaid diff
		// collapsing to 1 placeholder row under HideMermaid), keep scrollY inside idx
		// instead of catapulting across downstream files.
		contentRows := max(1, slot.rowCount-max(0, a.layout.fileGap))
		if oldLocal >= contentRows {
			a.scrollY = max(0, hdrH+a.layout.offsets[idx]+contentRows-1)
		}
	}
	a.mu.Lock()
	delete(a.inFlight, idx)
	requeue := a.dirtyInFlight[idx]
	delete(a.dirtyInFlight, idx)
	a.mu.Unlock()
	if requeue {
		if slot.diff != nil && slot.diff.Loaded && a.loadedCount > 0 {
			a.loadedCount--
		}
		slot.watchReload = wasWatchReload
		slot.diff = nil
		slot.rawDiff = nil
		slot.blame = nil
		slot.oldBlame = nil
		slot.structuralReady = false
		slot.structuralDiff = nil
		delete(a.pngCache, slot.entry.Path)
		a.enqueueVisible()
		return
	}
	if wasWatchReload && !fd.Binary && !fd.Skipped && len(fd.Hunks) == 0 &&
		fd.Entry.Added == 0 && fd.Entry.Deleted == 0 &&
		a.runCtx != nil && a.screen != nil && !a.showCommitsSidebar &&
		(a.opts.Source == changeset.SourceWorkingTree || a.opts.Source == changeset.SourceRef) {
		// File was likely reverted back to clean (or deleted); refresh index once in background.
		a.onWatchEvent(a.runCtx, watch.Event{FullRefresh: true})
	}
	if wasWatchReload {
		a.refreshActiveFindIfNeeded()
	}
	a.pushSessionState()
}

func (a *App) onIndexRefreshed(entries []changeset.FileEntry) {
	// Full refresh resets safely while preserving the active file, in-file scroll offset, and sidebar state.
	a.gitAttrsLoaded = false
	a.stopMomentum()
	prevScrollY := a.scrollY
	prevScrollX := a.scrollX
	prevSidebarCursor := a.sidebarCursor
	prevSidebarScroll := a.sidebarScroll
	prevSidebarManual := a.sidebarManualScroll
	anchorPath := ""
	localOffset := 0
	if cur := a.activeFileIdx(); cur >= 0 && cur < len(a.slots) {
		anchorPath = a.slots[cur].entry.Path
		localOffset = a.scrollY - (a.streamCommitHeaderHeight() + a.layout.offsets[cur])
	}
	var prevUserCollapsed map[string]bool
	for i := range a.slots {
		if a.slots[i].userToggledCollapse {
			if prevUserCollapsed == nil {
				prevUserCollapsed = make(map[string]bool)
			}
			prevUserCollapsed[a.slots[i].entry.Path] = a.slots[i].collapsed
		}
	}
	a.applyEntries(entries)
	if len(prevUserCollapsed) > 0 {
		changed := false
		for i := range a.slots {
			if col, ok := prevUserCollapsed[a.slots[i].entry.Path]; ok {
				a.slots[i].userToggledCollapse = true
				a.slots[i].autoCollapsed = false
				if a.slots[i].collapsed != col {
					a.slots[i].collapsed = col
					changed = true
				}
			}
		}
		if changed {
			a.layout.rebuild(a.slots, a.currentSplit(), a.opts.HunkHeaders)
		}
	}
	a.scrollX = prevScrollX
	a.sidebarCursor = prevSidebarCursor
	a.sidebarScroll = prevSidebarScroll
	a.sidebarManualScroll = prevSidebarManual
	if rows := a.sidebarRows(a.sidebarWidth()); len(rows) == 0 {
		a.sidebarCursor = 0
		a.sidebarScroll = 0
	} else {
		if a.sidebarCursor >= len(rows) {
			a.sidebarCursor = len(rows) - 1
		}
		if a.sidebarCursor < 0 {
			a.sidebarCursor = 0
		}
		if maxScroll := len(rows) - a.sidebarPanelH(); maxScroll >= 0 && a.sidebarScroll > maxScroll {
			a.sidebarScroll = maxScroll
		} else if maxScroll < 0 {
			a.sidebarScroll = 0
		}
		if a.sidebarScroll < 0 {
			a.sidebarScroll = 0
		}
	}
	if anchorPath != "" {
		if idx, ok := a.pathIndex[anchorPath]; ok {
			a.scrollY = max(0, a.streamCommitHeaderHeight()+a.layout.offsets[idx]+localOffset)
			a.clampScroll(a.bodyH())
			a.pendingDiffAnchor = diffScrollAnchor{
				active:      true,
				gen:         a.generation,
				filePath:    anchorPath,
				localOffset: localOffset,
			}
			if !prevSidebarManual {
				a.syncSidebarToFile(idx)
			}
		} else {
			a.scrollY = prevScrollY
			a.clampScroll(a.bodyH())
		}
	} else {
		a.scrollY = prevScrollY
		a.clampScroll(a.bodyH())
	}
	a.statusMsg = fmt.Sprintf("reloaded (%d files)", len(entries))
	a.refreshActiveFindIfNeeded()
	a.pushSessionState()
}

func entryStatsEqual(a, b changeset.FileEntry) bool {
	return a.RawIdentity == b.RawIdentity && a.Path == b.Path &&
		a.OldPath == b.OldPath &&
		a.Status == b.Status &&
		a.Added == b.Added &&
		a.Deleted == b.Deleted &&
		a.Binary == b.Binary &&
		a.Untracked == b.Untracked
}

func entriesMatchSlots(entries []changeset.FileEntry, slots []fileSlot) bool {
	if len(entries) != len(slots) {
		return false
	}
	for i := range entries {
		if !entryStatsEqual(entries[i], slots[i].entry) {
			return false
		}
	}
	return true
}

// onWatchIndexRefreshed reconciles a background watcher index refresh without
// wiping unchanged slots, resetting loadedCount to 0, or spamming statusMsg.
// Returns false when the index did not actually change (e.g. .git/index stat-cache touch).
func (a *App) onWatchIndexRefreshed(entries []changeset.FileEntry) bool {
	a.gitAttrsLoaded = false
	a.ensureEntriesClassified(entries)
	if entriesMatchSlots(entries, a.slots) {
		return false
	}

	anchorPath := ""
	localOffset := 0
	if cur := a.activeFileIdx(); cur >= 0 && cur < len(a.slots) && cur < len(a.layout.offsets) {
		anchorPath = a.slots[cur].entry.Path
		localOffset = a.scrollY - (a.streamCommitHeaderHeight() + a.layout.offsets[cur])
	}
	prevScrollY := a.scrollY
	prevSidebarManual := a.sidebarManualScroll

	oldByPath := make(map[string]*fileSlot, len(a.slots))
	for i := range a.slots {
		oldByPath[a.slots[i].entry.Path] = &a.slots[i]
	}

	autoCol := a.shouldAutoCollapseEntries(len(entries))
	newSlots := make([]fileSlot, len(entries))
	newPathIndex := make(map[string]int, len(entries))
	totalAdded, totalDeleted, loadedCount := 0, 0, 0

	for i, e := range entries {
		e.Index = i
		newPathIndex[e.Path] = i
		totalAdded += e.Added
		totalDeleted += e.Deleted

		if prev, ok := oldByPath[e.Path]; ok && entryStatsEqual(e, prev.entry) {
			preserved := *prev
			preserved.structuralLoading = false
			preserved.blameLoading = false
			preserved.entry = e
			if preserved.diff != nil && preserved.diff.Loaded {
				loadedCount++
			}
			newSlots[i] = preserved
			continue
		}

		col := autoCol && (e.Generated || e.Vendored)
		var userToggled bool
		if prev, ok := oldByPath[e.Path]; ok && prev.userToggledCollapse {
			col = prev.collapsed
			userToggled = true
		}
		newSlots[i] = fileSlot{
			entry:               e,
			collapsed:           col,
			autoCollapsed:       col && !userToggled,
			userToggledCollapse: userToggled,
			watchReload:         true,
		}
	}

	a.pngCache = nil
	a.slots = newSlots
	a.pathIndex = newPathIndex
	a.totalAdded = totalAdded
	a.totalDeleted = totalDeleted
	a.loadedCount = loadedCount
	a.fileTypeSummary, a.fileTypeItems, a.fileTypeOther = buildFileTypeSummary(entries)

	a.mu.Lock()
	a.generation++
	a.syncWorkerGenerationLocked()
	a.workQueue = nil
	clear(a.inFlight)
	clear(a.dirtyInFlight)
	a.mu.Unlock()

	a.filterDirty = true
	a.sidebarRowsDirty = true
	a.layout.offsets = nil
	a.layout.rebuild(a.slots, a.currentSplit(), a.opts.HunkHeaders)

	if rows := a.sidebarRows(a.sidebarWidth()); len(rows) == 0 {
		a.sidebarCursor = 0
		a.sidebarScroll = 0
	} else {
		if a.sidebarCursor >= len(rows) {
			a.sidebarCursor = len(rows) - 1
		}
		if a.sidebarCursor < 0 {
			a.sidebarCursor = 0
		}
		if maxScroll := len(rows) - a.sidebarPanelH(); maxScroll >= 0 && a.sidebarScroll > maxScroll {
			a.sidebarScroll = maxScroll
		} else if maxScroll < 0 {
			a.sidebarScroll = 0
		}
	}

	if anchorPath != "" {
		if idx, ok := a.pathIndex[anchorPath]; ok {
			a.scrollY = max(0, a.streamCommitHeaderHeight()+a.layout.offsets[idx]+localOffset)
			a.clampScroll(a.bodyH())
			if !prevSidebarManual {
				a.syncSidebarToFile(idx)
			}
		} else {
			a.scrollY = prevScrollY
			a.clampScroll(a.bodyH())
		}
	} else {
		a.scrollY = prevScrollY
		a.clampScroll(a.bodyH())
	}

	a.enqueueVisible()
	a.refreshActiveFindIfNeeded()
	a.pushSessionState()
	return true
}

func (a *App) scheduleWatchIndexRefresh(ctx context.Context) {
	if a.screen == nil {
		return
	}
	opts := a.opts
	opts.Pathspecs = slices.Clone(opts.Pathspecs)
	a.scheduleWatchIndexRefreshSnapshot(ctx, a.screen, a.generation, opts)
}

func (a *App) scheduleWatchIndexRefreshSnapshot(ctx context.Context, screen tcell.Screen, gen uint64, opts changeset.Options) {
	if screen == nil {
		return
	}
	a.mu.Lock()
	if gen >= a.watchIndexGen {
		a.watchIndexGen = gen
		a.watchIndexOpts = opts
	}
	a.watchIndexScreen = screen
	if a.watchIndexInFlight {
		a.watchIndexDirty = true
		a.mu.Unlock()
		return
	}
	a.watchIndexInFlight = true
	a.watchIndexDirty = false
	a.mu.Unlock()

	a.wg.Add(1)
	go func() {
		defer a.wg.Done()
		for {
			a.mu.Lock()
			wGen := a.watchIndexGen
			wOpts := a.watchIndexOpts
			wScreen := a.watchIndexScreen
			a.mu.Unlock()

			entries, err := git.LoadIndex(ctx, wOpts)
			if ctx.Err() == nil && wScreen != nil {
				_ = wScreen.PostEvent(&indexRefreshedEvent{
					when:      time.Now(),
					gen:       wGen,
					fromWatch: true,
					entries:   entries,
					err:       err,
				})
			}

			a.mu.Lock()
			if !a.watchIndexDirty || ctx.Err() != nil {
				a.watchIndexInFlight = false
				a.watchIndexDirty = false
				a.mu.Unlock()
				return
			}
			a.watchIndexDirty = false
			a.mu.Unlock()
		}
	}()
}

func (a *App) reloadActiveView(ctx context.Context) {
	if ctx == nil {
		ctx = a.runCtx
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if a.opts.RepoDir != "" {
		if st, err := reviewlog.Open(ctx, a.opts.RepoDir); err == nil {
			a.reviews = st
		}
	}
	if a.showCommitsSidebar {
		a.refreshCommitsPreservingView()
		a.statusMsg = "reloading commits…"
		return
	}
	a.triggerManualIndexRefresh(ctx)
	a.statusMsg = "refreshing…"
}

func (a *App) triggerManualIndexRefresh(ctx context.Context) {
	opts := a.opts
	if opts.Source == changeset.SourceShow && a.showRef != "" {
		opts.Target = a.showRef
	}
	a.loadReview(ctx, opts, false)
}

// Load the entire next view without disturbing the current generation on error.
func (a *App) loadReview(ctx context.Context, opts changeset.Options, replace bool) {
	if a.screen == nil {
		return
	}
	a.refreshSeq++
	e := &indexRefreshedEvent{gen: a.generation, seq: a.refreshSeq}
	if replace {
		e.next = &opts
	}
	screen := a.screen
	a.wg.Add(1)
	go func() {
		defer a.wg.Done()
		if opts.Source == changeset.SourceShow {
			e.showRef = opts.Target
			meta, err := git.LoadCommitMeta(ctx, opts.RepoDir, opts.Target)
			if err != nil {
				e.err = err
			} else {
				e.meta = &meta
				opts.Target = meta.Hash
			}
		}
		if e.err == nil {
			e.entries, e.err = git.LoadIndex(ctx, opts)
		}
		if ctx.Err() != nil {
			return
		}
		e.when = time.Now()
		_ = screen.PostEvent(e)
	}()
}

func (a *App) applyManualRefresh(e *indexRefreshedEvent) {
	if e.next != nil {
		a.cancelCommitLoad()
		a.showCommitsSidebar = false
		a.savedReview = nil
		a.opts = *e.next
		a.layout.smart = a.opts.Mode == changeset.ModeSmart
		a.commitMeta = nil
		a.commitHash, a.commitShort, a.showRef = "", "", ""
	}
	if e.meta != nil {
		a.showRef = e.showRef
		a.opts.Target = e.meta.Hash
		a.commitMeta = e.meta
		a.commitHash, a.commitShort = e.meta.Hash, e.meta.Short
	}
	a.onIndexRefreshed(e.entries)
}

func (a *App) onWatchEvent(ctx context.Context, ev watch.Event) {
	if a.showCommitsSidebar {
		if a.savedReview != nil {
			a.savedReview.dirty = true
		}
		if ev.FullRefresh && !ev.IndexOnly {
			a.watchRefreshCommits()
		}
		return
	}
	if a.opts.Source == changeset.SourceShow {
		return
	}
	if ev.FullRefresh || len(ev.Paths) == 0 {
		a.scheduleWatchIndexRefresh(ctx)
		return
	}

	// Incremental update: only re-diff the specific changed files that are in this review,
	// while probing any non-indexed paths asynchronously so git never stalls the UI thread.
	var matched []int
	var unmatched []string
	for _, p := range ev.Paths {
		if idx, ok := a.pathIndex[p]; ok {
			matched = append(matched, idx)
		} else if p != "" {
			unmatched = append(unmatched, p)
		}
	}
	if len(unmatched) > 0 && a.screen != nil {
		screen := a.screen
		gen := a.generation
		opts := a.opts
		opts.Pathspecs = slices.Clone(opts.Pathspecs)
		probePaths := append([]string(nil), unmatched...)
		a.wg.Add(1)
		go func() {
			defer a.wg.Done()
			stats, err := git.RefreshEntriesStats(ctx, opts, probePaths)
			dirty := err == nil && len(stats) > 0
			if !dirty && ctx.Err() == nil {
				dirty = git.HasUntrackedPaths(ctx, opts, probePaths)
			}
			if !dirty || ctx.Err() != nil {
				return
			}
			a.scheduleWatchIndexRefreshSnapshot(ctx, screen, gen, opts)
		}()
	}
	if len(matched) == 0 {
		return
	}

	// Route changed files through the bounded 4-worker pool (deduplicated via inFlight)
	// so bursts of saves never spawn unbounded git subprocesses.
	a.mu.Lock()
	queued := 0
	for _, idx := range matched {
		slot := &a.slots[idx]
		slot.watchReload = true
		delete(a.pngCache, slot.entry.Path)
		if a.searchDiffCache != nil {
			delete(a.searchDiffCache, slot.entry.Path)
		}
		if a.inFlight[idx] {
			a.dirtyInFlight[idx] = true
			continue
		}
		if slot.diff != nil && slot.diff.Loaded && a.loadedCount > 0 {
			a.loadedCount--
		}
		slot.diff = nil
		slot.rawDiff = nil
		slot.blame = nil
		slot.oldBlame = nil
		slot.structuralReady = false
		slot.structuralDiff = nil
		queued++
	}
	a.mu.Unlock()
	if queued > 0 {
		a.enqueueVisible()
		a.refreshActiveFindIfNeeded()
	}
}

func (a *App) startWorkers(ctx context.Context) {
	const workers = 4
	const maxBatch = 12
	screen := a.screen
	for i := 0; i < workers; i++ {
		a.wg.Add(1)
		go func() {
			defer a.wg.Done()
			for {
				idxs, gen, opts, entries, ok := a.claimNextBatch(maxBatch)
				if !ok {
					select {
					case <-ctx.Done():
						return
					case <-a.reqCh:
						continue
					}
				}
				diffs := git.LoadFileDiffBatch(ctx, opts, entries)
				if ctx.Err() != nil {
					return
				}
				for k, fd := range diffs {
					totalLines := 0
					if !fd.Binary && !fd.Skipped && len(fd.Hunks) > 0 && fd.Entry.Status != changeset.StatusDeleted {
						totalLines = countNewFileLinesForOpts(ctx, opts, fd.Entry.Path)
					}
					if screen != nil {
						_ = screen.PostEvent(&patchLoadedEvent{
							when:       time.Now(),
							gen:        gen,
							idx:        idxs[k],
							diff:       fd,
							totalLines: totalLines,
						})
					}
				}
			}
		}()
	}
}

func (a *App) startWatcher(ctx context.Context, entries []changeset.FileEntry) {
	screen := a.screen
	if screen == nil {
		return
	}
	paths := make([]string, len(entries))
	for i, e := range entries {
		paths[i] = e.Path
	}
	gitDir, _ := git.GitDir(ctx, a.opts.RepoDir)
	w := watch.New(a.opts.RepoDir, gitDir)
	evCh := make(chan watch.Event, 8)
	a.wg.Add(1)
	go func() {
		defer a.wg.Done()
		_ = w.Run(ctx, paths, evCh)
	}()
	a.wg.Add(1)
	go func() {
		defer a.wg.Done()
		for {
			select {
			case <-ctx.Done():
				return
			case ev := <-evCh:
				_ = screen.PostEvent(&watchFiredEvent{
					when: time.Now(),
					ev:   ev,
				})
			}
		}
	}()
}

type idxRange struct {
	start int
	end   int
}

func (a *App) visibleFileRange(padding int) idxRange {
	return a.visibleFileRangeForBody(a.bodyH(), padding)
}

func (a *App) visibleFileRangeForBody(bodyH, padding int) idxRange {
	if len(a.slots) == 0 {
		return idxRange{0, -1}
	}
	streamY := a.scrollY - a.streamCommitHeaderHeight()
	if streamY < 0 {
		streamY = 0
	}
	startIdx, _ := a.layout.locate(streamY)
	endIdx, _ := a.layout.locate(streamY + max(0, bodyH-1))
	s := startIdx - padding
	if s < 0 {
		s = 0
	}
	e := endIdx + padding
	if e >= len(a.slots) {
		e = len(a.slots) - 1
	}
	return idxRange{start: s, end: e}
}

func (a *App) enqueueVisible() {
	if len(a.slots) == 0 {
		return
	}
	// Compute priority queue on the UI thread (visible first, then +/- 12 adjacent)
	// so worker goroutines never read UI-owned fields (slots, layout, scrollY, caches).
	vis := a.visibleFileRange(0)
	near := a.visibleFileRange(12)

	a.mu.Lock()
	var queue []workerJob
	seen := make(map[int]bool, (near.end-near.start)+2)
	addRange := func(r idxRange) {
		for i := r.start; i <= r.end && i < len(a.slots); i++ {
			if i < 0 || seen[i] {
				continue
			}
			if !a.slots[i].collapsed && a.slots[i].diff == nil && !a.inFlight[i] {
				seen[i] = true
				queue = append(queue, workerJob{idx: i, entry: a.slots[i].entry})
			}
		}
	}
	addRange(vis)
	addRange(near)
	a.workGen = a.generation
	a.workOpts = a.opts
	a.workQueue = queue
	hasWork := len(queue) > 0
	a.mu.Unlock()

	if hasWork {
		select {
		case a.reqCh <- struct{}{}:
		default:
		}
	}
}

func (a *App) claimNextBatch(maxBatch int) (idxs []int, gen uint64, opts changeset.Options, entries []changeset.FileEntry, ok bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if len(a.workQueue) == 0 || maxBatch <= 0 {
		return nil, 0, changeset.Options{}, nil, false
	}
	rem := a.workQueue[:0]
	for _, job := range a.workQueue {
		if a.inFlight[job.idx] {
			continue
		}
		if len(idxs) < maxBatch {
			a.inFlight[job.idx] = true
			idxs = append(idxs, job.idx)
			entries = append(entries, job.entry)
		} else {
			rem = append(rem, job)
		}
	}
	a.workQueue = rem
	if len(idxs) == 0 {
		return nil, 0, changeset.Options{}, nil, false
	}
	if len(a.workQueue) > 0 {
		select {
		case a.reqCh <- struct{}{}:
		default:
		}
	}
	return idxs, a.workGen, a.workOpts, entries, true
}

func (a *App) currentSplit() bool {
	diffW := a.width
	if sw := a.sidebarWidth(); sw > 0 {
		diffW = a.width - sw - 1
	}
	return a.useSplit(diffW)
}

func (a *App) totalStreamRows() int {
	return a.streamCommitHeaderHeight() + a.layout.totalRows
}

func (a *App) activeFileIdx() int {
	if len(a.slots) == 0 {
		return 0
	}
	row := a.scrollY - a.streamCommitHeaderHeight()
	if row < 0 {
		row = 0
	}
	fi, _ := a.layout.locate(row)
	return fi
}

func (a *App) maxDiffScroll(bodyH int) int {
	trailGap := a.layout.fileGap
	if trailGap < 0 {
		trailGap = 1
	}
	maxScroll := a.totalStreamRows() - trailGap - bodyH
	if a.opts.Wrap || len(a.notes) > 0 {
		// Soft-wrapped lines and inline note cards can expand 1 stream row across
		// many screen rows; allow scrolling down to the final stream row.
		if lastRow := a.totalStreamRows() - 1 - trailGap; lastRow > maxScroll {
			maxScroll = lastRow
		}
	}
	if maxScroll < 0 {
		return 0
	}
	return maxScroll
}

func (a *App) effectiveDiffPaneWidth(bodyH int) int {
	if a.width <= 0 {
		return 0
	}
	_, _, _, diffW := a.sidebarBounds(a.width)
	paneW := diffW
	if a.maxDiffScroll(bodyH) > 0 && diffW > 20 {
		paneW = diffW - 1
	}
	return paneW
}

func (a *App) visGutterSig(paneW int) int {
	sig := a.unifiedGutterWidth(paneW)<<8 | (a.opts.TabWidth&0x3f)<<2
	if a.opts.RenderMarkdown {
		sig |= 2
	}
	if a.opts.LineNumbers {
		sig |= 1
	}
	return sig
}

func (a *App) slotMaxScrollX(slot *fileSlot, paneW int, split bool) int {
	if slot == nil || slot.collapsed || slot.diff == nil || !slot.diff.Loaded {
		return 0
	}
	tabW := a.tabWidthForFile(slotHLPath(slot))
	delW, addW, ctxW, maxOldNum, maxNewNum := slot.lineWidths(tabW)
	if paneW <= 0 {
		longest := max(delW, max(addW, ctxW))
		if longest <= 4 {
			return 0
		}
		return longest - 4
	}
	if !splitForFile(slot, split, a.layout.smart) {
		codeW := a.unifiedCodeWidth(paneW, maxOldNum, maxNewNum)
		if codeW <= 0 {
			return 0
		}
		longest := max(delW, max(addW, ctxW))
		if longest <= codeW {
			return 0
		}
		return longest - codeW
	}
	half := (paneW - 1) / 2
	rightW := paneW - half - 1
	leftCodeW := a.splitSideCodeWidth(half, maxOldNum, true)
	rightCodeW := a.splitSideCodeWidth(rightW, maxNewNum, false)
	mx := 0
	if leftCodeW > 0 {
		if ov := max(delW, ctxW) - leftCodeW; ov > mx {
			mx = ov
		}
	}
	if rightCodeW > 0 {
		if ov := max(addW, ctxW) - rightCodeW; ov > mx {
			mx = ov
		}
	}
	return mx
}

func (a *App) computeStreamWindowMaxScrollX(paneW, bodyH int, split bool) int {
	if len(a.slots) == 0 || bodyH <= 0 || paneW <= 0 {
		return 0
	}
	drawn := 0
	hdrH := a.streamCommitHeaderHeight()
	if hdrH > 0 && a.commitMeta != nil && a.scrollY < hdrH {
		drawn = min(bodyH, hdrH-a.scrollY)
	}
	streamRowIdx := a.scrollY - hdrH
	if streamRowIdx < 0 {
		streamRowIdx = 0
	}
	mx := 0
	for drawn < bodyH && streamRowIdx < a.layout.totalRows {
		fileIdx, localRow := a.layout.locate(streamRowIdx)
		slot := &a.slots[fileIdx]
		fileSplit := splitForFile(slot, split, a.layout.smart)
		sr := resolveStreamRow(slot, fileIdx, localRow, fileSplit, a.opts.HunkHeaders, a.layout.fileGap, a.layout.hunkGap)
		switch sr.kind {
		case rowUnifiedLine:
			if slot.diff != nil && sr.hunkIdx < len(slot.diff.Hunks) && sr.lineIdx < len(slot.diff.Hunks[sr.hunkIdx].Lines) {
				ln := slot.diff.Hunks[sr.hunkIdx].Lines[sr.lineIdx]
				tabW := a.tabWidthForFile(slotHLPath(slot))
				if codeW := a.unifiedCodeWidth(paneW, ln.OldNum, ln.NewNum); codeW > 0 {
					if ov := codeDisplayWidth(ln.Text, tabW) - codeW; ov > mx {
						mx = ov
					}
				}
			}
		case rowSplitLine:
			if slot.diff != nil && sr.hunkIdx < len(slot.diff.Hunks) && sr.lineIdx < len(slot.diff.Hunks[sr.hunkIdx].SplitRows) {
				row := slot.diff.Hunks[sr.hunkIdx].SplitRows[sr.lineIdx]
				tabW := a.tabWidthForFile(slotHLPath(slot))
				half := (paneW - 1) / 2
				rightW := paneW - half - 1
				if row.HasOld {
					if leftW := a.splitSideCodeWidth(half, row.OldNum, true); leftW > 0 {
						if ov := codeDisplayWidth(row.OldText, tabW) - leftW; ov > mx {
							mx = ov
						}
					}
				}
				if row.HasNew {
					if rightCW := a.splitSideCodeWidth(rightW, row.NewNum, false); rightCW > 0 {
						if ov := codeDisplayWidth(row.NewText, tabW) - rightCW; ov > mx {
							mx = ov
						}
					}
				}
			}
		case rowExpandedContext:
			tabW := a.tabWidthForFile(slotHLPath(slot))
			lw := codeDisplayWidth(sr.message, tabW)
			if fileSplit {
				half := (paneW - 1) / 2
				rightW := paneW - half - 1
				if leftW := a.splitSideCodeWidth(half, sr.oldLineIdx, true); leftW > 0 {
					if ov := lw - leftW; ov > mx {
						mx = ov
					}
				}
				if rightCW := a.splitSideCodeWidth(rightW, sr.lineIdx, false); rightCW > 0 {
					if ov := lw - rightCW; ov > mx {
						mx = ov
					}
				}
			} else if codeW := a.unifiedCodeWidth(paneW, sr.oldLineIdx, sr.lineIdx); codeW > 0 {
				if ov := lw - codeW; ov > mx {
					mx = ov
				}
			}
		}
		drawn++
		streamRowIdx++
	}
	return mx
}

func (a *App) visibleMaxScrollX(bodyH int) int {
	if a.opts.Wrap {
		return 0
	}
	paneW := a.effectiveDiffPaneWidth(bodyH)
	split := a.useSplit(paneW)
	gSig := a.visGutterSig(paneW)
	if a.lastVisRendered && a.lastVisPaneW == paneW && a.lastVisSplit == split &&
		a.lastVisScrollY == a.scrollY && a.lastVisLayoutSeq == a.layout.seq &&
		a.lastVisGutterSig == gSig {
		return a.lastVisMaxScrollX
	}
	return a.computeStreamWindowMaxScrollX(paneW, bodyH, split)
}

func (a *App) maxScrollX() int {
	return a.maxScrollXForBody(a.bodyH())
}

func (a *App) maxScrollXForBody(bodyH int) int {
	if a.opts.Wrap {
		return 0
	}
	paneW := a.effectiveDiffPaneWidth(bodyH)
	split := a.useSplit(paneW)
	gSig := a.visGutterSig(paneW)
	mx := 0
	if a.lastVisRendered && a.lastVisPaneW == paneW && a.lastVisSplit == split &&
		a.lastVisLayoutSeq == a.layout.seq && a.lastVisGutterSig == gSig {
		if a.lastVisMaxScrollX > mx {
			mx = a.lastVisMaxScrollX
		}
	}
	for _, r := range a.codeRows {
		if !r.scrollable {
			continue
		}
		rowW := r.endX - r.startX
		if rowW <= 0 || (a.lastVisPaneW > 0 && a.lastVisPaneW != paneW) ||
			(a.lastVisRendered && (a.lastVisSplit != split || a.lastVisGutterSig != gSig)) {
			continue
		}
		if ov := codeDisplayWidth(r.text, a.tabWidthForFile(r.filePath)) - rowW; ov > mx {
			mx = ov
		}
	}
	vis := a.visibleFileRangeForBody(bodyH, 0)
	for fi := vis.start; fi <= vis.end && fi < len(a.slots); fi++ {
		if fi < 0 {
			continue
		}
		if smx := a.slotMaxScrollX(&a.slots[fi], paneW, split); smx > mx {
			mx = smx
		}
	}
	if fi := a.activeFileIdx(); fi >= 0 && fi < len(a.slots) && (fi < vis.start || fi > vis.end) {
		if smx := a.slotMaxScrollX(&a.slots[fi], paneW, split); smx > mx {
			mx = smx
		}
	}
	return mx
}

func (a *App) canClampScrollX(bodyH int) bool {
	if a.opts.Wrap {
		return true
	}
	if a.width <= 0 || (!a.hasRenderedDiff && len(a.codeRows) == 0) {
		return false
	}
	if len(a.slots) == 0 {
		return !a.commitsLoading && !a.commitResolving && a.commitLoadCancel == nil
	}
	vis := a.visibleFileRangeForBody(bodyH, 0)
	hasLoaded := false
	for fi := vis.start; fi <= vis.end && fi < len(a.slots); fi++ {
		if fi < 0 {
			continue
		}
		s := &a.slots[fi]
		if s.collapsed || s.entry.Binary {
			continue
		}
		if s.diff == nil || !s.diff.Loaded {
			return false
		}
		hasLoaded = true
	}
	return hasLoaded || len(a.codeRows) > 0
}

func (a *App) scrollHoriz(delta, bodyH int) {
	if a.opts.Wrap || delta == 0 {
		return
	}
	if delta < 0 {
		a.scrollX += delta
		if a.scrollX < 0 {
			a.scrollX = 0
		}
		return
	}
	visMax := a.visibleMaxScrollX(bodyH)
	if a.scrollX >= visMax {
		return
	}
	a.scrollX += delta
	if a.scrollX > visMax {
		a.scrollX = visMax
	}
}

func (a *App) clampScroll(bodyH int) {
	prevY := a.scrollY
	maxScroll := a.maxDiffScroll(bodyH)
	if a.scrollY > maxScroll {
		a.scrollY = maxScroll
	}
	if a.scrollY < 0 {
		a.scrollY = 0
	}
	if a.hasLastFindJump && prevY == a.lastFindJumpY {
		a.lastFindJumpY = a.scrollY
	}
	if a.scrollX < 0 {
		a.scrollX = 0
	}
	if a.scrollX > 0 && a.canClampScrollX(bodyH) {
		if mx := a.maxScrollXForBody(bodyH); a.scrollX > mx {
			a.scrollX = mx
		}
	}
}

func (a *App) filteredIndices() []int {
	if !a.filterDirty {
		return a.filteredCache
	}
	a.filterDirty = false
	q := strings.ToLower(strings.TrimSpace(a.sidebarFilter))
	if q == "" {
		a.filteredCache = make([]int, len(a.slots))
		for i := range a.slots {
			a.filteredCache[i] = i
		}
		return a.filteredCache
	}
	var out []int
	for i := range a.slots {
		if strings.Contains(strings.ToLower(a.slots[i].entry.Path), q) {
			out = append(out, i)
		}
	}
	a.filteredCache = out
	return out
}

const doubleCtrlCWindow = time.Second

func (a *App) handleKey(ctx context.Context, ev *tcell.EventKey) bool {
	diag.RecordKeyEvent()
	if ev.Key() == tcell.KeyCtrlC {
		now := a.currentNow()
		if !a.lastCtrlCAt.IsZero() && now.Sub(a.lastCtrlCAt) <= doubleCtrlCWindow {
			return true
		}
		a.lastCtrlCAt = now
		a.statusMsg = "press Ctrl-C again to quit"
	} else {
		a.lastCtrlCAt = time.Time{}
	}
	// Text input mode (search / sidebar filter)
	if a.inputMode != inputNone {
		switch ev.Key() {
		case tcell.KeyCtrlU:
			a.inputBuf = ""
			if a.inputMode == inputFilter {
				a.clearSidebarFilter(false)
			}
		case tcell.KeyEscape, tcell.KeyCtrlC:
			if a.inputMode == inputFilter && a.sidebarFilter != "" {
				a.clearSidebarFilter(true)
			}
			if a.inputMode != inputNone {
				a.inputMode = inputNone
				a.inputBuf = ""
			}
		case tcell.KeyUp:
			if a.inputMode == inputFilter {
				a.stepFilterCursor(-1)
			}
		case tcell.KeyDown:
			if a.inputMode == inputFilter {
				a.stepFilterCursor(1)
			}
		case tcell.KeyEnter:
			if a.inputMode == inputFilter {
				changed := a.sidebarFilter != a.inputBuf
				a.sidebarFilter = a.inputBuf
				if changed {
					a.filterDirty = true
					a.commitFilterDirty = true
					a.sidebarRowsDirty = true
					a.sidebarCursor = 0
					a.sidebarScroll = 0
				}
				if a.showCommitsSidebar {
					a.onCommitFilterUpdated(ctx, true)
				} else if f := a.filteredIndices(); len(f) > 0 {
					active := a.activeFileIdx()
					found := false
					for _, idx := range f {
						if idx == active {
							found = true
							break
						}
					}
					if !found {
						a.scrollY = a.streamCommitHeaderHeight() + a.layout.offsets[f[0]]
						a.clampScroll(a.bodyH())
						a.syncSidebarToActive()
					}
				} else if q := strings.TrimSpace(a.sidebarFilter); isHexCommitQuery(q) && len(q) >= 7 && a.opts.RepoDir != "" {
					a.jumpToCommitQuery(ctx, q)
				}
			} else if a.inputMode == inputNote {
				if strings.TrimSpace(a.inputBuf) != "" {
					cur := a.activeFileIdx()
					if cur >= 0 && cur < len(a.slots) {
						a.notes = append(a.notes, changeset.Note{
							FilePath: a.slots[cur].entry.Path,
							Summary:  strings.TrimSpace(a.inputBuf),
							Kind:     "user",
						})
						a.statusMsg = "added user note"
					}
				}
			} else {
				a.searchQuery = a.inputBuf
				if a.searchQuery != "" {
					a.jumpSearch(1)
				}
			}
			a.inputMode = inputNone
			a.inputBuf = ""
		case tcell.KeyBackspace, tcell.KeyBackspace2:
			if len(a.inputBuf) > 0 {
				runes := []rune(a.inputBuf)
				a.inputBuf = string(runes[:len(runes)-1])
				if a.inputMode == inputFilter {
					if a.inputBuf == "" {
						a.clearSidebarFilter(false)
					} else {
						a.sidebarFilter = a.inputBuf
						a.filterDirty = true
						a.commitFilterDirty = true
						a.sidebarRowsDirty = true
						a.sidebarCursor = 0
						a.sidebarScroll = 0
						if a.showCommitsSidebar {
							a.onCommitFilterUpdated(ctx, false)
						}
					}
				}
			}
		case tcell.KeyRune:
			a.inputBuf += string(ev.Rune())
			if a.inputMode == inputFilter {
				a.sidebarFilter = a.inputBuf
				a.filterDirty = true
				a.commitFilterDirty = true
				a.sidebarRowsDirty = true
				a.sidebarCursor = 0
				a.sidebarScroll = 0
				if a.showCommitsSidebar {
					a.onCommitFilterUpdated(ctx, false)
				} else if f := a.filteredIndices(); len(f) > 0 {
					active := a.activeFileIdx()
					found := false
					for _, idx := range f {
						if idx == active {
							found = true
							break
						}
					}
					if !found {
						a.scrollY = a.streamCommitHeaderHeight() + a.layout.offsets[f[0]]
					}
				}
			}
		}
		return false
	}

	if a.ctxMenuOpen {
		return a.handleContextMenuKey(ev)
	}
	if a.acpPermReq != nil {
		return a.handleACPPermissionKey(ev)
	}
	if a.peekOpen {
		return a.handlePeekKey(ev)
	}
	if a.showSearchModal {
		return a.handleSearchModalKey(ctx, ev)
	}

	if a.showAgentPicker {
		return a.handleAgentPickerKey(ctx, ev)
	}

	if a.commitPromptFocused {
		a.ensurePromptCursorClamped()
		return a.handleCommitPromptKey(ctx, ev)
	}

	if a.showPalette {
		cmds := a.paletteCommands()
		switch ev.Key() {
		case tcell.KeyEscape, tcell.KeyCtrlC:
			a.cancelThemePreview()
			a.showPalette = false
		case tcell.KeyCtrlU:
			a.paletteBuf = ""
			a.paletteIdx = 0
			a.syncPaletteThemePreview()
		case tcell.KeyUp:
			if a.paletteIdx > 0 {
				a.paletteIdx--
				a.syncPaletteThemePreview()
			}
		case tcell.KeyDown:
			if a.paletteIdx < len(cmds)-1 {
				a.paletteIdx++
				a.syncPaletteThemePreview()
			}
		case tcell.KeyPgUp:
			if len(cmds) > 0 {
				a.paletteIdx = max(0, a.paletteIdx-10)
				a.syncPaletteThemePreview()
			}
		case tcell.KeyPgDn:
			if len(cmds) > 0 {
				a.paletteIdx = min(len(cmds)-1, a.paletteIdx+10)
				a.syncPaletteThemePreview()
			}
		case tcell.KeyHome:
			if len(cmds) > 0 {
				a.paletteIdx = 0
				a.syncPaletteThemePreview()
			}
		case tcell.KeyEnd:
			if len(cmds) > 0 {
				a.paletteIdx = len(cmds) - 1
				a.syncPaletteThemePreview()
			}
		case tcell.KeyEnter:
			if a.paletteIdx >= 0 && a.paletteIdx < len(cmds) {
				a.showPalette = false
				quit := cmds[a.paletteIdx].action(a)
				a.cancelThemePreview()
				return quit
			}
			a.cancelThemePreview()
			a.showPalette = false
		case tcell.KeyBackspace, tcell.KeyBackspace2:
			if len(a.paletteBuf) > 0 {
				r := []rune(a.paletteBuf)
				a.paletteBuf = string(r[:len(r)-1])
				a.paletteIdx = 0
				a.syncPaletteThemePreview()
			}
		case tcell.KeyRune:
			a.paletteBuf += string(ev.Rune())
			a.paletteIdx = 0
			a.syncPaletteThemePreview()
		}
		return false
	}

	if a.agentRespOpen && !a.agentRespAnchored {
		return a.handleAgentResponseKey(ev)
	}
	if a.activeMenu != menuNone {
		// Cascading Theme submenu open beside View: route keyboard events to it first.
		if a.activeMenu == menuView && a.themeSubOpen {
			subItems := a.menuItems(menuTheme)
			switch ev.Key() {
			case tcell.KeyEscape, tcell.KeyF10, tcell.KeyCtrlC:
				a.closeMenus()
			case tcell.KeyLeft, tcell.KeyBacktab:
				a.closeThemeSubmenu()
			case tcell.KeyRight, tcell.KeyTab:
				a.closeThemeSubmenu()
				a.cycleTopMenu(1)
			case tcell.KeyUp:
				if len(subItems) > 0 {
					next := a.themeSubCursor
					for step := 0; step < len(subItems); step++ {
						next--
						if next < 0 {
							next = len(subItems) - 1
						}
						if !subItems[next].separator {
							a.themeSubCursor = next
							a.themeSubFollowCursor = true
							a.syncMenuThemePreview()
							break
						}
					}
				}
			case tcell.KeyDown:
				if len(subItems) > 0 {
					next := a.themeSubCursor
					for step := 0; step < len(subItems); step++ {
						next = (next + 1) % len(subItems)
						if !subItems[next].separator {
							a.themeSubCursor = next
							a.themeSubFollowCursor = true
							a.syncMenuThemePreview()
							break
						}
					}
				}
			case tcell.KeyRune:
				if (ev.Rune() == 't' || ev.Rune() == 'T') && len(subItems) > 0 {
					delta := 1
					if ev.Rune() == 'T' {
						delta = -1
					}
					next := (a.themeSubCursor + delta + len(subItems)) % len(subItems)
					for tries := 0; tries < len(subItems) && subItems[next].separator; tries++ {
						next = (next + delta + len(subItems)) % len(subItems)
					}
					a.themeSubCursor = next
					a.themeSubFollowCursor = true
					a.applyTheme(subItems[next].label)
				}
			case tcell.KeyEnter:
				if a.themeSubCursor >= 0 && a.themeSubCursor < len(subItems) && subItems[a.themeSubCursor].action != nil {
					quit := subItems[a.themeSubCursor].action(a)
					a.closeMenus()
					return quit
				}
				a.closeMenus()
			}
			return false
		}
		items := a.menuItems(a.activeMenu)
		switch ev.Key() {
		case tcell.KeyEscape, tcell.KeyF10, tcell.KeyCtrlC:
			a.closeMenus()
		case tcell.KeyLeft, tcell.KeyBacktab:
			a.cancelThemePreview()
			if a.activeMenu == menuTheme {
				a.activeMenu = menuView
				a.menuScroll = 0
				a.menuCursor = 0
				for i, it := range a.menuItems(menuView) {
					if it.submenu == menuTheme {
						a.menuCursor = i
						break
					}
				}
				return false
			}
			a.cycleTopMenu(-1)
		case tcell.KeyRight, tcell.KeyTab:
			if ev.Key() == tcell.KeyRight && a.menuCursor >= 0 && a.menuCursor < len(items) && items[a.menuCursor].submenu == menuTheme {
				a.openThemeSubmenu()
				return false
			}
			a.cancelThemePreview()
			a.cycleTopMenu(1)
		case tcell.KeyUp:
			if len(items) > 0 {
				next := a.menuCursor
				for step := 0; step < len(items); step++ {
					next--
					if next < 0 {
						next = len(items) - 1
					}
					if !items[next].separator {
						a.menuCursor = next
						break
					}
				}
				a.menuFollowCursor = true
				a.syncMenuThemePreview()
			}
		case tcell.KeyDown:
			if len(items) > 0 {
				next := a.menuCursor
				for step := 0; step < len(items); step++ {
					next++
					if next >= len(items) {
						next = 0
					}
					if !items[next].separator {
						a.menuCursor = next
						break
					}
				}
				a.menuFollowCursor = true
				a.syncMenuThemePreview()
			}
		case tcell.KeyPgUp:
			if len(items) > 0 {
				next := max(0, a.menuCursor-10)
				for next > 0 && items[next].separator {
					next--
				}
				a.menuCursor = next
				a.menuFollowCursor = true
				a.syncMenuThemePreview()
			}
		case tcell.KeyPgDn:
			if len(items) > 0 {
				next := min(len(items)-1, a.menuCursor+10)
				for next < len(items)-1 && items[next].separator {
					next++
				}
				a.menuCursor = next
				a.menuFollowCursor = true
				a.syncMenuThemePreview()
			}
		case tcell.KeyHome:
			for i, it := range items {
				if !it.separator {
					a.menuCursor = i
					a.menuFollowCursor = true
					a.syncMenuThemePreview()
					break
				}
			}
		case tcell.KeyEnd:
			for i := len(items) - 1; i >= 0; i-- {
				if !items[i].separator {
					a.menuCursor = i
					a.menuFollowCursor = true
					a.syncMenuThemePreview()
					break
				}
			}
		case tcell.KeyRune:
			if id, ok := menuMnemonicFromKey(ev); ok {
				a.openMenu(id)
				return false
			}
			if a.activeMenu == menuTheme && (ev.Rune() == 't' || ev.Rune() == 'T') && len(items) > 0 {
				delta := 1
				if ev.Rune() == 'T' {
					delta = -1
				}
				next := (a.menuCursor + delta + len(items)) % len(items)
				for tries := 0; tries < len(items) && items[next].separator; tries++ {
					next = (next + delta + len(items)) % len(items)
				}
				a.menuCursor = next
				a.menuFollowCursor = true
				a.applyTheme(items[next].label)
			}
		case tcell.KeyEnter:
			if a.menuCursor >= 0 && a.menuCursor < len(items) && !items[a.menuCursor].separator {
				if items[a.menuCursor].submenu == menuTheme {
					a.openThemeSubmenu()
					return false
				}
				if items[a.menuCursor].action != nil {
					quit := items[a.menuCursor].action(a)
					a.closeMenus()
					return quit
				}
			}
			a.closeMenus()
		}
		return false
	}

	if a.showHelp {
		switch ev.Key() {
		case tcell.KeyEscape, tcell.KeyEnter, tcell.KeyCtrlC:
			a.showHelp = false
		case tcell.KeyRune:
			if ev.Rune() == '?' || ev.Rune() == 'q' {
				a.showHelp = false
			}
		}
		return false
	}

	bodyH := a.bodyH()

	if id, ok := menuMnemonicFromKey(ev); ok {
		a.openMenu(id)
		return false
	}

	switch ev.Key() {
	case tcell.KeyCtrlC:
		if a.agentRespOpen && a.agentRespLoading {
			a.closeAgentResponse()
			return false
		}
		if a.sel.active {
			a.copySelection()
			a.clearSelection()
			return false
		}
		return true
	case tcell.KeyCtrlP:
		a.showPalette = true
		a.paletteBuf = ""
		a.paletteIdx = 0
		return false
	case tcell.KeyCtrlF:
		a.openSearchModal(ctx, search.ScopeModified)
		return false
	case tcell.KeyCtrlG:
		if a.searchQuery != "" {
			a.jumpSearch(1)
		}
		return false
	case tcell.KeyCtrlR, tcell.KeyF5:
		a.reloadActiveView(ctx)
		return false
	case tcell.KeyF10:
		a.activeMenu = menuView
		a.menuCursor = 0
		return false
	case tcell.KeyEscape:
		if a.sel.active {
			a.clearSelection()
		} else if a.agentRespOpen && a.agentRespAnchored {
			a.closeAgentResponse()
		} else if a.searchQuery != "" {
			a.clearActiveSearch()
		} else if a.sidebarFilter != "" {
			a.clearSidebarFilter(false)
		}
	case tcell.KeyTab:
		a.cyclePaneFocus()
	case tcell.KeyBacktab:
		a.toggleCommitsSidebar()
	case tcell.KeyEnter:
		if a.focusSidebar {
			if a.showCommitsSidebar {
				a.commitRestore = commitViewAnchor{}
				a.pendingDiffAnchor = diffScrollAnchor{}
				a.selectCommit(a.commitsCursor)
			} else if !a.activateSidebarCursor() {
				a.focusSidebar = false
			}
		}
	case tcell.KeyUp:
		a.stepVertical(-1, ev.Modifiers()&tcell.ModShift != 0)
	case tcell.KeyDown:
		a.stepVertical(1, ev.Modifiers()&tcell.ModShift != 0)
	case tcell.KeyLeft:
		a.scrollHoriz(-4, bodyH)
	case tcell.KeyRight:
		a.scrollHoriz(4, bodyH)
	case tcell.KeyPgUp:
		if a.focusSidebar {
			a.stepFocusedSidebar(-a.sidebarPageStep(), ev.Modifiers()&tcell.ModShift != 0)
		} else {
			a.scrollToDiff(a.diffTargetY() - bodyH)
		}
		return false
	case tcell.KeyPgDn:
		if a.focusSidebar {
			a.stepFocusedSidebar(a.sidebarPageStep(), ev.Modifiers()&tcell.ModShift != 0)
		} else {
			a.scrollToDiff(a.diffTargetY() + bodyH)
		}
		return false
	case tcell.KeyHome:
		if a.focusSidebar {
			if a.showCommitsSidebar {
				if vis := a.filteredCommitIndices(); len(vis) > 0 {
					a.commitRestore = commitViewAnchor{}
					a.pendingDiffAnchor = diffScrollAnchor{}
					a.commitsCursor = vis[0]
					a.commitsScroll = 0
					a.commitsManualScroll = false
					a.selectCommitWithDelay(vis[0], commitSelectDebounce)
				}
			} else {
				a.sidebarCursor = 0
			}
		} else {
			a.scrollToDiff(0)
		}
		return false
	case tcell.KeyEnd:
		if a.focusSidebar {
			if a.showCommitsSidebar {
				if vis := a.filteredCommitIndices(); len(vis) > 0 {
					a.commitRestore = commitViewAnchor{}
					a.pendingDiffAnchor = diffScrollAnchor{}
					last := vis[len(vis)-1]
					a.commitsCursor = last
					a.commitsManualScroll = false
					a.selectCommitWithDelay(last, commitSelectDebounce)
				}
			} else if n := len(a.sidebarRows(a.sidebarWidth())); n > 0 {
				a.sidebarCursor = n - 1
			}
		} else {
			a.scrollToDiff(a.totalStreamRows())
		}
		return false
	case tcell.KeyRune:
		if ev.Modifiers()&(tcell.ModMeta|tcell.ModAlt|tcell.ModHyper) != 0 {
			switch ev.Rune() {
			case 'f', 'F':
				a.openSearchModal(ctx, search.ScopeModified)
				return false
			case 'g':
				if a.searchQuery != "" {
					if ev.Modifiers()&tcell.ModShift != 0 {
						a.jumpSearch(-1)
					} else {
						a.jumpSearch(1)
					}
				}
				return false
			case 'G':
				if a.searchQuery != "" {
					a.jumpSearch(-1)
				}
				return false
			}
		}
		switch ev.Rune() {
		case 'q', 'Q':
			return true
		case '?':
			a.showHelp = true
		case 'v':
			if a.focusSidebar && a.showCommitsSidebar {
				if a.commitsRangeAnchor < 0 {
					a.commitsRangeAnchor = a.commitsCursor
					a.statusMsg = "visual commit select (j/k to extend, right-click for actions, v/Esc clear)"
				} else {
					a.clearCommitRange()
					a.statusMsg = "selection cleared"
				}
			}
		case 'j':
			a.stepVertical(1, a.commitsRangeAnchor >= 0)
		case 'k':
			a.stepVertical(-1, a.commitsRangeAnchor >= 0)
			if !a.focusSidebar {
				a.clampScroll(bodyH)
			}
		case 'd':
			if a.focusSidebar {
				a.pageSidebar(1, true)
			} else {
				a.scrollToDiff(a.diffTargetY() + bodyH/2)
			}
			return false
		case 'u':
			if a.focusSidebar {
				a.pageSidebar(-1, true)
			} else {
				a.scrollToDiff(a.diffTargetY() - bodyH/2)
			}
			return false
		case ' ':
			if a.focusSidebar {
				if a.showCommitsSidebar {
					a.commitRestore = commitViewAnchor{}
					a.pendingDiffAnchor = diffScrollAnchor{}
					a.selectCommit(a.commitsCursor)
				} else {
					a.activateSidebarCursor()
				}
			} else {
				a.scrollToDiff(a.diffTargetY() + bodyH - 2)
				return false
			}
		case 'g':
			if a.focusSidebar {
				if a.showCommitsSidebar {
					if vis := a.filteredCommitIndices(); len(vis) > 0 {
						a.commitRestore = commitViewAnchor{}
						a.pendingDiffAnchor = diffScrollAnchor{}
						a.commitsCursor = vis[0]
						a.commitsScroll = 0
						a.commitsManualScroll = false
						a.selectCommitWithDelay(vis[0], commitSelectDebounce)
					}
				} else {
					a.sidebarCursor = 0
				}
			} else {
				a.scrollToDiff(0)
				return false
			}
		case 'G':
			if a.focusSidebar {
				if a.showCommitsSidebar {
					if vis := a.filteredCommitIndices(); len(vis) > 0 {
						a.commitRestore = commitViewAnchor{}
						a.pendingDiffAnchor = diffScrollAnchor{}
						last := vis[len(vis)-1]
						a.commitsCursor = last
						a.commitsManualScroll = false
						a.selectCommitWithDelay(last, commitSelectDebounce)
					}
				} else if n := len(a.sidebarRows(a.sidebarWidth())); n > 0 {
					a.sidebarCursor = n - 1
				}
			} else {
				a.scrollToDiff(a.totalStreamRows())
				return false
			}
		case 'h':
			a.scrollHoriz(-4, bodyH)
		case 'l':
			a.scrollHoriz(4, bodyH)
		case '1':
			a.setMode(changeset.ModeUnified)
		case '2':
			a.setMode(changeset.ModeSplit)
		case '3':
			a.setMode(changeset.ModeSmart)
		case '.':
			a.jumpFile(1)
		case ',':
			a.jumpFile(-1)
		case ']':
			a.jumpHunk(1)
		case '[':
			a.jumpHunk(-1)
		case '}':
			a.jumpNote(1)
		case '{':
			a.jumpNote(-1)
		case 's':
			a.showSidebar = !a.showSidebar
			if !a.showSidebar {
				a.focusSidebar = false
			}
			a.savePref(func(p *config.Preferences) { p.ShowSidebar = ptrBool(a.showSidebar) })
			a.rebuildLayoutPreservingActiveFile(nil)
		case 'm':
			if a.currentSplit() {
				a.setMode(changeset.ModeUnified)
			} else {
				a.setMode(changeset.ModeSplit)
			}
		case 'w':
			a.opts.Wrap = !a.opts.Wrap
			if a.opts.Wrap {
				a.scrollX = 0
			}
			a.savePref(func(p *config.Preferences) { p.Wrap = ptrBool(a.opts.Wrap) })
			a.statusMsg = fmt.Sprintf("wrap: %v", a.opts.Wrap)
		case 'W':
			a.toggleIgnoreWhitespace(ctx)
		case 'B':
			a.toggleBlame()
		case 'a':
			a.toggleStructural()
		case 't':
			a.cycleTheme(1)
		case 'T':
			a.cycleTheme(-1)
		case 'f':
			if !a.showSidebar && a.width >= 60 {
				a.showSidebar = true
				a.layout.rebuild(a.slots, a.currentSplit(), a.opts.HunkHeaders)
			}
			a.filterStartScrollY = a.scrollY
			a.inputMode = inputFilter
			a.inputBuf = a.sidebarFilter
		case '/':
			a.openSearchModal(ctx, search.ScopeModified)
		case 'n':
			if a.searchQuery != "" {
				a.jumpSearch(1)
			}
		case 'N':
			if a.searchQuery != "" {
				a.jumpSearch(-1)
			}
		case 'r':
			a.reloadActiveView(ctx)
		case 'c':
			if a.commitPromptBarHeight() > 0 {
				a.commitPromptFocused = true
				a.inputMode = inputNone
				a.inputBuf = ""
			} else if len(a.slots) > 0 {
				a.inputMode = inputNote
				a.inputBuf = ""
			}
		case 'i':
			if len(a.slots) > 0 {
				a.inputMode = inputNote
				a.inputBuf = ""
			}
		case 'z':
			a.toggleContextGap(ctx)
		case 'C':
			a.toggleCoverage()
		case 'S':
			a.toggleMovedBlocks()
		case 'M':
			a.toggleHideMermaid()
		case 'P':
			a.toggleRenderMarkdown()
		case 'I':
			a.toggleHideGoImports()
		case 'V':
			a.toggleCollapseGenerated()
		case 'U':
			a.jumpNextUncovered()
		case 'y':
			if a.sel.active {
				a.copySelection()
			} else if cur := a.activeFileIdx(); cur >= 0 && cur < len(a.slots) {
				p := a.slots[cur].entry.Path
				_ = copyToClipboard(p)
				a.statusMsg = "copied " + p
			}
		case 'Y':
			a.copyCommitForAgent(ctx)
		case 'o':
			a.openAgentPicker(ctx, sendKindCommit)
		case 'p':
			a.openAgentPicker(ctx, sendKindPointer)
		case 'A':
			if a.commitMeta != nil && a.reviews != nil {
				branch := reviewlog.CurrentBranch(ctx, a.opts.RepoDir)
				a.reviews.Approve(a.commitMeta.Hash, a.commitMeta.Short, a.commitMeta.Subject, a.commitMeta.Body, branch)
				_ = a.reviews.Save()
				a.statusMsg = "approved commit " + a.commitMeta.Short
			}
		case 'R':
			if a.commitMeta != nil {
				_ = copyToClipboard(a.commitMeta.RebaseCommand())
				a.statusMsg = "copied rebase cmd"
			}
		case ':':
			a.showPalette = true
			a.paletteBuf = ""
			a.paletteIdx = 0
		}
	}

	a.clampScroll(bodyH)
	if !a.focusSidebar {
		a.syncSidebarToActive()
	}
	return false
}

func (a *App) handleMouse(ev *tcell.EventMouse) {
	diag.RecordMouseEvent()
	mx, my := ev.Position()
	btns := ev.Buttons()
	a.hasMousePos = true
	a.lastMouseX = mx
	a.lastMouseY = my
	a.lastMouseBtns = btns
	defer func() {
		a.syncMouseCursorShape(mx, my, btns)
	}()
	if btns&tcell.Button1 == 0 {
		a.fileClickBtnDown = false
		a.sidebarBtnDown = false
		a.commitIDBtnDown = false
	} else if my != 0 || mx < a.commitIDHit[0] || mx >= a.commitIDHit[1] {
		a.lastCommitIDClickTime = time.Time{}
	}
	sw := a.sidebarWidth()
	sidebarX, _, diffX, diffW := a.sidebarBounds(a.width)
	inSidebar := sw > 0 && mx >= sidebarX && mx < sidebarX+sw
	sbX := diffX + diffW - 1
	wheel := a.wheelStepLines()

	// Runs before the overlay handlers so one gesture is tracked across them.
	if btns&(tcell.WheelUp|tcell.WheelDown) != 0 && a.swallowWheelInertia(ev) {
		if !inSidebar || a.peekOpen {
			// Keep holding the vertical lock so stray horizontal ticks stay rejected.
			a.allowWheelAxis(wheelAxisVertical, true)
		}
		return
	}
	if a.showHelp {
		if btns&tcell.Button1 != 0 {
			a.showHelp = false
		}
		return
	}
	if a.handleAgentPickerMouse(a.runCtx, mx, my, btns) {
		return
	}
	if a.ctxMenuOpen {
		a.handleContextMenuMouse(ev)
		return
	}
	if a.handlePeekMouse(mx, my, btns) {
		return
	}
	if a.handleSearchMouse(mx, my, btns) {
		return
	}
	// Route mouse wheel and clicks inside the open Command Palette instead of scrolling behind it.
	if a.showPalette {
		cmds := a.paletteCommands()
		if btns&tcell.WheelUp != 0 {
			if a.allowMenuWheelStep(-1) && a.paletteIdx > 0 {
				a.paletteIdx--
				a.syncPaletteThemePreview()
			}
		} else if btns&tcell.WheelDown != 0 {
			if a.allowMenuWheelStep(1) && a.paletteIdx < len(cmds)-1 {
				a.paletteIdx++
				a.syncPaletteThemePreview()
			}
		} else if btns&tcell.Button1 != 0 {
			bx, by, bw, bh := a.paletteBox[0], a.paletteBox[1], a.paletteBox[2], a.paletteBox[3]
			if bw <= 0 || mx < bx || mx >= bx+bw || my < by || my >= by+bh {
				a.cancelThemePreview()
				a.showPalette = false
				return
			}
			rowIdx := a.paletteStart + (my - (by + 3))
			if my >= by+3 && my < by+bh-1 && rowIdx >= 0 && rowIdx < len(cmds) {
				a.paletteIdx = rowIdx
				cmd := cmds[rowIdx]
				a.showPalette = false
				if !strings.HasPrefix(cmd.label, "Theme: ") {
					a.cancelThemePreview()
				}
				if cmd.action != nil && cmd.action(a) {
					a.quitRequested = true
				}
			}
		}
		return
	}
	// Handle marquee drag panning and click-release pause/resume toggle.
	if a.marqueeDragActive {
		if btns&tcell.Button1 == 0 {
			moved := a.marqueeDragMoved
			a.marqueeDragActive = false
			a.marqueeDragMoved = false
			if !moved {
				a.toggleMarqueePause()
			}
		} else {
			if mx != a.marqueeDragStartX {
				a.marqueeDragMoved = true
				a.panMarqueeTo(a.marqueeDragStartOff - (mx - a.marqueeDragStartX))
			}
		}
		return
	}
	// Horizontal scroll inside the moving commit summary pans left/right and pauses movement.
	if a.showCommitsSidebar && my == 0 && mx >= a.marqueeGap[0] && mx < a.marqueeGap[1] {
		if btns&tcell.WheelLeft != 0 {
			a.nudgeMarquee(-4)
			return
		}
		if btns&tcell.WheelRight != 0 {
			a.nudgeMarquee(4)
			return
		}
	}
	// Active drag of the docked agent drawer must run BEFORE handleAgentResponseMouse
	// so dragging downward or releasing inside the drawer is never swallowed.
	if a.draggingAgentDrawer {
		if btns&tcell.Button1 == 0 {
			a.draggingAgentDrawer = false
		} else {
			promptTop := a.height - 1 - a.commitPromptBarHeight()
			avail := promptTop - topBodyY - a.pinnedCommitHeaderHeight()
			maxH := max(4, avail-5)
			desired := promptTop - my
			if desired <= 2 {
				a.agentDrawerCollapsed = true
			} else {
				if desired > maxH {
					desired = maxH
				}
				a.agentDrawerCollapsed = false
				a.agentDrawerCustomH = desired
			}
			a.clampScroll(a.bodyH())
		}
		return
	}
	if a.agentRespOpen || len(a.agentRespBtns) > 0 {
		if a.handleAgentResponseMouse(ev) {
			return
		}
	}
	if btns&tcell.Button2 != 0 || btns&tcell.Button3 != 0 {
		a.openContextMenu(mx, my)
		return
	}
	// Route mouse wheel inside an open dropdown menu (and swallow wheel outside it)
	// so scrolling with a menu open never moves the diff behind it.
	if a.activeMenu != menuNone && (btns&tcell.WheelUp != 0 || btns&tcell.WheelDown != 0) {
		delta := 1
		if btns&tcell.WheelUp != 0 {
			delta = -1
		}
		if a.activeMenu == menuView && a.themeSubOpen {
			subItems := a.menuItems(menuTheme)
			if a.scrollDropdownByWheel(a.themeSubBox, subItems, mx, my, delta, &a.themeSubCursor, &a.themeSubScroll, &a.themeSubFollowCursor) {
				if len(subItems) <= dropdownMaxVisible(a.themeSubBox[1], a.height) {
					a.syncMenuThemePreview()
				}
				return
			}
		}
		items := a.menuItems(a.activeMenu)
		if a.scrollDropdownByWheel(a.menuBox, items, mx, my, delta, &a.menuCursor, &a.menuScroll, &a.menuFollowCursor) && a.activeMenu == menuTheme && len(items) <= dropdownMaxVisible(a.menuBox[1], a.height) {
			a.syncMenuThemePreview()
		}
		return
	}
	if btns&tcell.WheelUp != 0 {
		if a.commitPromptFocused && a.handlePromptSlashMouse(a.runCtx, mx, my, btns) {
			return
		}
		if a.scrollCommitHeaderAt(mx, my, -2) {
			a.focusSidebar = false
			return
		}
		if a.showCommitsSidebar && inSidebar {
			a.scrollCommitsBy(-1)
			return
		}
		if !inSidebar && !a.allowWheelAxis(wheelAxisVertical, true) {
			return
		}
		if !inSidebar && my >= a.diffTopY() && my < a.diffTopY()+a.bodyH() {
			a.focusSidebar = false
		}
		if a.useDirectWheel() {
			a.scrollDirectByWheel(-wheel, inSidebar)
		} else {
			a.scrollByWheel(-wheel, inSidebar)
		}
		return
	}
	if btns&tcell.WheelDown != 0 {
		if a.commitPromptFocused && a.handlePromptSlashMouse(a.runCtx, mx, my, btns) {
			return
		}
		if a.scrollCommitHeaderAt(mx, my, 2) {
			a.focusSidebar = false
			return
		}
		if a.showCommitsSidebar && inSidebar {
			a.scrollCommitsBy(1)
			return
		}
		if !inSidebar && !a.allowWheelAxis(wheelAxisVertical, true) {
			return
		}
		if !inSidebar && my >= a.diffTopY() && my < a.diffTopY()+a.bodyH() {
			a.focusSidebar = false
		}
		if a.useDirectWheel() {
			a.scrollDirectByWheel(wheel, inSidebar)
		} else {
			a.scrollByWheel(wheel, inSidebar)
		}
		return
	}
	if btns&tcell.Button1 != 0 {
		a.stopMomentum()
		a.resetWheelAxisLock()
	}
	if btns&tcell.WheelLeft != 0 {
		if inSidebar {
			return
		}
		bodyH := a.bodyH()
		canLeft := !a.opts.Wrap && a.scrollX > 0
		if a.allowWheelAxis(wheelAxisHorizontal, canLeft) {
			if my >= a.diffTopY() && my < a.diffTopY()+bodyH {
				a.focusSidebar = false
			}
			a.scrollHoriz(-a.horizWheelStepCols(), bodyH)
		}
		return
	}
	if btns&tcell.WheelRight != 0 {
		if inSidebar {
			return
		}
		bodyH := a.bodyH()
		canRight := !a.opts.Wrap && a.scrollX < a.visibleMaxScrollX(bodyH)
		if a.allowWheelAxis(wheelAxisHorizontal, canRight) {
			if my >= a.diffTopY() && my < a.diffTopY()+bodyH {
				a.focusSidebar = false
			}
			a.scrollHoriz(a.horizWheelStepCols(), bodyH)
		}
		return
	}
	// Click top menu bar labels (ignore while an active drag is in progress).
	if btns&tcell.Button1 != 0 && my == 0 && !a.draggingScrollbar && !a.draggingCommitHdr && !a.draggingAgentDrawer && !a.draggingSidebar && !a.sel.dragging {
		for _, sp := range a.menuSpecs() {
			if mx >= sp.left && mx < sp.left+sp.width {
				a.cancelThemePreview()
				// Dismiss any active text input/modal so keyboard input routes straight into the opened menu.
				a.commitPromptFocused = false
				a.inputMode = inputNone
				a.inputBuf = ""
				a.showPalette = false
				a.showHelp = false
				if a.activeMenu == sp.id {
					a.closeMenus()
				} else {
					a.themeSubOpen = false
					a.themeSubBox = [4]int{}
					a.activeMenu = sp.id
					if sp.id == menuTheme {
						a.menuCursor = a.activeThemeMenuIndex()
					} else {
						a.menuCursor = 0
					}
				}
				return
			}
		}
		for _, mp := range a.modePillHits {
			if mx >= mp.startX && mx < mp.endX {
				a.cancelThemePreview()
				a.commitPromptFocused = false
				a.inputMode = inputNone
				a.inputBuf = ""
				a.showPalette = false
				a.showHelp = false
				a.activeMenu = menuNone
				switch mp.id {
				case "diff":
					if a.showCommitsSidebar {
						a.toggleCommitsSidebar()
					}
				case "commits":
					if !a.showCommitsSidebar {
						a.toggleCommitsSidebar()
					}
				}
				return
			}
		}
		if a.commitHash != "" && a.commitCopyHit[1] > a.commitCopyHit[0] &&
			mx >= a.commitCopyHit[0] && mx < a.commitCopyHit[1] {
			a.copyCommitHash()
			a.activeMenu = menuNone
			return
		}
		if a.commitHash != "" && a.commitIDHit[1] > a.commitIDHit[0] &&
			mx >= a.commitIDHit[0] && mx < a.commitIDHit[1] {
			a.activeMenu = menuNone
			if !a.commitIDBtnDown {
				a.commitIDBtnDown = true
				now := time.Now()
				if !a.lastCommitIDClickTime.IsZero() && now.Sub(a.lastCommitIDClickTime) <= doubleClickMaxGap {
					a.lastCommitIDClickTime = time.Time{}
					a.copyCommitHash()
				} else {
					a.lastCommitIDClickTime = now
				}
			}
			return
		}
		if a.showCommitsSidebar && a.marqueeGap[1] > a.marqueeGap[0] &&
			mx >= a.marqueeGap[0] && mx < a.marqueeGap[1] &&
			a.marqueeText != "" && textDisplayWidth(a.marqueeText) > (a.marqueeGap[1]-a.marqueeGap[0]) {
			a.marqueeDragActive = true
			a.marqueeDragMoved = false
			a.marqueeDragStartX = mx
			a.marqueeDragStartOff = a.currentMarqueeOffset()
			a.cancelThemePreview()
			a.activeMenu = menuNone
			return
		}
		a.cancelThemePreview()
		a.activeMenu = menuNone
		return
	}
	// Track hover over top menu labels when no dropdown is open.
	if btns == tcell.ButtonNone && a.activeMenu == menuNone {
		nextHover := menuNone
		if my == 0 && a.width >= 60 {
			for _, sp := range a.menuSpecs() {
				if mx >= sp.left && mx < sp.left+sp.width {
					nextHover = sp.id
					break
				}
			}
		}
		a.hoveredMenu = nextHover
	}
	// Hover inside an open top dropdown menu updates the highlighted item immediately;
	// hovering another menu label on row 0 switches straight to that menu (desktop behavior).
	if btns == tcell.ButtonNone && a.activeMenu != menuNone {
		if my == 0 && a.width >= 60 {
			for _, sp := range a.menuSpecs() {
				if mx >= sp.left && mx < sp.left+sp.width {
					if sp.id != a.activeMenu {
						a.closeThemeSubmenu()
						a.cancelThemePreview()
						a.activeMenu = sp.id
						a.menuCursor = 0
						a.menuScroll = 0
						if sp.id == menuTheme {
							a.syncMenuThemePreview()
						}
					}
					return
				}
			}
		}
		// Hover inside the open cascading Theme submenu updates preview live.
		if a.activeMenu == menuView && a.themeSubOpen {
			sx, sy, sw, sh := a.themeSubBox[0], a.themeSubBox[1], a.themeSubBox[2], a.themeSubBox[3]
			if sw > 0 && sh > 0 && mx >= sx && mx < sx+sw && my >= sy+1 && my < sy+sh-1 {
				subItems := a.menuItems(menuTheme)
				idx := a.themeSubScroll + (my - (sy + 1))
				if idx >= 0 && idx < len(subItems) && !subItems[idx].separator && idx != a.themeSubCursor {
					a.themeSubCursor = idx
					a.syncMenuThemePreview()
				}
				return
			}
		}
		items := a.menuItems(a.activeMenu)
		bx, by, bw, bh := a.menuBox[0], a.menuBox[1], a.menuBox[2], a.menuBox[3]
		if bw > 0 && bh > 0 && mx >= bx && mx < bx+bw && my >= by+1 && my < by+bh-1 {
			idx := a.menuScroll + (my - (by + 1))
			if idx >= 0 && idx < len(items) && !items[idx].separator {
				if idx != a.menuCursor {
					a.menuCursor = idx
					if a.activeMenu == menuTheme {
						a.syncMenuThemePreview()
					}
				}
				// Hovering "Theme ▸" inside View cascades the Theme submenu beside View;
				// hovering any other View item closes it and cancels preview.
				if a.activeMenu == menuView {
					if items[idx].submenu == menuTheme {
						if !a.themeSubOpen {
							a.openThemeSubmenu()
						}
					} else if a.themeSubOpen {
						a.closeThemeSubmenu()
					}
				}
			}
		}
		return
	}
	// Click dropdown item when open (check cascading Theme submenu first; outside dismisses both).
	if btns&tcell.Button1 != 0 && a.activeMenu != menuNone {
		if a.activeMenu == menuView && a.themeSubOpen {
			sx, sy, sw, sh := a.themeSubBox[0], a.themeSubBox[1], a.themeSubBox[2], a.themeSubBox[3]
			if sw > 0 && sh > 0 && mx >= sx && mx < sx+sw && my >= sy+1 && my < sy+sh-1 {
				subItems := a.menuItems(menuTheme)
				idx := a.themeSubScroll + (my - (sy + 1))
				if idx >= 0 && idx < len(subItems) && !subItems[idx].separator && subItems[idx].action != nil {
					if subItems[idx].action(a) {
						a.quitRequested = true
					}
				}
				a.closeMenus()
				return
			}
		}
		items := a.menuItems(a.activeMenu)
		bx, by, bw, bh := a.menuBox[0], a.menuBox[1], a.menuBox[2], a.menuBox[3]
		inBox := bw > 0 && bh > 0 && mx >= bx && mx < bx+bw && my >= by+1 && my < by+bh-1
		if inBox {
			idx := a.menuScroll + (my - (by + 1))
			if idx >= 0 && idx < len(items) && !items[idx].separator {
				if items[idx].submenu == menuTheme {
					if !a.themeSubOpen {
						a.openThemeSubmenu()
					}
					return
				}
				if items[idx].action != nil && items[idx].action(a) {
					a.quitRequested = true
				}
			}
		}
		a.closeMenus()
		return
	}
	// Handle dragging the vertical sidebar border divider to resize the left list.
	if a.draggingSidebar {
		if btns&tcell.Button1 == 0 {
			a.draggingSidebar = false
		} else {
			minW := 20
			if a.showCommitsSidebar {
				minW = 24
			}
			maxW := max(minW, a.width-30)
			if mx < minW/2 {
				if !a.sidebarCollapsed {
					a.sidebarCollapsed = true
					a.commitCardCache = nil
					a.commitHdrCacheW = 0
					a.rebuildLayoutPreservingActiveFile(nil)
				}
				return
			}
			desired := mx
			if desired < minW {
				desired = minW
			}
			if desired > maxW {
				desired = maxW
			}
			if a.sidebarCollapsed || desired != a.sidebarCustomW {
				a.sidebarCollapsed = false
				a.sidebarCustomW = desired
				a.commitCardCache = nil
				a.commitHdrCacheW = 0
				a.rebuildLayoutPreservingActiveFile(nil)
			}
		}
		return
	}
	// Handle dragging the bottom border of the pinned commit comment/header card.
	if a.draggingCommitHdr {
		if btns&tcell.Button1 == 0 {
			a.draggingCommitHdr = false
		} else if a.commitMeta != nil && a.commitHdrBox[3] > 0 {
			avail := a.height - topBodyY - 1 - a.commitPromptBarHeight()
			hardMax := max(1, avail-8)
			if allLen := len(a.commitHeaderLines(*a.commitMeta)); allLen > 0 && allLen < hardMax {
				hardMax = allLen
			}
			desired := my - a.commitHdrBox[1] - 1
			if desired <= 0 {
				a.commitHdrCollapsed = true
				a.clampScroll(a.bodyH())
				return
			}
			if desired > hardMax {
				desired = hardMax
			}
			a.commitHdrCollapsed = false
			a.commitHdrCustomRows = desired
			a.clampScroll(a.bodyH())
		}
		return
	}
	// Handle vertical scrollbar dragging (tracks mouse even if cursor drifts left off the scrollbar column
	// or above/below the diff body onto the commit header border).
	bodyH := a.bodyH()
	total := a.totalStreamRows()
	maxScr := a.maxDiffScroll(bodyH)
	if a.draggingScrollbar {
		if btns&tcell.Button1 == 0 {
			a.draggingScrollbar = false
		} else {
			if maxScr > 0 && bodyH > 2 {
				a.noteManualDiffScroll()
				a.stopMomentum()
				if ev.Modifiers()&(tcell.ModCtrl|tcell.ModShift) != 0 {
					// Fine-scrub mode: Ctrl+drag (or Shift+drag where forwarded) scrolls by half-page steps per row.
					dy := my - a.scrollbarLastY
					if dy != 0 {
						step := max(1, bodyH/2)
						a.scrollY += dy * step
						a.scrollbarLastY = my
					}
				} else {
					_, thumbH, _ := scrollbarMetricsWithMax(bodyH, total, a.scrollY, maxScr)
					maxScroll := maxScr
					travel := max(1, bodyH-thumbH)
					targetPos := (my - a.diffTopY()) - a.scrollbarGrabOffset
					if targetPos < 0 {
						targetPos = 0
					}
					if targetPos > travel {
						targetPos = travel
					}
					a.scrollY = (targetPos * maxScroll) / travel
					a.scrollbarLastY = my
				}
				a.clampScroll(bodyH)
				if !a.focusSidebar {
					a.syncSidebarToActive()
				}
			}
			return
		}
	}
	if a.sel.dragging {
		if btns&tcell.Button1 == 0 {
			a.finishSelection()
		} else {
			a.updateSelection(mx, my)
		}
		return
	}
	// Start dragging the vertical sidebar border divider (only when no other drag is active).
	if btns&tcell.Button1 != 0 && (a.sidebarWidth() > 0 || a.sidebarCollapsed) {
		_, borderX, _, _ := a.sidebarBounds(a.width)
		if borderX >= 0 && mx == borderX && my >= topBodyY && my < a.height-1 {
			a.commitPromptFocused = false
			now := a.currentNow()
			if !a.lastSidebarClick.IsZero() && now.Sub(a.lastSidebarClick) <= 400*time.Millisecond {
				a.lastSidebarClick = time.Time{}
				if a.sidebarCollapsed {
					a.sidebarCollapsed = false
					a.sidebarCustomW = a.prevSidebarW
				} else {
					a.prevSidebarW = a.sidebarWidth()
					a.sidebarCollapsed = true
				}
				a.commitCardCache = nil
				a.commitHdrCacheW = 0
				a.rebuildLayoutPreservingActiveFile(nil)
				return
			}
			a.lastSidebarClick = now
			a.draggingSidebar = true
			return
		}
	}
	// Start dragging the top border of the docked bottom agent response drawer.
	if btns&tcell.Button1 != 0 && a.agentRespOpen && !a.agentRespAnchored && a.agentRespBox[2] > 0 && a.agentRespBox[3] > 0 {
		bx, by, bw := a.agentRespBox[0], a.agentRespBox[1], a.agentRespBox[2]
		if my == by && mx >= bx && mx < bx+bw {
			a.commitPromptFocused = false
			now := a.currentNow()
			if !a.lastAgentDrawerClick.IsZero() && now.Sub(a.lastAgentDrawerClick) <= 400*time.Millisecond {
				a.lastAgentDrawerClick = time.Time{}
				if a.agentDrawerCollapsed {
					a.agentDrawerCollapsed = false
					a.agentDrawerCustomH = a.prevAgentDrawerH
				} else {
					a.prevAgentDrawerH = a.agentDrawerCustomH
					a.agentDrawerCollapsed = true
				}
				a.clampScroll(a.bodyH())
				return
			}
			a.lastAgentDrawerClick = now
			a.draggingAgentDrawer = true
			return
		}
	}
	// Start dragging the bottom border of the pinned commit comment/header card (only when no other drag is active).
	if btns&tcell.Button1 != 0 && a.showCommitsSidebar && a.commitMeta != nil && a.commitHdrBox[2] > 0 && a.commitHdrBox[3] > 0 {
		bx, by, bw, bh := a.commitHdrBox[0], a.commitHdrBox[1], a.commitHdrBox[2], a.commitHdrBox[3]
		if my == by+bh-1 && mx >= bx && mx < bx+bw {
			a.commitPromptFocused = false
			now := a.currentNow()
			if !a.lastCommitHdrClick.IsZero() && now.Sub(a.lastCommitHdrClick) <= 400*time.Millisecond {
				a.lastCommitHdrClick = time.Time{}
				if a.commitHdrCollapsed {
					a.commitHdrCollapsed = false
					a.commitHdrCustomRows = a.prevCommitHdrRows
				} else {
					a.prevCommitHdrRows = a.commitHdrCustomRows
					a.commitHdrCollapsed = true
				}
				a.clampScroll(a.bodyH())
				return
			}
			a.lastCommitHdrClick = now
			a.draggingCommitHdr = true
			return
		}
	}
	diffTop := a.diffTopY()
	diffEnd := diffTop + bodyH
	// Click vertical scrollbar thumb to start dragging, or track to jump and drag.
	if btns&tcell.Button1 != 0 && mx == sbX && my >= diffTop && my < diffEnd && maxScr > 0 && bodyH > 2 {
		a.focusSidebar = false
		a.commitPromptFocused = false
		a.stopMomentum()
		_, thumbH, _ := scrollbarMetricsWithMax(bodyH, total, a.scrollY, maxScr)
		maxScroll := maxScr
		clampedY := min(max(0, a.scrollY), maxScroll)
		thumbPos := 0
		if maxScroll > 0 && bodyH > thumbH {
			thumbPos = (clampedY * (bodyH - thumbH)) / maxScroll
		}
		a.draggingScrollbar = true
		a.scrollbarLastY = my
		relY := my - diffTop
		if relY >= thumbPos && relY < thumbPos+thumbH {
			a.scrollbarGrabOffset = relY - thumbPos
		} else {
			a.scrollbarGrabOffset = thumbH / 2
			travel := max(1, bodyH-thumbH)
			targetPos := relY - a.scrollbarGrabOffset
			if targetPos < 0 {
				targetPos = 0
			}
			if targetPos > travel {
				targetPos = travel
			}
			a.scrollToDiff((targetPos * maxScroll) / travel)
		}
		return
	}
	// Click permanent commit-mode prompt bar to focus typing (aligned under right diff pane when sidebar is visible).
	if promptH := a.commitPromptBarHeight(); promptH > 0 {
		promptTop := a.height - 1 - promptH
		promptStartX := 0
		if diffX > 0 && diffW >= 20 {
			promptStartX = diffX
		}
		if btns&tcell.Button1 != 0 && mx >= promptStartX && my >= promptTop && my < a.height-1 {
			a.focusSidebar = false
			a.commitPromptFocused = true
			a.ensurePromptCursorClamped()
			a.inputMode = inputNone
			a.inputBuf = ""
			a.activeMenu = menuNone
			return
		}
		if a.commitPromptFocused && (btns&(tcell.WheelUp|tcell.WheelDown) != 0) {
			if a.handlePromptSlashMouse(a.runCtx, mx, my, btns) {
				return
			}
		}
		if btns&tcell.Button1 != 0 && my < promptTop && a.commitPromptFocused {
			if a.handlePromptSlashMouse(a.runCtx, mx, my, btns) {
				return
			}
			a.commitPromptFocused = false
		}
	}
	// Click footer controls ([AST], [unified/split], [md], [?], [filter: <q> ×]).
	if btns&tcell.Button1 != 0 && my == a.height-1 {
		if a.astBtnHit[1] > a.astBtnHit[0] && mx >= a.astBtnHit[0] && mx < a.astBtnHit[1] {
			a.toggleStructural()
			return
		}
		if a.footerModeHit[1] > a.footerModeHit[0] && mx >= a.footerModeHit[0] && mx < a.footerModeHit[1] {
			if a.opts.Mode == changeset.ModeSplit {
				a.setMode(changeset.ModeUnified)
			} else {
				a.setMode(changeset.ModeSplit)
			}
			return
		}
		if a.footerMDHit[1] > a.footerMDHit[0] && mx >= a.footerMDHit[0] && mx < a.footerMDHit[1] {
			a.toggleRenderMarkdown()
			return
		}
		if a.footerHelpHit[1] > a.footerHelpHit[0] && mx >= a.footerHelpHit[0] && mx < a.footerHelpHit[1] {
			a.showHelp = !a.showHelp
			return
		}
		if a.filterClearHit[1] > a.filterClearHit[0] && mx >= a.filterClearHit[0] && mx < a.filterClearHit[1] {
			a.clearSidebarFilter(false)
			a.statusMsg = "filter cleared"
			return
		}
		if a.findPillOpenHit[1] > a.findPillOpenHit[0] && mx >= a.findPillOpenHit[0] && mx < a.findPillOpenHit[1] {
			a.openSearchModal(a.runCtx, search.ScopeModified)
			return
		}
		if a.findPillPrevHit[1] > a.findPillPrevHit[0] && mx >= a.findPillPrevHit[0] && mx < a.findPillPrevHit[1] {
			a.jumpSearch(-1)
			return
		}
		if a.findPillNextHit[1] > a.findPillNextHit[0] && mx >= a.findPillNextHit[0] && mx < a.findPillNextHit[1] {
			a.jumpSearch(1)
			return
		}
		if a.findPillClearHit[1] > a.findPillClearHit[0] && mx >= a.findPillClearHit[0] && mx < a.findPillClearHit[1] {
			a.clearActiveSearch()
			return
		}
	}
	// Allow clicking links (e.g. #3134 issue refs) or drag-selecting text inside the pinned commit header card.
	if btns&tcell.Button1 != 0 && mx >= diffX && mx < diffX+diffW && my >= topBodyY && my < diffTop {
		a.focusSidebar = false
		for _, lh := range a.linkHits {
			if lh.y == my && mx >= lh.startX && mx < lh.endX {
				a.openLink(lh.url)
				return
			}
		}
		if a.startSelection(mx, my) {
			return
		}
	}
	// Click diff pane expand/collapse context gap bars (top ⇡, middle ↕, bottom ⇣, expanded ×).
	if btns&tcell.Button1 != 0 && mx >= diffX && mx < sbX && my >= diffTop && my < diffEnd {
		a.focusSidebar = false
		for _, fh := range a.fileActionHits {
			if fh.y == my && mx >= fh.startX && mx < fh.endX {
				if fh.fileIdx >= 0 && fh.fileIdx < len(a.slots) {
					switch fh.action {
					case fileActCopy:
						p := a.slots[fh.fileIdx].entry.Path
						_ = copyToClipboard(p)
						a.statusMsg = "copied " + p
					case fileActCollapse:
						a.toggleSlotCollapsed(fh.fileIdx)
					default:
						a.toggleAllContextInFile(a.runCtx, fh.fileIdx)
					}
				}
				return
			}
		}
		for _, fbh := range a.fileBarHits {
			if fbh.y == my && mx >= fbh.startX && mx < fbh.endX {
				if a.registerFileClick(fileClickAreaFileBar, fbh.fileIdx, time.Now()) {
					a.openPDFSlot(a.runCtx, fbh.fileIdx)
				}
				return
			}
		}
		for _, lh := range a.linkHits {
			if lh.y == my && mx >= lh.startX && mx < lh.endX {
				a.openLink(lh.url)
				return
			}
		}
		for _, bh := range a.blameHits {
			if bh.y == my && mx >= bh.startX && mx < bh.endX {
				now := time.Now()
				if !a.lastBlameClickTime.IsZero() &&
					a.lastBlameClickY == my &&
					a.lastBlameClickAuth == bh.author &&
					now.Sub(a.lastBlameClickTime) <= doubleClickMaxGap {
					a.lastBlameClickTime = time.Time{}
					_ = copyToClipboard(bh.author)
					a.statusMsg = "copied " + bh.author
				} else {
					a.lastBlameClickTime = now
					a.lastBlameClickY = my
					a.lastBlameClickAuth = bh.author
				}
				return
			}
		}
		var fallbackGap *gapHit
		for i := range a.gapHits {
			gh := &a.gapHits[i]
			if gh.y != my {
				continue
			}
			if gh.endX > gh.startX {
				if mx >= gh.startX && mx < gh.endX {
					a.toggleSpecificGapAction(a.runCtx, gh.fileIdx, gh.hunkIdx, gh.action)
					return
				}
				continue
			}
			if fallbackGap == nil {
				fallbackGap = gh
			}
		}
		if fallbackGap != nil {
			a.toggleSpecificGapAction(a.runCtx, fallbackGap.fileIdx, fallbackGap.hunkIdx, fallbackGap.action)
			return
		}
		// Double-click a +/- gutter sign to select the entire contiguous addition/deletion block.
		if a.selectSignBlockAt(mx, my, time.Now()) {
			return
		}
		// Click (or Ctrl/Shift+Click) a line number to select a line or line range like GitHub.
		if a.selectLineNumberAt(mx, my, ev.Modifiers()&(tcell.ModCtrl|tcell.ModShift) != 0) {
			return
		}
		// Start drag-selection on diff code text (gutters excluded; side-locked in split view).
		if a.startSelection(mx, my) {
			return
		}
	}
	if btns&tcell.Button1 != 0 && inSidebar && my >= topBodyY && my < a.height-1 {
		a.focusSidebar = true
		if a.showCommitsSidebar {
			for _, ch := range a.commitHits {
				if my >= ch.startY && my < ch.endY {
					a.commitRestore = commitViewAnchor{}
					a.pendingDiffAnchor = diffScrollAnchor{}
					// Accept Ctrl+Click as well as Shift+Click because terminals
					// often intercept Shift+Click for raw text selection.
					if ev.Modifiers()&(tcell.ModShift|tcell.ModCtrl) != 0 {
						if a.commitsRangeAnchor < 0 {
							a.commitsRangeAnchor = a.commitsCursor
						}
						a.commitsCursor = ch.idx
					} else {
						a.clearCommitRange()
						a.selectCommit(ch.idx)
					}
					return
				}
			}
			return
		}
		if a.sidebarBtnDown {
			return
		}
		a.sidebarBtnDown = true
		row := a.sidebarScroll + (my - topBodyY)
		rows := a.sidebarRows(sw)
		if row >= 0 && row < len(rows) {
			item := rows[row]
			a.sidebarCursor = row
			a.activateSidebarCursor()
			if item.kind == sidebarRowFile && a.registerFileClick(fileClickAreaSidebar, item.fileIdx, time.Now()) {
				a.openPDFSlot(a.runCtx, item.fileIdx)
			}
		}
	}
}

func (a *App) scrollSidebarBy(delta, sw int) {
	rows := a.sidebarRows(sw)
	if len(rows) == 0 {
		return
	}
	h := a.sidebarPanelH()
	a.sidebarManualScroll = true
	a.sidebarScroll += delta
	maxScroll := len(rows) - h
	if maxScroll < 0 {
		maxScroll = 0
	}
	if a.sidebarScroll > maxScroll {
		a.sidebarScroll = maxScroll
	}
	if a.sidebarScroll < 0 {
		a.sidebarScroll = 0
	}
}

func (a *App) sidebarPageStep() int {
	if a.showCommitsSidebar {
		return max(1, a.commitsCardViewportH()/commitCardHeight)
	}
	return max(1, a.sidebarPanelH())
}

func (a *App) stepFocusedSidebar(delta int, shift bool) {
	if a.showCommitsSidebar {
		if shift {
			if a.commitsRangeAnchor < 0 {
				a.commitsRangeAnchor = a.commitsCursor
			}
			a.moveCommitsCursor(delta)
		} else {
			a.clearCommitRange()
			a.moveCommitsCursor(delta)
			a.selectCommitWithDelay(a.commitsCursor, commitSelectDebounce)
		}
		return
	}
	a.moveSidebar(delta)
}

func (a *App) stepVertical(delta int, shift bool) {
	if a.focusSidebar {
		a.stepFocusedSidebar(delta, shift)
		return
	}
	a.noteManualDiffScroll()
	a.stopMomentum()
	a.pendingDiffAnchor = diffScrollAnchor{}
	a.scrollY += delta
}

func (a *App) pageSidebar(dir int, half bool) {
	step := a.sidebarPageStep()
	if half {
		step = max(1, step/2)
	}
	a.stepFocusedSidebar(dir*step, false)
}

func (a *App) moveSidebar(delta int) {
	rows := a.sidebarRows(a.sidebarWidth())
	if len(rows) == 0 {
		return
	}
	a.sidebarManualScroll = false
	a.sidebarCursor += delta
	if a.sidebarCursor < 0 {
		a.sidebarCursor = 0
	}
	if a.sidebarCursor >= len(rows) {
		a.sidebarCursor = len(rows) - 1
	}
}

// stepFilterCursor moves between file rows while typing in the sidebar filter
// bar and previews the newly selected file immediately in the diff pane.
func (a *App) stepFilterCursor(delta int) {
	if a.showCommitsSidebar {
		a.moveCommitsCursor(delta)
		a.selectCommitWithDelay(a.commitsCursor, commitSelectDebounce)
		return
	}
	rows := a.sidebarRows(a.sidebarWidth())
	if len(rows) == 0 {
		if delta < 0 {
			a.scrollY--
		} else {
			a.scrollY++
		}
		a.clampScroll(a.bodyH())
		return
	}
	a.sidebarManualScroll = false
	cur := a.sidebarCursor
	if cur < 0 {
		cur = 0
	} else if cur >= len(rows) {
		cur = len(rows) - 1
	}
	onDir := rows[cur].kind == sidebarRowDir
	active := a.activeFileIdx()
	next := cur
	for {
		next += delta
		if next < 0 || next >= len(rows) {
			return
		}
		if rows[next].kind == sidebarRowFile {
			if onDir && rows[next].fileIdx == active {
				continue
			}
			a.sidebarCursor = next
			a.scrollY = a.streamCommitHeaderHeight() + a.layout.offsets[rows[next].fileIdx]
			a.clampScroll(a.bodyH())
			return
		}
	}
}

// activateSidebarCursor toggles a directory row (returning true) or jumps to a file row (false).
func (a *App) activateSidebarCursor() bool {
	rows := a.sidebarRows(a.sidebarWidth())
	if a.sidebarCursor < 0 || a.sidebarCursor >= len(rows) {
		return false
	}
	a.stopMomentum()
	item := rows[a.sidebarCursor]
	targetIdx := -1
	if item.kind == sidebarRowDir {
		if resolveSidebarTreeMode(a.sidebarWidth()) {
			a.toggleSidebarDir(item.dirPath)
			return true
		}
		// In flat grouped mode, jump to the first file in this group if present.
		if a.sidebarCursor+1 < len(rows) && rows[a.sidebarCursor+1].kind == sidebarRowFile {
			targetIdx = rows[a.sidebarCursor+1].fileIdx
		}
	} else {
		targetIdx = item.fileIdx
	}
	if targetIdx >= 0 && targetIdx < len(a.slots) {
		if item.kind == sidebarRowFile && a.slots[targetIdx].collapsed && a.slots[targetIdx].autoCollapsed {
			a.slots[targetIdx].collapsed = false
			a.slots[targetIdx].autoCollapsed = false
			a.slots[targetIdx].userToggledCollapse = true
			a.layout.updateFile(a.slots, targetIdx, a.currentSplit(), a.opts.HunkHeaders)
			a.enqueueVisible()
		}
		a.scrollY = a.streamCommitHeaderHeight() + a.layout.offsets[targetIdx]
		a.clampScroll(a.bodyH())
		if a.hasPendingLoadsThrough(targetIdx) {
			a.pendingDiffAnchor = diffScrollAnchor{
				active:      true,
				gen:         a.generation,
				filePath:    a.slots[targetIdx].entry.Path,
				localOffset: 0,
			}
		} else {
			a.pendingDiffAnchor = diffScrollAnchor{}
		}
	}
	return false
}

func isSmoothJumpKey(ev *tcell.EventKey) bool {
	switch ev.Key() {
	case tcell.KeyPgUp, tcell.KeyPgDn, tcell.KeyHome, tcell.KeyEnd:
		return true
	case tcell.KeyRune:
		if ev.Modifiers()&(tcell.ModMeta|tcell.ModAlt|tcell.ModHyper) != 0 {
			return false
		}
		switch ev.Rune() {
		case '[', ']', ',', '.', 'd', 'u', ' ', 'g', 'G':
			return true
		}
	}
	return false
}

// handleKeyEvent mirrors the main event loop's key dispatch, preserving pending
// smooth-scroll targets across repeated navigation keys ([ / ] / , / . / d / u / PgUp / PgDn).
func (a *App) handleKeyEvent(ctx context.Context, ev *tcell.EventKey) bool {
	captured := a.inputMode != inputNone || a.showAgentPicker || a.commitPromptFocused ||
		a.showHelp || a.showSearchModal || a.showPalette || a.activeMenu != menuNone
	typing := a.inputMode != inputNone || a.commitPromptFocused
	if (!captured && isVerticalNavKey(ev)) || (!typing && isListNavKey(ev)) {
		a.cancelWheelInertia(a.eventTime(ev))
	}
	if captured || a.focusSidebar || !isSmoothJumpKey(ev) {
		a.stopMomentum()
	}
	before := a.openOverlays()
	quit := a.handleKey(ctx, ev)
	if a.openOverlays() != before {
		// The gesture was aimed at whatever was on top before this key.
		a.cancelWheelInertia(a.eventTime(ev))
	}
	return quit
}

func (a *App) syncSidebarToFile(fileIdx int) {
	if a.focusSidebar {
		return
	}
	a.sidebarManualScroll = false
	if fileIdx >= 0 && fileIdx < len(a.slots) && len(a.collapsedDirs) > 0 {
		if a.expandAncestors(a.slots[fileIdx].entry.Path) {
			a.sidebarRowsDirty = true
		}
	}
	_ = a.sidebarRows(a.sidebarWidth())
	if pos, ok := a.sidebarFileToRow[fileIdx]; ok {
		a.sidebarCursor = pos
	}
}

func (a *App) syncSidebarToActive() {
	a.syncSidebarToFile(a.activeFileIdx())
}

// hunkLandingOffset returns the local row of hunk hi's visible @@ header bar,
// accounting for merged collapsed-gap + @@ bars that sit 1 row above hunkOffsets[hi].
func hunkLandingOffset(slot *fileSlot, hi int) int {
	if hi < 0 || hi >= len(slot.hunkOffsets) {
		return 0
	}
	// Keep the file header visible right above hunk 0 unless context lines were
	// expanded above hunk 0, so ] and [ never double-stop on file header -> @@.
	if hi == 0 && slot.expandedGaps[0].revealed() == 0 {
		return 0
	}
	off := slot.hunkOffsets[hi]
	if hi > 0 && hunkHasInlineGap(slot, hi) && off > 0 {
		prev := slot.diff.Hunks[hi-1]
		gap := slot.diff.Hunks[hi].NewStart - (prev.NewStart + prev.NewCount)
		st := slot.expandedGaps[hi]
		if gap-st.revealed() > 0 && len(st.bottomLines) == 0 {
			return off - 1
		}
	}
	return off
}

func (a *App) jumpFile(delta int) {
	if len(a.slots) == 0 {
		return
	}
	row := a.diffTargetY() - a.streamCommitHeaderHeight()
	if row < 0 {
		row = 0
	}
	cur, _ := a.layout.locate(row)
	next := cur + delta
	if next < 0 {
		next = 0
	}
	if next >= len(a.slots) {
		next = len(a.slots) - 1
	}
	key := '.'
	if delta < 0 {
		key = ','
	}
	a.jumpToDiff(key, a.streamCommitHeaderHeight()+a.layout.offsets[next])
	prevFocus := a.focusSidebar
	a.focusSidebar = false
	a.syncSidebarToFile(next)
	a.focusSidebar = prevFocus
}

func (a *App) jumpHunk(delta int) {
	if len(a.slots) == 0 {
		return
	}
	hdrH := a.streamCommitHeaderHeight()
	curTarget := a.diffTargetY()
	streamRow := curTarget - hdrH
	if streamRow < 0 {
		streamRow = 0
	}
	cur, _ := a.layout.locate(streamRow)
	slot := &a.slots[cur]
	key := ']'
	if delta < 0 {
		key = '['
	}

	skipHidden := a.opts.HideMermaid || a.opts.HideGoImports
	isJumpableHunk := func(s *fileSlot, hi int) bool {
		if !skipHidden || s.diff == nil || hi < 0 || hi >= len(s.diff.Hunks) {
			return true
		}
		return hunkHasVisibleDiff(s.diff.Hunks[hi])
	}

	if delta > 0 {
		for hi := range slot.hunkOffsets {
			if !isJumpableHunk(slot, hi) {
				continue
			}
			target := hdrH + a.layout.offsets[cur] + hunkLandingOffset(slot, hi)
			if target > curTarget {
				a.jumpToDiff(key, target)
				return
			}
		}
		// Advance to the next file's first hunk (skipping loaded 0-hunk/binary/hidden-only files);
		// do not loop back to the top of the last file.
		for next := cur + 1; next < len(a.slots); next++ {
			ns := &a.slots[next]
			if ns.collapsed || (ns.diff != nil && ns.diff.Loaded && len(ns.hunkOffsets) == 0) {
				continue
			}
			firstHi := 0
			if ns.diff != nil && ns.diff.Loaded {
				firstHi = -1
				for hi := range ns.hunkOffsets {
					if isJumpableHunk(ns, hi) {
						firstHi = hi
						break
					}
				}
				if firstHi < 0 {
					continue
				}
			}
			a.jumpToDiff(key, hdrH+a.layout.offsets[next]+hunkLandingOffset(ns, firstHi))
			a.syncSidebarToFile(next)
			return
		}
		return
	}
	for i := len(slot.hunkOffsets) - 1; i >= 0; i-- {
		if !isJumpableHunk(slot, i) {
			continue
		}
		target := hdrH + a.layout.offsets[cur] + hunkLandingOffset(slot, i)
		if target < curTarget {
			a.jumpToDiff(key, target)
			return
		}
	}
	for prev := cur - 1; prev >= 0; prev-- {
		ps := &a.slots[prev]
		if ps.collapsed || (ps.diff != nil && ps.diff.Loaded && len(ps.hunkOffsets) == 0) {
			continue
		}
		if len(ps.hunkOffsets) > 0 {
			lastHi := len(ps.hunkOffsets) - 1
			if ps.diff != nil && ps.diff.Loaded {
				lastHi = -1
				for hi := len(ps.hunkOffsets) - 1; hi >= 0; hi-- {
					if isJumpableHunk(ps, hi) {
						lastHi = hi
						break
					}
				}
				if lastHi < 0 {
					continue
				}
			}
			a.jumpToDiff(key, hdrH+a.layout.offsets[prev]+hunkLandingOffset(ps, lastHi))
		} else {
			a.jumpToDiff(key, hdrH+a.layout.offsets[prev])
		}
		a.syncSidebarToFile(prev)
		return
	}
}

// resolveHunkAndOffsetForLine locates the 0-based hunk index and local stream row
// offset for a 1-based line number on side ("old", "new", or "" for either).
func (a *App) resolveHunkAndOffsetForLine(slot *fileSlot, side string, line int) (hunkIdx int, localRow int, ok bool) {
	if slot == nil || slot.diff == nil || line <= 0 {
		return 0, 0, false
	}
	split := splitForFile(slot, a.currentSplit(), a.layout.smart)
	for hi, h := range slot.diff.Hunks {
		if split {
			for ri, sr := range h.SplitRows {
				matchNew := side != "old" && sr.HasNew && sr.NewNum == line
				matchOld := side != "new" && sr.HasOld && sr.OldNum == line
				if matchNew || matchOld {
					base := slot.hunkOffsets[hi] + slot.visualOffset(hi, ri)
					if a.opts.HunkHeaders && !hunkHasInlineGap(slot, hi) {
						base++
					}
					return hi, base, true
				}
			}
		} else {
			for li, ln := range h.Lines {
				matchNew := side != "old" && ln.Kind != changeset.LineDelete && ln.NewNum == line
				matchOld := side != "new" && ln.Kind != changeset.LineAdd && ln.OldNum == line
				if matchNew || matchOld {
					base := slot.hunkOffsets[hi] + slot.visualOffset(hi, li)
					if a.opts.HunkHeaders && !hunkHasInlineGap(slot, hi) {
						base++
					}
					for _, b := range slot.effectiveInlineBlocks() {
						if b.active && b.hunkIdx == hi && b.height > 0 && b.lineIdx < li {
							base += b.height
						}
					}
					return hi, base, true
				}
			}
		}
		start, count := h.NewStart, h.NewCount
		if side == "old" {
			start, count = h.OldStart, h.OldCount
		}
		if count <= 0 {
			count = 1
		}
		if line >= start && line < start+count {
			return hi, hunkLandingOffset(slot, hi), true
		}
	}
	return 0, 0, false
}

func (a *App) jumpNote(delta int) {
	if len(a.notes) == 0 || len(a.slots) == 0 {
		a.statusMsg = "no notes"
		return
	}
	hdrH := a.streamCommitHeaderHeight()
	curRow := a.scrollY - hdrH
	var targets []int
	for _, n := range a.notes {
		if !a.noteVisible(n) {
			continue
		}
		idx, ok := a.pathIndex[n.FilePath]
		if !ok {
			continue
		}
		row := a.layout.offsets[idx]
		slot := &a.slots[idx]
		if n.Hunk > 0 && n.Hunk <= len(slot.hunkOffsets) {
			row += hunkLandingOffset(slot, n.Hunk-1)
		} else if n.Line > 0 {
			if hi, _, found := a.resolveHunkAndOffsetForLine(slot, n.Side, n.Line); found {
				row += hunkLandingOffset(slot, hi)
			}
		}
		targets = append(targets, row)
	}
	if len(targets) == 0 {
		a.statusMsg = "no notes"
		return
	}
	slices.Sort(targets)
	targets = slices.Compact(targets)
	if delta > 0 {
		for _, t := range targets {
			if t > curRow {
				a.scrollY = hdrH + t
				a.stopMomentum()
				a.syncSidebarToActive()
				return
			}
		}
		a.scrollY = hdrH + targets[0]
		a.stopMomentum()
		a.syncSidebarToActive()
		return
	}
	for i := len(targets) - 1; i >= 0; i-- {
		if targets[i] < curRow {
			a.scrollY = hdrH + targets[i]
			a.stopMomentum()
			a.syncSidebarToActive()
			return
		}
	}
	a.scrollY = hdrH + targets[len(targets)-1]
	a.stopMomentum()
	a.syncSidebarToActive()
}

func (a *App) jumpSearch(dir int) {
	if a.searchQuery == "" {
		return
	}
	q := strings.TrimSpace(a.searchQuery)
	if q == "" {
		return
	}
	a.findUserScrolled = true
	if a.findQuery == q && len(a.findMatches) > 0 {
		n := len(a.findMatches)
		var next int
		if a.hasLastFindJump && a.scrollY == a.lastFindJumpY {
			next = (a.findCursor + dir + n) % n
		} else if dir >= 0 {
			next = 0
			for i, m := range a.findMatches {
				if a.approxMatchStreamRow(m) > a.scrollY {
					next = i
					break
				}
			}
		} else {
			next = n - 1
			for i := n - 1; i >= 0; i-- {
				if a.approxMatchStreamRow(a.findMatches[i]) < a.scrollY {
					next = i
					break
				}
			}
		}
		a.jumpToFindMatch(next, false)
		return
	}
	if a.runCtx != nil && !a.findLoading && a.findQuery != q {
		a.triggerLiveFind(a.runCtx, q, false)
	}
	hdrH := a.streamCommitHeaderHeight()
	headerMatches := a.commitMeta != nil && commitMetaMatchesQuery(*a.commitMeta, q)
	if len(a.slots) == 0 {
		if headerMatches {
			a.scrollY = 0
			a.stopMomentum()
			a.statusMsg = fmt.Sprintf("commit message match: %s", q)
		}
		return
	}
	// If currently scrolled below the commit header and cycling wraps onto the commit header, land on it.
	if headerMatches && hdrH > 0 && a.scrollY >= hdrH && dir < 0 {
		// Check if there is any match between row 0 and curStream-1 first; handled below before wrapping.
	}
	split := a.currentSplit()
	curStream := max(0, a.scrollY-hdrH)
	start := curStream + dir
	if headerMatches && a.scrollY < hdrH && dir > 0 {
		start = 0
	}
	n := a.layout.totalRows
	if n <= 0 {
		if headerMatches {
			a.scrollY = 0
			a.stopMomentum()
			a.statusMsg = fmt.Sprintf("commit message match: %s", q)
		}
		return
	}
	for step := 0; step < n; step++ {
		rawRow := start + step*dir
		if headerMatches && hdrH > 0 && ((dir > 0 && rawRow == n) || (dir < 0 && rawRow == -1)) && a.scrollY >= hdrH {
			a.scrollY = 0
			a.stopMomentum()
			a.statusMsg = fmt.Sprintf("commit message match: %s", q)
			return
		}
		row := rawRow % n
		if row < 0 {
			row += n
		}
		fi, local := a.layout.locate(row)
		slot := &a.slots[fi]
		sr := resolveStreamRow(slot, fi, local, splitForFile(slot, split, a.layout.smart), a.opts.HunkHeaders, a.layout.fileGap, a.layout.hunkGap)
		matched := false
		switch sr.kind {
		case rowFileHeader:
			matched = len(findAllCaseInsensitive(slot.entry.Path, q)) > 0
		case rowUnifiedLine:
			matched = len(findAllCaseInsensitive(slot.diff.Hunks[sr.hunkIdx].Lines[sr.lineIdx].Text, q)) > 0
		case rowSplitLine:
			r := slot.diff.Hunks[sr.hunkIdx].SplitRows[sr.lineIdx]
			matched = len(findAllCaseInsensitive(r.OldText, q)) > 0 || len(findAllCaseInsensitive(r.NewText, q)) > 0
		}
		if matched {
			a.scrollY = hdrH + row
			a.stopMomentum()
			a.syncSidebarToActive()
			a.statusMsg = fmt.Sprintf("match: %s", a.searchQuery)
			return
		}
	}
	if headerMatches {
		a.scrollY = 0
		a.stopMomentum()
		a.statusMsg = fmt.Sprintf("commit message match: %s", q)
		return
	}
	a.statusMsg = fmt.Sprintf("no match: %s", a.searchQuery)
}

type fileActionKind byte

const (
	fileActCopy fileActionKind = iota
	fileActExpand
	fileActCollapse
)

type modePillHit struct {
	id     string
	startX int
	endX   int
}

type blameHit struct {
	y      int
	startX int
	endX   int
	author string
}

type fileActionHit struct {
	y       int
	startX  int
	endX    int
	fileIdx int
	action  fileActionKind
}

func fileHasExpandableGaps(slot *fileSlot) bool {
	if slot == nil || slot.diff == nil || !slot.diff.Loaded || len(slot.diff.Hunks) == 0 {
		return false
	}
	if slot.diff.Hunks[0].NewStart > 1 {
		return true
	}
	for hi := 1; hi < len(slot.diff.Hunks); hi++ {
		prev := slot.diff.Hunks[hi-1]
		if slot.diff.Hunks[hi].NewStart > prev.NewStart+prev.NewCount {
			return true
		}
	}
	if slot.totalLines > 0 {
		last := slot.diff.Hunks[len(slot.diff.Hunks)-1]
		if slot.totalLines >= last.NewStart+last.NewCount {
			return true
		}
	}
	return false
}

func hasSingleLineMiddleGap(fd *changeset.FileDiff) bool {
	if fd == nil || !fd.Loaded || fd.Binary || fd.Skipped || len(fd.Hunks) < 2 {
		return false
	}
	for hi := 1; hi < len(fd.Hunks); hi++ {
		prev := fd.Hunks[hi-1]
		cur := fd.Hunks[hi]
		if cur.NewStart-(prev.NewStart+prev.NewCount) == 1 && cur.OldStart-(prev.OldStart+prev.OldCount) == 1 {
			return true
		}
	}
	return false
}

func updateHunkHeaderRange(hdr string, oldStart, oldCount, newStart, newCount int) string {
	label := ""
	if strings.HasPrefix(hdr, "@@ ") {
		if idx := strings.Index(hdr[3:], " @@"); idx >= 0 {
			label = hdr[3+idx+3:]
		}
	}
	return fmt.Sprintf("@@ -%d,%d +%d,%d @@%s", oldStart, oldCount, newStart, newCount, label)
}

// fuseSlotSingleLineMiddleGaps replaces any 1-line unchanged gap between adjacent
// hunks with the actual context line instead of showing a 1-row expand bar that
// saves zero vertical space. It never mutates expandedGaps so the file header
// expand-all button stays accurate for remaining multi-line gaps.
func (a *App) fuseSlotSingleLineMiddleGaps(slot *fileSlot) {
	if slot == nil || !hasSingleLineMiddleGap(slot.rawDiff) {
		return
	}
	ctx := a.runCtx
	if ctx == nil {
		ctx = context.Background()
	}
	lines, err := a.readNewFileLines(ctx, slot.entry.Path)
	if err != nil || len(lines) == 0 {
		return
	}
	if slot.totalLines == 0 {
		slot.totalLines = len(lines)
	}
	hunks := slot.rawDiff.Hunks
	merged := make([]changeset.Hunk, 0, len(hunks))
	merged = append(merged, hunks[0])
	didMerge := false
	for hi := 1; hi < len(hunks); hi++ {
		cur := hunks[hi]
		prev := &merged[len(merged)-1]
		newLine := prev.NewStart + prev.NewCount
		oldLine := prev.OldStart + prev.OldCount
		if cur.NewStart-newLine == 1 && cur.OldStart-oldLine == 1 && newLine >= 1 && newLine <= len(lines) {
			fused := make([]changeset.DiffLine, 0, len(prev.Lines)+1+len(cur.Lines))
			fused = append(fused, prev.Lines...)
			fused = append(fused, changeset.DiffLine{
				Kind:   changeset.LineContext,
				OldNum: oldLine,
				NewNum: newLine,
				Text:   lines[newLine-1],
			})
			fused = append(fused, cur.Lines...)
			prev.Lines = fused
			prev.OldCount = (cur.OldStart + cur.OldCount) - prev.OldStart
			prev.NewCount = (cur.NewStart + cur.NewCount) - prev.NewStart
			prev.Header = updateHunkHeaderRange(prev.Header, prev.OldStart, prev.OldCount, prev.NewStart, prev.NewCount)
			if len(prev.SplitRows) > 0 || len(cur.SplitRows) > 0 {
				prev.SplitRows = diff.BuildSplitRows(fused)
			}
			didMerge = true
			continue
		}
		merged = append(merged, cur)
	}
	if !didMerge {
		return
	}
	cp := *slot.rawDiff
	cp.Hunks = merged
	slot.rawDiff = &cp
}

func (a *App) clearSidebarFilter(restoreScroll bool) {
	a.cancelCommitResolve()
	a.sidebarFilter = ""
	a.filterDirty = true
	a.commitFilterDirty = true
	a.commitResolving = false
	a.commitResolveQuery = ""
	a.commitsManualScroll = false
	a.sidebarRowsDirty = true
	if restoreScroll && !a.showCommitsSidebar {
		a.scrollY = a.filterStartScrollY
		a.clampScroll(a.bodyH())
		a.stopMomentum()
	}
	if !a.showCommitsSidebar {
		a.syncSidebarToActive()
	}
}

func (a *App) toggleAllContextInFile(ctx context.Context, fi int) {
	if fi < 0 || fi >= len(a.slots) {
		return
	}
	slot := &a.slots[fi]
	if slot.diff == nil || !slot.diff.Loaded || len(slot.diff.Hunks) == 0 {
		return
	}
	if len(slot.expandedGaps) > 0 {
		a.stopMomentum()
		activeBefore := a.activeFileIdx()
		hdrH := a.streamCommitHeaderHeight()
		slot.expandedGaps = nil
		delta := a.layout.updateFile(a.slots, fi, a.currentSplit(), a.opts.HunkHeaders)
		if delta != 0 && (fi < activeBefore || fi == activeBefore) {
			minTop := hdrH + a.layout.offsets[fi]
			a.scrollY += delta
			if fi == activeBefore && a.scrollY < minTop {
				a.scrollY = minTop
			}
			a.clampScroll(a.bodyH())
		}
		a.statusMsg = "collapsed context in " + slot.entry.Path
		return
	}
	lines, err := a.readNewFileLines(ctx, slot.entry.Path)
	if err != nil {
		a.statusMsg = "cannot read context: " + err.Error()
		return
	}
	if slot.totalLines == 0 {
		slot.totalLines = len(lines)
	}
	expanded := 0
	if slot.expandedGaps == nil {
		slot.expandedGaps = make(map[int]gapState)
	}
	addGap := func(gapKey, s, e int) {
		if s < 1 {
			s = 1
		}
		if e > len(lines) {
			e = len(lines)
		}
		if e < s {
			return
		}
		chunk := make([]string, e-s+1)
		copy(chunk, lines[s-1:e])
		if gapKey == 0 {
			slot.expandedGaps[gapKey] = gapState{bottomLines: chunk}
		} else {
			slot.expandedGaps[gapKey] = gapState{topLines: chunk}
		}
		expanded += len(chunk)
	}
	if slot.diff.Hunks[0].NewStart > 1 {
		addGap(0, 1, slot.diff.Hunks[0].NewStart-1)
	}
	for hi := 1; hi < len(slot.diff.Hunks); hi++ {
		prev := slot.diff.Hunks[hi-1]
		s := prev.NewStart + prev.NewCount
		e := slot.diff.Hunks[hi].NewStart - 1
		if e >= s {
			addGap(hi, s, e)
		}
	}
	last := slot.diff.Hunks[len(slot.diff.Hunks)-1]
	lastEnd := last.NewStart + last.NewCount
	if len(lines) >= lastEnd {
		addGap(len(slot.diff.Hunks), lastEnd, len(lines))
	}
	a.layout.updateFile(a.slots, fi, a.currentSplit(), a.opts.HunkHeaders)
	if expanded == 0 {
		slot.expandedGaps = nil
		a.statusMsg = "no hidden context in " + slot.entry.Path
		return
	}
	a.statusMsg = fmt.Sprintf("expanded %d unchanged line(s) in %s", expanded, slot.entry.Path)
}

type gapHit struct {
	y       int
	startX  int
	endX    int
	fileIdx int
	hunkIdx int
	action  gapAction
}

func (a *App) toggleContextGap(ctx context.Context) {
	if len(a.slots) == 0 {
		return
	}
	fi := a.activeFileIdx()
	slot := &a.slots[fi]
	if slot.diff == nil || !slot.diff.Loaded || len(slot.diff.Hunks) == 0 {
		return
	}
	// Find the first expandable gap in the active file (top, middle, or bottom).
	gapHunk := -1
	if slot.diff.Hunks[0].NewStart > 1 {
		gapHunk = 0
	} else {
		for hi := 1; hi < len(slot.diff.Hunks); hi++ {
			prev := slot.diff.Hunks[hi-1]
			if slot.diff.Hunks[hi].NewStart > prev.NewStart+prev.NewCount {
				gapHunk = hi
				break
			}
		}
	}
	if gapHunk < 0 && slot.totalLines > 0 {
		last := slot.diff.Hunks[len(slot.diff.Hunks)-1]
		if slot.totalLines >= last.NewStart+last.NewCount {
			gapHunk = len(slot.diff.Hunks)
		}
	}
	if gapHunk < 0 {
		a.statusMsg = "no collapsed context in this file"
		return
	}
	a.toggleSpecificGap(ctx, fi, gapHunk)
}

func (a *App) toggleSpecificGap(ctx context.Context, fi, gapHunk int) {
	a.toggleSpecificGapAction(ctx, fi, gapHunk, gapActAll)
}

func (a *App) toggleSpecificGapAction(ctx context.Context, fi, gapHunk int, act gapAction) {
	if fi < 0 || fi >= len(a.slots) {
		return
	}
	slot := &a.slots[fi]
	if slot.diff == nil || !slot.diff.Loaded || len(slot.diff.Hunks) == 0 {
		return
	}
	if act == gapActCollapse {
		if slot.expandedGaps != nil && slot.expandedGaps[gapHunk].revealed() > 0 {
			a.stopMomentum()
			activeBefore := a.activeFileIdx()
			hdrH := a.streamCommitHeaderHeight()
			delete(slot.expandedGaps, gapHunk)
			delta := a.layout.updateFile(a.slots, fi, a.currentSplit(), a.opts.HunkHeaders)
			if delta != 0 && (fi < activeBefore || fi == activeBefore) {
				minTop := hdrH + a.layout.offsets[fi]
				a.scrollY += delta
				if fi == activeBefore && a.scrollY < minTop {
					a.scrollY = minTop
				}
				a.clampScroll(a.bodyH())
			}
			a.statusMsg = "collapsed unchanged context"
		}
		return
	}
	var startLine, endLine int
	switch {
	case gapHunk == 0:
		startLine = 1
		endLine = slot.diff.Hunks[0].NewStart - 1
	case gapHunk < len(slot.diff.Hunks):
		prev := slot.diff.Hunks[gapHunk-1]
		startLine = prev.NewStart + prev.NewCount
		endLine = slot.diff.Hunks[gapHunk].NewStart - 1
	default:
		last := slot.diff.Hunks[len(slot.diff.Hunks)-1]
		startLine = last.NewStart + last.NewCount
		endLine = slot.totalLines
	}
	lines, err := a.readNewFileLines(ctx, slot.entry.Path)
	if err != nil {
		a.statusMsg = "cannot read context: " + err.Error()
		return
	}
	if slot.totalLines == 0 {
		slot.totalLines = len(lines)
	}
	if endLine <= 0 || endLine > len(lines) {
		endLine = len(lines)
	}
	if startLine < 1 {
		startLine = 1
	}
	if endLine < startLine {
		return
	}
	totalGap := endLine - startLine + 1
	if slot.expandedGaps == nil {
		slot.expandedGaps = make(map[int]gapState)
	}
	st := slot.expandedGaps[gapHunk]
	rem := totalGap - st.revealed()
	if rem <= 0 {
		delete(slot.expandedGaps, gapHunk)
		a.layout.updateFile(a.slots, fi, a.currentSplit(), a.opts.HunkHeaders)
		a.statusMsg = "collapsed unchanged context"
		return
	}

	switch act {
	case gapActDown:
		take := expandChunkLines
		if take > rem {
			take = rem
		}
		from := startLine + len(st.topLines)
		to := from + take - 1
		chunk := make([]string, take)
		copy(chunk, lines[from-1:to])
		st.topLines = append(st.topLines, chunk...)
		slot.expandedGaps[gapHunk] = st
		a.statusMsg = fmt.Sprintf("expanded %d line(s) down (%d left)", take, rem-take)
	case gapActUp:
		take := expandChunkLines
		if take > rem {
			take = rem
		}
		to := endLine - len(st.bottomLines)
		from := to - take + 1
		chunk := make([]string, take)
		copy(chunk, lines[from-1:to])
		st.bottomLines = append(chunk, st.bottomLines...)
		slot.expandedGaps[gapHunk] = st
		a.statusMsg = fmt.Sprintf("expanded %d line(s) up (%d left)", take, rem-take)
	default:
		// Expand remaining lines between topLines and bottomLines.
		from := startLine + len(st.topLines)
		to := endLine - len(st.bottomLines)
		if to >= from {
			chunk := make([]string, to-from+1)
			copy(chunk, lines[from-1:to])
			if gapHunk == 0 {
				st.bottomLines = append(chunk, st.bottomLines...)
			} else {
				st.topLines = append(st.topLines, chunk...)
			}
			slot.expandedGaps[gapHunk] = st
			a.statusMsg = fmt.Sprintf("expanded %d unchanged line(s)", len(chunk))
		}
	}
	a.layout.updateFile(a.slots, fi, a.currentSplit(), a.opts.HunkHeaders)
}

func (a *App) countNewFileLines(relPath string) int {
	ctx := a.runCtx
	if ctx == nil {
		ctx = context.Background()
	}
	return countNewFileLinesForOpts(ctx, a.opts, relPath)
}

func countNewFileLinesForOpts(ctx context.Context, opts changeset.Options, relPath string) int {
	data, err := git.ReadNewSideFile(ctx, opts, relPath, 2<<20)
	if err != nil || len(data) == 0 {
		return 0
	}
	n := 0
	for _, b := range data {
		if b == '\n' {
			n++
		}
	}
	if data[len(data)-1] != '\n' {
		n++
	}
	return n
}

func (a *App) readNewFileLines(ctx context.Context, relPath string) ([]string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	data, err := git.ReadNewSideFile(ctx, a.opts, relPath, 2<<20)
	if err != nil {
		return nil, err
	}
	s := strings.TrimSuffix(string(data), "\n")
	if s == "" {
		return nil, nil
	}
	return strings.Split(s, "\n"), nil
}

func (a *App) toggleRenderMarkdown() {
	a.opts.RenderMarkdown = !a.opts.RenderMarkdown
	a.savePref(func(p *config.Preferences) { p.RenderMarkdown = ptrBool(a.opts.RenderMarkdown) })
	a.rebuildLayoutPreservingActiveFile(func() {
		for i := range a.slots {
			a.applySlotFilters(&a.slots[i])
		}
	})
	if a.opts.RenderMarkdown {
		a.statusMsg = "render markdown: on"
	} else {
		a.statusMsg = "render markdown: off"
	}
	a.refreshActiveFindIfNeeded()
}

func (a *App) toggleItalicComments() {
	a.opts.ItalicComments = !a.opts.ItalicComments
	a.opts.NoItalicComments = !a.opts.ItalicComments
	a.hl.SetItalicComments(a.opts.ItalicComments)
	for i := range a.slots {
		a.slots[i].mdHunks = nil
	}
	a.savePref(func(p *config.Preferences) { p.ItalicComments = ptrBool(a.opts.ItalicComments) })
	if a.opts.ItalicComments {
		a.statusMsg = "italic comments: on"
	} else {
		a.statusMsg = "italic comments: off"
	}
}

func (a *App) effectiveIgnoreMode() changeset.IgnoreMode {
	return a.opts.IgnoreMode.Effective(a.opts.IgnoreWhitespace)
}

func (a *App) setIgnoreMode(ctx context.Context, m changeset.IgnoreMode) {
	a.stopMomentum()
	anchorIdx := a.activeFileIdx()
	anchorPath := ""
	if anchorIdx >= 0 && anchorIdx < len(a.slots) {
		anchorPath = a.slots[anchorIdx].entry.Path
	}
	a.opts.IgnoreMode = m
	a.opts.IgnoreWhitespace = m == changeset.IgnoreWhitespace || m == changeset.IgnoreWhitespaceEmpty || m == changeset.IgnoreImportsFormat
	a.savePref(func(p *config.Preferences) {
		p.IgnoreMode = string(m)
		p.IgnoreWhitespace = ptrBool(a.opts.IgnoreWhitespace)
	})
	// Re-apply in-memory filters immediately (for IgnoreImportsFormat).
	for i := range a.slots {
		if a.slots[i].rawDiff != nil {
			a.applySlotFilters(&a.slots[i])
		}
	}
	a.layout.rebuild(a.slots, a.currentSplit(), a.opts.HunkHeaders)
	if anchorPath != "" {
		if idx, ok := a.pathIndex[anchorPath]; ok {
			a.scrollY = a.streamCommitHeaderHeight() + a.layout.offsets[idx]
			a.clampScroll(a.bodyH())
			a.syncSidebarToFile(idx)
		}
	}
	a.statusMsg = "ignore diff: " + m.Label()
	if a.showCommitsSidebar {
		if a.savedReview != nil {
			a.savedReview.dirty = true
		}
		a.commitCache = nil
		a.commitCacheOrder = nil
		if a.commitsCursor >= 0 && a.commitsCursor < len(a.commits) && a.runCtx != nil && a.screen != nil {
			a.statusMsg += " (reloading…)"
			a.selectCommit(a.commitsCursor)
		}
		return
	}
	if ctx != nil && ctx.Err() == nil && a.runCtx != nil && a.opts.Source != changeset.SourcePatch {
		a.statusMsg += " (reloading…)"
		a.triggerManualIndexRefresh(ctx)
	}
}

func (a *App) toggleIgnoreWhitespace(ctx context.Context) {
	a.setIgnoreMode(ctx, a.effectiveIgnoreMode().Next())
}

func (a *App) setBreadcrumbs(pos string) {
	switch pos {
	case "top", "bottom":
		a.opts.Breadcrumbs = pos
	default:
		a.opts.Breadcrumbs = "off"
	}
	a.savePref(func(p *config.Preferences) { p.Breadcrumbs = a.opts.Breadcrumbs })
	a.statusMsg = "breadcrumbs: " + a.opts.Breadcrumbs
}

func (a *App) cycleBreadcrumbs() {
	switch a.opts.Breadcrumbs {
	case "top":
		a.setBreadcrumbs("bottom")
	case "bottom":
		a.setBreadcrumbs("off")
	default:
		a.setBreadcrumbs("top")
	}
}

func (a *App) toggleMovedBlocks() {
	if a.showMoved {
		a.showMoved = false
		a.savePref(func(p *config.Preferences) { p.ShowMoved = ptrBool(false) })
		a.statusMsg = "moved-block indicators: off"
		return
	}
	var loaded []changeset.FileDiff
	for i := range a.slots {
		if a.slots[i].diff != nil && a.slots[i].diff.Loaded {
			loaded = append(loaded, *a.slots[i].diff)
		}
	}
	a.movedBlocks = diff.DetectMovedBlocksOpts(loaded, 3, a.opts.IgnoreComments)
	a.movedLines = diff.IndexMovedLines(a.movedBlocks)
	a.showMoved = true
	a.savePref(func(p *config.Preferences) { p.ShowMoved = ptrBool(true) })
	if len(a.movedBlocks) == 0 {
		a.statusMsg = "moved blocks: none detected in loaded files"
		return
	}
	a.statusMsg = fmt.Sprintf("moved blocks: %d detected (↪)", len(a.movedBlocks))
}

func sideForLine(k changeset.LineKind) string {
	if k == changeset.LineDelete {
		return "old"
	}
	return "new"
}

func lineNumForKind(ln changeset.DiffLine) int {
	if ln.Kind == changeset.LineDelete {
		return ln.OldNum
	}
	return ln.NewNum
}
