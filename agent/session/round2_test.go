package session

import (
	"testing"
)

func TestRound2SessionReloadGuardsUserCommentsAndStepComment(t *testing.T) {
	// 1. validateReloadPaths must reject empty sessionRoot and :(literal)/outside magic pathspecs.
	if err := validateReloadPaths("", "", []string{"diff"}); err == nil {
		t.Fatalf("expected empty sessionRoot to fail validateReloadPaths")
	}
	root := t.TempDir()
	if err := validateReloadPaths(root, "", []string{"diff", "--", ":(literal)/etc/passwd"}); err == nil {
		t.Fatalf("expected :(literal)/etc/passwd magic pathspec to be rejected")
	}
	if err := validateReloadPaths(root, "", []string{"bogus"}); err == nil {
		t.Fatalf("expected unsupported reload command 'bogus' to be rejected")
	}

	// 2. Live session state sync must merge user comments and preserve CurrentLine across same-file updates.
	d := NewDaemon(BrokerConfig{Host: "127.0.0.1", Port: 0}, "tok")
	d.RegisterStatic(&SessionInfo{
		SessionID:   "s1",
		Repo:        root,
		Path:        root,
		CurrentFile: "a.go",
		Files: []FileSummary{{
			Path: "a.go",
			Hunks: []HunkSummary{
				{Number: 1, OldStart: 1, OldCount: 5, NewStart: 1, NewCount: 5},
				{Number: 2, OldStart: 20, OldCount: 5, NewStart: 20, NewCount: 5},
			},
		}},
		Comments: []Comment{
			{ID: "c1", FilePath: "a.go", Side: "new", Line: 2, Summary: "first", Kind: "agent"},
			{ID: "c2", FilePath: "a.go", Side: "new", Line: 22, Summary: "second", Kind: "agent"},
		},
	})

	// Navigate next -> should select c1 (line 2), then simulate TUI pushing state with CurrentLine=0 and a new user note.
	r1 := d.dispatch(Request{Action: "navigate", Selector: Selector{SessionID: "s1"}, CommentDirection: "next"})
	if !r1.OK {
		t.Fatalf("navigate 1 failed: %+v", r1)
	}
	d.applyIncomingSessionState(SessionInfo{
		SessionID:   "s1",
		Repo:        root,
		Path:        root,
		CurrentFile: "a.go",
		CurrentLine: 0,
		Files:       d.sessions["s1"].info.Files,
		Comments: []Comment{
			{ID: "u1", FilePath: "a.go", Side: "new", Line: 4, Summary: "tui user note", Kind: "user"},
		},
	}, nil)

	// User note u1 must be merged, and next-comment must advance past line 2 (not reset to c1!).
	if len(d.sessions["s1"].info.Comments) != 3 {
		t.Fatalf("expected 3 merged comments (2 agent + 1 user), got %+v", d.sessions["s1"].info.Comments)
	}
	r2 := d.dispatch(Request{Action: "navigate", Selector: Selector{SessionID: "s1"}, CommentDirection: "next"})
	if !r2.OK {
		t.Fatalf("navigate 2 failed: %+v", r2)
	}
	dataMap, _ := r2.Data.(map[string]any)
	resMap, _ := dataMap["result"].(map[string]any)
	if resMap["line"] == 2 {
		t.Fatalf("navigate --next-comment stuck on first comment line 2: %+v", resMap)
	}
}
