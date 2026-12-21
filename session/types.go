package session

import "time"

const (
	APIPath          = "/session-api"
	CapabilitiesPath = "/session-api/capabilities"
	SocketPath       = "/session"
	APIVersion       = 1
)

// AllActions lists every supported daemon action.
var AllActions = []string{
	"list",
	"get",
	"context",
	"review",
	"navigate",
	"reload",
	"comment-add",
	"comment-apply",
	"comment-list",
	"comment-rm",
	"comment-clear",
	"highlight-add",
	"highlight-clear",
	"open",
}

// HighlightTones lists the six valid attention-mark tones.
var HighlightTones = []string{"match", "current", "info", "warning", "error", "dim"}

// IsValidTone reports whether tone is one of HighlightTones.
func IsValidTone(tone string) bool {
	for _, t := range HighlightTones {
		if t == tone {
			return true
		}
	}
	return false
}

// Selector identifies a live session by ID, repo root, or window cwd.
type Selector struct {
	SessionID   string `json:"sessionId,omitempty"`
	Repo        string `json:"repo,omitempty"`
	SessionPath string `json:"sessionPath,omitempty"`
}

// Capabilities is returned by GET /session-api/capabilities.
type Capabilities struct {
	Version          int      `json:"version"`
	DaemonVersion    int      `json:"daemonVersion"`
	CLIVersion       string   `json:"cliVersion"`
	Actions          []string `json:"actions"`
	PID              int      `json:"pid"`
	UptimeMs         int64    `json:"uptimeMs"`
	AttachedSessions int      `json:"attachedSessions"`
	HTTPOrigin       string   `json:"httpOrigin"`
}

// Comment represents a live inline review note (agent or user).
type Comment struct {
	ID        string    `json:"commentId"`
	FilePath  string    `json:"filePath"`
	Side      string    `json:"side"` // "old" or "new"
	Line      int       `json:"line"`
	Hunk      int       `json:"hunk,omitempty"`
	ReplyTo   string    `json:"replyTo,omitempty"`
	ParentID  string    `json:"parentId,omitempty"`
	Summary   string    `json:"summary"`
	Body      string    `json:"body,omitempty"`
	Rationale string    `json:"rationale,omitempty"`
	Markup    string    `json:"markup,omitempty"`
	Author    string    `json:"author,omitempty"`
	Kind      string    `json:"kind"` // "agent" or "user"
	CreatedAt time.Time `json:"createdAt"`
}

// Highlight represents a UTF-16 attention mark on a diff line.
type Highlight struct {
	ID       string `json:"highlightId"`
	FilePath string `json:"filePath"`
	Side     string `json:"side"` // "old" or "new"
	Line     int    `json:"line"`
	Start    int    `json:"start"`
	End      int    `json:"end"`
	Tone     string `json:"tone"`
}

// HunkSummary describes one hunk in a session review snapshot.
type HunkSummary struct {
	Number           int    `json:"hunkNumber"`
	Header           string `json:"header"`
	OldStart         int    `json:"oldStart"`
	OldCount         int    `json:"oldCount"`
	NewStart         int    `json:"newStart"`
	NewCount         int    `json:"newCount"`
	FirstChangedSide string `json:"firstChangedSide,omitempty"`
	FirstChangedLine int    `json:"firstChangedLine,omitempty"`
}

// FileSummary describes one file in a session review snapshot.
type FileSummary struct {
	Path    string        `json:"path"`
	OldPath string        `json:"oldPath,omitempty"`
	Status  string        `json:"status"`
	Added   int           `json:"added"`
	Deleted int           `json:"deleted"`
	Binary  bool          `json:"binary,omitempty"`
	Hunks   []HunkSummary `json:"hunks,omitempty"`
	Patch   string        `json:"patch,omitempty"`
}

