package vcs

import "testing"

func TestFormatStatusSummary(t *testing.T) {
	tests := []struct {
		name string
		snap *StatusSnapshot
		want string
	}{
		{
			name: "nil snapshot",
			snap: nil,
			want: "",
		},
		{
			name: "clean branch",
			snap: &StatusSnapshot{Branch: "main"},
			want: "main clean\n",
		},
		{
			name: "ahead behind and dirty",
			snap: &StatusSnapshot{
				Branch:           "feat/ui",
				Ahead:            2,
				Behind:           1,
				ChangedPathCount: 3,
				Paths: []StatusPath{
					{Path: "a.go", Index: "M", Worktree: " "},
					{Path: "b.go", Index: " ", Worktree: "M"},
					{Path: "c.go", Index: "?", Worktree: "?"},
				},
			},
			want: "feat/ui ↑2 ↓1 +1 ~1 ?1\n",
		},
		{
			name: "detached head with dirty count fallback",
			snap: &StatusSnapshot{
				Head:             "abc1234",
				ChangedPathCount: 4,
			},
			want: "abc1234 ~4\n",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := FormatStatusSummary(tc.snap); got != tc.want {
				t.Fatalf("FormatStatusSummary() = %q, want %q", got, tc.want)
			}
		})
	}
}
