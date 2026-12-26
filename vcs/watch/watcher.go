// Package watch monitors repository and git metadata changes for live diff reloads.
package watch

// Event describes a debounced change observed in the repository.
type Event struct {
	FullRefresh bool
	IndexOnly   bool     // true when FullRefresh came from .git/index or working-tree dir moves (not HEAD/refs)
	Paths       []string // repo-relative slash-separated paths
}
