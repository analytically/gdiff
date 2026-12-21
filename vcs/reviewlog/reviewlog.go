// Package reviewlog persists per-commit review rounds across rebases.
package reviewlog

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Round records one time a commit or branch was sent back for review.
type Round struct {
	ID        string    `json:"id,omitempty"`
	Number    int       `json:"number"`
	Commit    string    `json:"commit"`
	Short     string    `json:"short"`
	Subject   string    `json:"subject"`
	Branch    string    `json:"branch,omitempty"`
	SentAt    time.Time `json:"sentAt"`
	NoteCount int       `json:"noteCount,omitempty"`
	Uncovered int       `json:"uncovered,omitempty"`
	Action    string    `json:"action"` // "sent", "approved"
	Notes     []string  `json:"notes,omitempty"`
}

// Entry aggregates all review rounds for a single logical commit (tracked across rebases
// via Change-Id / subject key + SHA history).
type Entry struct {
	Key       string    `json:"key"`
	Subject   string    `json:"subject"`
	Branch    string    `json:"branch,omitempty"`
	Commits   []string  `json:"commits"`
	Rounds    []Round   `json:"rounds"`
	Approved  bool      `json:"approved,omitempty"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// Store persists review history inside <git-common-dir>/gdiff/reviews.json.
type Store struct {
	path    string
	Entries map[string]*Entry `json:"entries"`
	// BranchTotals maps branch name -> total number of review rounds sent.
	BranchTotals map[string]int `json:"branchTotals"`
}

// StorePath resolves <git-common-dir>/gdiff/reviews.json for repoDir (shared across worktrees).
func StorePath(ctx context.Context, repoDir string) (string, error) {
	out, err := exec.CommandContext(ctx, "git", "-C", repoDir, "rev-parse", "--git-common-dir").Output()
	if err != nil {
		return "", err
	}
	common := strings.TrimSpace(string(out))
	if !filepath.IsAbs(common) {
		common = filepath.Join(repoDir, common)
	}
	return filepath.Join(common, "gdiff", "reviews.json"), nil
}

// Open loads or initializes the repo's review history store.
func Open(ctx context.Context, repoDir string) (*Store, error) {
	p, err := StorePath(ctx, repoDir)
	if err != nil {
		return nil, err
	}
	return OpenPath(p)
}

// OpenPath loads or initializes a Store at an explicit path.
func OpenPath(path string) (*Store, error) {
	st := &Store{
		path:         path,
		Entries:      make(map[string]*Entry),
		BranchTotals: make(map[string]int),
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return st, nil
		}
		return nil, err
	}
	if err := json.Unmarshal(data, st); err != nil {
		return nil, err
	}
	if st.Entries == nil {
		st.Entries = make(map[string]*Entry)
	}
	if st.BranchTotals == nil {
		st.BranchTotals = make(map[string]int)
	}
	st.compactAll()
	return st, nil
}

// compactRounds collapses consecutive duplicate "sent" rounds for the exact same
// commit, notes, and uncovered count, then renumbers rounds sequentially.
func compactRounds(rounds []Round) []Round {
	if len(rounds) <= 1 {
		return rounds
	}
	out := make([]Round, 0, len(rounds))
	for _, r := range rounds {
		if n := len(out); n > 0 && sameSentRound(out[n-1], r) {
			if r.SentAt.After(out[n-1].SentAt) {
				out[n-1].SentAt = r.SentAt
			}
			continue
		}
		out = append(out, r)
	}
	sentN := 0
	for i := range out {
		if out[i].Action == "sent" {
			sentN++
		}
		out[i].Number = sentN
	}
	return out
}

func sameSentRound(a, b Round) bool {
	return a.Action == "sent" && b.Action == "sent" &&
		a.Commit == b.Commit &&
		a.Uncovered == b.Uncovered &&
		slices.Equal(a.Notes, b.Notes)
}

func (s *Store) compactAll() {
	totals := make(map[string]int)
	for _, e := range s.Entries {
		if e == nil {
			continue
		}
		e.Rounds = compactRounds(e.Rounds)
		for _, r := range e.Rounds {
			if r.Action == "sent" && r.Branch != "" {
				totals[r.Branch]++
			}
		}
	}
	s.BranchTotals = totals
}

// Save writes the store atomically to disk, merging concurrent updates under a file lock.
func (s *Store) Save() error {
	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	return withFileLock(s.path+".lock", func() error {
		disk, err := OpenPath(s.path)
		if err != nil {
			return err
		}
		s.mergeFrom(disk)
		data, err := json.MarshalIndent(s, "", "  ")
		if err != nil {
			return err
		}
		tmpFile, err := os.CreateTemp(dir, ".reviews-*.tmp")
		if err != nil {
			return err
		}
		tmpPath := tmpFile.Name()
		if _, err := tmpFile.Write(data); err != nil {
			_ = tmpFile.Close()
			_ = os.Remove(tmpPath)
			return err
		}
		if err := tmpFile.Chmod(0o600); err != nil {
			_ = tmpFile.Close()
			_ = os.Remove(tmpPath)
			return err
		}
		if err := tmpFile.Close(); err != nil {
			_ = os.Remove(tmpPath)
			return err
		}
		if err := os.Rename(tmpPath, s.path); err != nil {
			_ = os.Remove(tmpPath)
			return err
		}
		return nil
	})
}

func (s *Store) mergeFrom(other *Store) {
	if other == nil {
		return
	}
	for k, oe := range other.Entries {
		if oe == nil {
			continue
		}
		cur := s.Entries[k]
		if cur == nil {
			s.Entries[k] = oe
			continue
		}
		if oe.UpdatedAt.After(cur.UpdatedAt) {
			if oe.Subject != "" {
				cur.Subject = oe.Subject
			}
			if oe.Branch != "" {
				cur.Branch = oe.Branch
			}
			cur.UpdatedAt = oe.UpdatedAt
		}
		for _, c := range oe.Commits {
			if !contains(cur.Commits, c) {
				cur.Commits = append(cur.Commits, c)
			}
		}
		indexByKey := make(map[string]int, len(cur.Rounds))
		for idx, r := range cur.Rounds {
			indexByKey[roundDedupKey(r)] = idx
		}
		for _, r := range oe.Rounds {
			rk := roundDedupKey(r)
			if idx, exists := indexByKey[rk]; exists {
				if r.SentAt.After(cur.Rounds[idx].SentAt) {
					cur.Rounds[idx].SentAt = r.SentAt
				}
				continue
			}
			indexByKey[rk] = len(cur.Rounds)
			cur.Rounds = append(cur.Rounds, r)
		}
		sort.Slice(cur.Rounds, func(i, j int) bool {
			return cur.Rounds[i].SentAt.Before(cur.Rounds[j].SentAt)
		})
		cur.Rounds = compactRounds(cur.Rounds)
		if len(cur.Rounds) > 0 {
			last := cur.Rounds[len(cur.Rounds)-1]
			cur.Approved = last.Action == "approved"
			if last.SentAt.After(cur.UpdatedAt) {
				cur.UpdatedAt = last.SentAt
			}
		}
	}
	totals := make(map[string]int)
	for _, e := range s.Entries {
		for _, r := range e.Rounds {
			if r.Action == "sent" && r.Branch != "" {
				totals[r.Branch]++
			}
		}
	}
	s.BranchTotals = totals
}

func roundDedupKey(r Round) string {
	if r.ID != "" {
		return "id:" + r.ID
	}
	if r.Action == "sent" {
		return "sent|" + r.Commit + "|" + strconv.Itoa(r.Uncovered) + "|" + strings.Join(r.Notes, "\x1f")
	}
	return r.Action + "|" + r.Commit + "|" + r.SentAt.UTC().Format(time.RFC3339Nano)
}

func newRoundID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// KeyFor builds a stable key that survives git rebase rewrites.
// Prefers an explicit Change-Id trailer when present; otherwise uses normalized subject.
func KeyFor(subject, body, fallbackHash string) string {
	for _, line := range strings.Split(body, "\n") {
		trim := strings.TrimSpace(line)
		if strings.HasPrefix(trim, "Change-Id:") {
			id := strings.TrimSpace(strings.TrimPrefix(trim, "Change-Id:"))
			if id != "" {
				return "cid:" + id
			}
		}
	}
	subj := strings.ToLower(strings.TrimSpace(subject))
	if subj != "" {
		return "subj:" + subj
	}
	return "sha:" + fallbackHash
}

// RecordSent appends a new review round for a commit and returns the created Round.
func (s *Store) RecordSent(hash, short, subject, body, branch string, notes []string, uncovered int) Round {
	key := KeyFor(subject, body, hash)
	e := s.Entries[key]
	if e == nil {
		e = &Entry{
			Key:     key,
			Subject: subject,
			Branch:  branch,
		}
		s.Entries[key] = e
	}
	e.Subject = subject
	if branch != "" {
		e.Branch = branch
	}
	if !contains(e.Commits, hash) {
		e.Commits = append(e.Commits, hash)
	}
	now := time.Now().UTC()
	// Re-copying or re-sending the exact same commit SHA with identical notes and
	// coverage count is not a new review round; refresh the timestamp in place.
	if n := len(e.Rounds); n > 0 {
		last := e.Rounds[n-1]
		if last.Action == "sent" && last.Commit == hash && last.Uncovered == uncovered && slices.Equal(last.Notes, notes) {
			e.Rounds[n-1].SentAt = now
			e.UpdatedAt = now
			return e.Rounds[n-1]
		}
	}
	sentCount := 0
	for _, r := range e.Rounds {
		if r.Action == "sent" {
			sentCount++
		}
	}
	round := Round{
		ID:        newRoundID(),
		Number:    sentCount + 1,
		Commit:    hash,
		Short:     short,
		Subject:   subject,
		Branch:    branch,
		SentAt:    now,
		NoteCount: len(notes),
		Uncovered: uncovered,
		Action:    "sent",
		Notes:     append([]string(nil), notes...),
	}
	e.Rounds = append(e.Rounds, round)
	e.Approved = false
	e.UpdatedAt = round.SentAt
	if branch != "" {
		s.BranchTotals[branch]++
	}
	return round
}

// Approve marks a commit entry as approved.
func (s *Store) Approve(hash, short, subject, body, branch string) {
	key := KeyFor(subject, body, hash)
	e := s.Entries[key]
	if e == nil {
		e = &Entry{Key: key, Subject: subject, Branch: branch}
		s.Entries[key] = e
	}
	e.Subject = subject
	if branch != "" {
		e.Branch = branch
	}
	if !contains(e.Commits, hash) {
		e.Commits = append(e.Commits, hash)
	}
	e.Approved = true
	now := time.Now().UTC()
	e.UpdatedAt = now
	if n := len(e.Rounds); n > 0 {
		last := e.Rounds[n-1]
		if last.Action == "approved" && last.Commit == hash {
			e.Rounds[n-1].SentAt = now
			return
		}
	}
	e.Rounds = append(e.Rounds, Round{
		ID:      newRoundID(),
		Number:  s.SentCount(subject, body, hash),
		Commit:  hash,
		Short:   short,
		Subject: subject,
		Branch:  branch,
		SentAt:  now,
		Action:  "approved",
	})
}

// SentCount returns how many times a commit has been sent back for review (across rebases).
func (s *Store) SentCount(subject, body, hash string) int {
	if s == nil {
		return 0
	}
	key := KeyFor(subject, body, hash)
	e := s.Entries[key]
	if e == nil {
		return 0
	}
	n := 0
	for _, r := range e.Rounds {
		if r.Action == "sent" {
			n++
		}
	}
	return n
}

// EntryFor returns the review history entry for a commit, if any.
func (s *Store) EntryFor(subject, body, hash string) *Entry {
	if s == nil {
		return nil
	}
	return s.Entries[KeyFor(subject, body, hash)]
}

// BranchCount returns total review rounds recorded on branch.
func (s *Store) BranchCount(branch string) int {
	if s == nil || branch == "" {
		return 0
	}
	return s.BranchTotals[branch]
}

// SortedEntries returns all entries ordered by most recently updated.
func (s *Store) SortedEntries() []*Entry {
	if s == nil {
		return nil
	}
	out := make([]*Entry, 0, len(s.Entries))
	for _, e := range s.Entries {
		out = append(out, e)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].UpdatedAt.After(out[j].UpdatedAt)
	})
	return out
}

// FormatBadge returns a compact badge like "rev×2" (or "rev×2 ✓" if approved).
func (s *Store) FormatBadge(subject, body, hash string) string {
	e := s.EntryFor(subject, body, hash)
	if e == nil {
		return ""
	}
	n := s.SentCount(subject, body, hash)
	if n == 0 && !e.Approved {
		return ""
	}
	if e.Approved {
		if n > 0 {
			return fmt.Sprintf("rev×%d ✓", n)
		}
		return "rev ✓"
	}
	return fmt.Sprintf("rev×%d", n)
}

// CurrentBranch returns the active branch name (empty if detached).
func CurrentBranch(ctx context.Context, repoDir string) string {
	out, err := exec.CommandContext(ctx, "git", "-C", repoDir, "branch", "--show-current").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

func contains(list []string, v string) bool {
	for _, s := range list {
		if s == v {
			return true
		}
	}
	return false
}
