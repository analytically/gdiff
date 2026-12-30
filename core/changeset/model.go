// Package changeset defines the shared diff, file, hunk, and option types.
package changeset

// ChangeStatus describes how a file changed in a diff.
type ChangeStatus byte

const (
	StatusModified ChangeStatus = iota
	StatusAdded
	StatusDeleted
	StatusRenamed
	StatusCopied
	StatusUntracked
	StatusTypeChanged
	StatusUnmerged
)

func (s ChangeStatus) Code() string {
	switch s {
	case StatusAdded:
		return "A"
	case StatusDeleted:
		return "D"
	case StatusRenamed:
		return "R"
	case StatusCopied:
		return "C"
	case StatusUntracked:
		return "?"
	case StatusTypeChanged:
		return "T"
	case StatusUnmerged:
		return "U"
	default:
		return "M"
	}
}

// FileEntry is lightweight metadata for a single changed file loaded before its patch.
type FileEntry struct {
	Index                  int
	Path                   string
	OldPath                string
	Status                 ChangeStatus
	Added                  int
	Deleted                int
	Binary                 bool
	Untracked              bool
	Generated              bool   // Linguist generated / lockfile / minified / codegen
	Vendored               bool   // Linguist vendored / third-party path
	GeneratedExplicitFalse bool   // .gitattributes explicitly set linguist-generated=false
	LanguageOverride       string // optional .gitattributes linguist-language=<Name>
	RawIdentity            string // raw Git modes and object IDs, used to invalidate changed slots
	PatchOffset            int
	PatchLength            int
}

// LineKind classifies a line inside a unified diff hunk.
type LineKind byte

const (
	LineContext LineKind = iota
	LineAdd
	LineDelete
)

// Span is a byte range [Start, End) within a line's text.
type Span struct {
	Start int
	End   int
}

// DiffLine is one line in a parsed unified diff hunk.
type DiffLine struct {
	Kind          LineKind
	OldNum        int
	NewNum        int
	Text          string
	NoNewline     bool   // no line terminator on this side of the hunk
	ASTSpans      []Span // optional AST token change spans from structural diff backends (e.g. difft)
	ASTSuppressed bool   // true when an AST backend intentionally suppressed noisy full-line spans
}

// SplitRow pairs old and new lines for side-by-side rendering.
type SplitRow struct {
	HasOld           bool
	OldNoNewline     bool
	OldKind          LineKind
	OldNum           int
	OldText          string
	OldASTSpans      []Span
	OldASTSuppressed bool

	HasNew           bool
	NewNoNewline     bool
	NewKind          LineKind
	NewNum           int
	NewText          string
	NewASTSpans      []Span
	NewASTSuppressed bool

	Paired bool
}

// Hunk is one @@ section inside a FileDiff.
type Hunk struct {
	Header    string
	OldStart  int
	OldCount  int
	NewStart  int
	NewCount  int
	Lines     []DiffLine
	SplitRows []SplitRow
}

// FileDiff holds the parsed diff content for a single file.
type FileDiff struct {
	Entry      FileEntry
	Hunks      []Hunk
	Binary     bool
	OldSize    int64
	NewSize    int64
	HasSizes   bool
	Skipped    bool
	SkipReason string
	LoadErr    error
	Loaded     bool
}

// IgnoreMode controls what categories of diff noise are ignored.
type IgnoreMode string

const (
	IgnoreNone            IgnoreMode = "none"
	IgnoreTrimWhitespace  IgnoreMode = "trim"
	IgnoreWhitespace      IgnoreMode = "whitespace"
	IgnoreWhitespaceEmpty IgnoreMode = "whitespace-empty"
	IgnoreImportsFormat   IgnoreMode = "imports-format"
)

func (m IgnoreMode) Effective(legacy bool) IgnoreMode {
	switch m {
	case IgnoreTrimWhitespace, IgnoreWhitespace, IgnoreWhitespaceEmpty, IgnoreImportsFormat:
		return m
	case IgnoreNone:
		if legacy {
			return IgnoreWhitespace
		}
		return IgnoreNone
	default:
		if legacy {
			return IgnoreWhitespace
		}
		return IgnoreNone
	}
}

func (m IgnoreMode) Label() string {
	switch m {
	case IgnoreTrimWhitespace:
		return "trim whitespaces"
	case IgnoreWhitespace:
		return "ignore whitespaces"
	case IgnoreWhitespaceEmpty:
		return "ws & empty lines"
	case IgnoreImportsFormat:
		return "imports & format"
	default:
		return "none"
	}
}

