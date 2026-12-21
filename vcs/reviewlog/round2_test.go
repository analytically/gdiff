package reviewlog

import "testing"

func TestRound2ApproveIdempotentOnSameSHA(t *testing.T) {
	st := &Store{
		Entries:      make(map[string]*Entry),
		BranchTotals: make(map[string]int),
	}
	st.Approve("aaaa1111", "aaaa111", "feat: demo", "", "main")
	st.Approve("aaaa1111", "aaaa111", "feat: demo", "", "main")
	e := st.EntryFor("feat: demo", "", "aaaa1111")
	if e == nil || len(e.Rounds) != 1 {
		t.Fatalf("expected repeated Approve on same SHA to remain 1 round, got %+v", e)
	}
}
