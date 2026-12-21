// Package watch monitors repository and git metadata changes for live diff reloads.
package watch

// Event describes a debounced change observed in the repository.
type Event struct {
	FullRefresh bool
	Paths       []string // repo-relative slash-separated paths
}
