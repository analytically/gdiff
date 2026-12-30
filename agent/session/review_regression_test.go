package session

import "testing"

func TestReviewSessionStale(t *testing.T) {
	d := NewDaemon(BrokerConfig{}, "")
	d.applyIncomingSessionState(SessionInfo{SessionID: "one", Source: "show X", Files: []FileSummary{{Path: "main.go", Patch: "+X"}}}, nil)
	d.applyIncomingSessionState(SessionInfo{SessionID: "one", Source: "show Y", Files: []FileSummary{{Path: "main.go"}}}, nil)
	got := d.sessions["one"].info
	if got.Files[0].Patch != "" {
		t.Errorf("%s still has patch %s", got.Source, got.Files[0].Patch)
	}
}

func TestReviewReloadAck(t *testing.T) {
	d := NewDaemon(BrokerConfig{}, "")
	d.RegisterStatic(&SessionInfo{SessionID: "s", Repo: t.TempDir()})
	r := d.dispatch(Request{Action: "reload", Selector: Selector{SessionID: "s"}, ReloadArgs: []string{"diff"}})
	if r.OK && r.Data.(map[string]any)["result"].(map[string]any)["pending"] != true {
		t.Errorf("premature success: %+v", r)
	}
}
