package tui

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"
)

const (
	maxPersistedAgentCards = 250
	maxPersistedCacheBytes = 4 << 20
	liveAgentCardID        = "__live__"
)

// persistedAgentCard stores a completed inline agent explanation/summary so it
// stays visible across scrolls, commit switches, hot-reloads, and restarts.
type persistedAgentCard struct {
	ID         string `json:"id"`
	CommitHash string `json:"commit_hash,omitempty"`
	FilePath   string `json:"file_path"`
	Side       string `json:"side,omitempty"` // "new" | "old"
	LineNum    int    `json:"line_num,omitempty"`
	IsHeader   bool   `json:"is_header,omitempty"`
	Meta       string `json:"meta"`            // e.g. "agy (low)"
	Title      string `json:"title,omitempty"` // extracted short title
	Body       string `json:"body"`            // markdown body
	Collapsed  bool   `json:"collapsed,omitempty"`
	CreatedAt  string `json:"created_at,omitempty"`
}

func (c persistedAgentCard) anchor() inlineAgentAnchor {
	return inlineAgentAnchor{
		filePath:     c.FilePath,
		side:         c.Side,
		lineNum:      c.LineNum,
		isFileHeader: c.IsHeader,
		commitHash:   c.CommitHash,
	}
}

func (c persistedAgentCard) matchesAnchor(a inlineAgentAnchor) bool {
	return c.CommitHash == a.commitHash &&
		c.FilePath == a.filePath &&
		c.Side == a.side &&
		c.LineNum == a.lineNum &&
		c.IsHeader == a.isFileHeader
}

func agentCardsCachePath(repoDir string) string {
	if repoDir == "" {
		return ""
	}
	base, err := os.UserCacheDir()
	if err != nil || base == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(filepath.Clean(repoDir)))
	return filepath.Join(base, "gdiff", "agent-responses", hex.EncodeToString(sum[:8])+".json")
}

func (a *App) loadPersistedAgentCards() {
	path := agentCardsCachePath(a.opts.RepoDir)
	if path == "" {
		return
	}
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxPersistedCacheBytes {
		return
	}
	data, err := io.ReadAll(io.LimitReader(f, maxPersistedCacheBytes+1))
	if err != nil || len(data) > maxPersistedCacheBytes {
		return
	}
	var cards []persistedAgentCard
	if json.Unmarshal(data, &cards) != nil {
		return
	}
	a.persistedAgentCards = cards
	a.persistedCardLinesCache = nil
}

func (a *App) savePersistedAgentCards() {
	path := agentCardsCachePath(a.opts.RepoDir)
	if path == "" {
		return
	}
	if len(a.persistedAgentCards) > maxPersistedAgentCards {
		a.persistedAgentCards = a.persistedAgentCards[len(a.persistedAgentCards)-maxPersistedAgentCards:]
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return
	}
	data, err := json.MarshalIndent(a.persistedAgentCards, "", "  ")
	if err != nil {
		return
	}
	tmp, err := os.CreateTemp(dir, ".agent-cards-*.tmp")
	if err != nil {
		return
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return
	}
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return
	}
	if err := os.Rename(tmpName, path); err != nil {
		_ = os.Remove(tmpName)
	}
}

func (a *App) persistedCardByID(id string) *persistedAgentCard {
	if id == "" || id == liveAgentCardID {
		return nil
	}
	for i := range a.persistedAgentCards {
		if a.persistedAgentCards[i].ID == id {
			return &a.persistedAgentCards[i]
		}
	}
	return nil
}

func (a *App) upsertPersistedAgentCard(anchor inlineAgentAnchor, meta, title, body string) string {
	for i := range a.persistedAgentCards {
		if a.persistedAgentCards[i].matchesAnchor(anchor) {
			a.persistedAgentCards[i].Meta = meta
			a.persistedAgentCards[i].Title = title
			a.persistedAgentCards[i].Body = body
			a.persistedAgentCards[i].Collapsed = false
			a.persistedAgentCards[i].CreatedAt = time.Now().UTC().Format(time.RFC3339)
			delete(a.persistedCardLinesCache, a.persistedAgentCards[i].ID)
			a.savePersistedAgentCards()
			return a.persistedAgentCards[i].ID
		}
	}
	sum := sha256.Sum256([]byte(fmt.Sprintf("%s|%s|%s|%d|%v|%d", anchor.commitHash, anchor.filePath, anchor.side, anchor.lineNum, anchor.isFileHeader, time.Now().UnixNano())))
	id := hex.EncodeToString(sum[:6])
	card := persistedAgentCard{
		ID:         id,
		CommitHash: anchor.commitHash,
		FilePath:   anchor.filePath,
		Side:       anchor.side,
		LineNum:    anchor.lineNum,
		IsHeader:   anchor.isFileHeader,
		Meta:       meta,
		Title:      title,
		Body:       body,
		Collapsed:  false,
		CreatedAt:  time.Now().UTC().Format(time.RFC3339),
	}
	a.persistedAgentCards = append(a.persistedAgentCards, card)
	a.savePersistedAgentCards()
	return id
}

func (a *App) togglePersistedAgentCard(id string) {
	if c := a.persistedCardByID(id); c != nil {
		c.Collapsed = !c.Collapsed
		a.savePersistedAgentCards()
		a.syncInlineAgentLayout(a.diffPaneWidth())
	}
}

func (a *App) deletePersistedAgentCard(id string) {
	for i := range a.persistedAgentCards {
		if a.persistedAgentCards[i].ID == id {
			a.persistedAgentCards = append(a.persistedAgentCards[:i], a.persistedAgentCards[i+1:]...)
			delete(a.persistedCardLinesCache, id)
			a.savePersistedAgentCards()
			a.syncInlineAgentLayout(a.diffPaneWidth())
			a.statusMsg = "removed agent response"
			return
		}
	}
}

type cachedCardLines struct {
	innerW int
	body   string
	lines  []styledRespLine
}

func (a *App) persistedCardStyledLinesCached(card *persistedAgentCard, innerW int) []styledRespLine {
	if innerW < 10 {
		innerW = 10
	}
	if a.persistedCardLinesCache == nil {
		a.persistedCardLinesCache = make(map[string]cachedCardLines)
	}
	if hit, ok := a.persistedCardLinesCache[card.ID]; ok && hit.innerW == innerW && hit.body == card.Body {
		return hit.lines
	}
	lines := a.renderAgentMarkdownLines(card.Body, innerW)
	a.persistedCardLinesCache[card.ID] = cachedCardLines{innerW: innerW, body: card.Body, lines: lines}
	return lines
}

func equalInlineBlocks(a, b []inlineAgentBlock) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