// SessionInfo describes a live gdiff session.
type SessionInfo struct {
	SessionID            string        `json:"sessionId"`
	Path                 string        `json:"path"`
	Repo                 string        `json:"repo"`
	Source               string        `json:"source"`
	InputKind            string        `json:"inputKind,omitempty"`
	Title                string        `json:"title,omitempty"`
	CurrentFile          string        `json:"currentFile,omitempty"`
	CurrentHunk          int           `json:"currentHunk,omitempty"`
	CurrentLine          int           `json:"currentLine,omitempty"`
	ShowAgentNotes       bool          `json:"showAgentNotes"`
	ExperimentalFeatures []string      `json:"experimentalFeatures,omitempty"`
	NoteMarkupWidth      int           `json:"noteMarkupWidth,omitempty"`
	Files                []FileSummary `json:"files,omitempty"`
	Comments             []Comment     `json:"comments,omitempty"`
	Highlights           []Highlight   `json:"highlights,omitempty"`
	ConnectedAt          time.Time     `json:"connectedAt"`
	LastSeenAt           time.Time     `json:"lastSeenAt"`
}

// Request is the JSON payload sent to POST /session-api.
type Request struct {
	Action           string             `json:"action"`
	Selector         Selector           `json:"selector,omitempty"`
	IncludePatch     bool               `json:"includePatch,omitempty"`
	IncludeNotes     bool               `json:"includeNotes,omitempty"`
	FilePath         string             `json:"filePath,omitempty"`
	HunkNumber       int                `json:"hunkNumber,omitempty"`
	Side             string             `json:"side,omitempty"`
	Line             int                `json:"line,omitempty"`
	CommentDirection string             `json:"commentDirection,omitempty"`
	CommentID        string             `json:"commentId,omitempty"`
	ReplyTo          string             `json:"replyTo,omitempty"`
	Summary          string             `json:"summary,omitempty"`
	Rationale        string             `json:"rationale,omitempty"`
	Markup           string             `json:"markup,omitempty"`
	Author           string             `json:"author,omitempty"`
	Reveal           bool               `json:"reveal,omitempty"`
	Comments         []CommentBatchItem `json:"comments,omitempty"`
	CommentType      string             `json:"type,omitempty"`
	IncludeUser      bool               `json:"includeUser,omitempty"`
	All              bool               `json:"all,omitempty"`
	Start            int                `json:"start,omitempty"`
	End              int                `json:"end,omitempty"`
	Tone             string             `json:"tone,omitempty"`
	ReloadArgs       []string           `json:"reloadArgs,omitempty"`
	SourcePath       string             `json:"sourcePath,omitempty"`
	NoOpen           bool               `json:"noOpen,omitempty"`
}

// CommentBatchItem is one item in `session comment apply --stdin`.
type CommentBatchItem struct {
	ID         string `json:"commentId,omitempty"`
	FilePath   string `json:"filePath,omitempty"`
	Hunk       int    `json:"hunk,omitempty"`
	HunkNumber int    `json:"hunkNumber,omitempty"`
	OldLine    int    `json:"oldLine,omitempty"`
	NewLine    int    `json:"newLine,omitempty"`
	Side       string `json:"side,omitempty"`
	Line       int    `json:"line,omitempty"`
	ReplyTo    string `json:"replyTo,omitempty"`
	Summary    string `json:"summary"`
	Rationale  string `json:"rationale,omitempty"`
	Markup     string `json:"markup,omitempty"`
	Author     string `json:"author,omitempty"`
}

// Response is the JSON envelope returned by POST /session-api.
type Response struct {
	OK      bool   `json:"ok"`
	Error   string `json:"error,omitempty"`
	Message string `json:"message,omitempty"`
	Code    string `json:"code,omitempty"`
	Data    any    `json:"data,omitempty"`
}

// WSMessage is exchanged over /session between a live TUI window and the daemon.
type WSMessage struct {
	Type      string       `json:"type"` // "register", "state", "command", "ack"
	SessionID string       `json:"sessionId,omitempty"`
	Session   *SessionInfo `json:"session,omitempty"`
	Request   *Request     `json:"request,omitempty"`
}