func (m IgnoreMode) Badge() string {
	switch m {
	case IgnoreTrimWhitespace:
		return "trim"
	case IgnoreWhitespace:
		return "ign-ws"
	case IgnoreWhitespaceEmpty:
		return "ign-ws+blank"
	case IgnoreImportsFormat:
		return "no-imp+fmt"
	default:
		return ""
	}
}

func (m IgnoreMode) Next() IgnoreMode {
	switch m {
	case IgnoreNone, "":
		return IgnoreTrimWhitespace
	case IgnoreTrimWhitespace:
		return IgnoreWhitespace
	case IgnoreWhitespace:
		return IgnoreWhitespaceEmpty
	case IgnoreWhitespaceEmpty:
		return IgnoreImportsFormat
	default:
		return IgnoreNone
	}
}

func ParseIgnoreMode(s string) IgnoreMode {
	switch s {
	case "trim":
		return IgnoreTrimWhitespace
	case "whitespace", "ws", "all-space":
		return IgnoreWhitespace
	case "whitespace-empty", "ws-empty", "blank":
		return IgnoreWhitespaceEmpty
	case "imports-format", "imports":
		return IgnoreImportsFormat
	default:
		return IgnoreNone
	}
}

type DiffMode byte

const (
	ModeAuto DiffMode = iota
	ModeSplit
	ModeUnified
	ModeSmart
)

func (m DiffMode) String() string {
	switch m {
	case ModeSplit:
		return "split"
	case ModeUnified:
		return "unified"
	case ModeSmart:
		return "smart"
	default:
		return "auto"
	}
}

// SourceKind identifies where diffs come from.
type SourceKind byte

const (
	SourceWorkingTree SourceKind = iota
	SourceStaged
	SourceRef
	SourceRange
	SourceShow
	SourceFiles
	SourcePatch
	SourceStash
)

// Note represents an inline agent/user note displayed above a hunk or line.
type Note struct {
	ID        string `json:"commentId,omitempty"`
	FilePath  string `json:"filePath"`
	Side      string `json:"side,omitempty"`
	Line      int    `json:"line,omitempty"`
	Hunk      int    `json:"hunk,omitempty"`
	Summary   string `json:"summary"`
	Rationale string `json:"rationale,omitempty"`
	Markup    string `json:"markup,omitempty"`
	Author    string `json:"author,omitempty"`
	Kind      string `json:"kind,omitempty"`
}

// BlameLine holds compact git blame metadata for one 1-indexed file line.
type BlameLine struct {
	Hash   string
	Author string
	Age    string
	Time   int64
}

// Options configures a hunk invocation.
type Options struct {
	Source              SourceKind
	Target              string
	From                string
	To                  string
	Pathspecs           []string
	ExcludeUntracked    bool
	Staged              bool
	Web                 bool
	NoOpen              bool
	Pager               bool
	Experimental        bool
	Mode                DiffMode
	CursorLine          string // "row", "number", "off"
	ShowSidebar         bool
	CommitsMode         bool
	Wrap                bool
	LineNumbers         bool
	HunkHeaders         bool
	AgentNotes          bool
	NoAgentNotes        bool
	AgentContextPath    string
	CoveragePath        string
	NoCoverage          bool
	ShowCoverage        *bool
	ProofsPath          string
	NoProofs            bool
	HideMermaid         bool
	HideGoImports       bool
	CollapseGenerated   bool
	RenderMarkdown      bool
	IgnoreWhitespace    bool
	IgnoreMode          IgnoreMode
	ShowWhitespaces     bool
	ItalicComments      bool
	NoItalicComments    bool
	Breadcrumbs         string // "off" (default), "top", "bottom"
	Blame               bool
	Structural          bool
	IgnoreComments      bool
	PersistPrefs        bool
	ShowMoved           bool
	TransparentBG       bool
	TransparentSidebar  bool
	TransparentCode     bool
	TabWidth            int
	FileGap             int
	HunkGap             int
	WheelScrollLines    int  // 0 = auto
	MenuWheelDebounceMs *int // nil = default (45ms); 0 disables burst coalescing
	ScrollOff           int
	AutoSplitMinWidth   int // 0 = default (110)
	Theme               string
	RepoDir             string
	Benchmark           bool
	Label               string
	RawPatch            []byte
	VCS                 string
}
