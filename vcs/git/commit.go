package git

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/analytically/gdiff/core/changeset"
	"github.com/analytically/gdiff/diff"
	"github.com/analytically/gdiff/diff/coverage"
)

// CommitMeta holds full metadata for a single commit shown in `gdiff show`.
type CommitMeta struct {
	Hash      string `json:"hash"`
	Short     string `json:"short"`
	Parents   string `json:"parents,omitempty"`
	Refs      string `json:"refs,omitempty"`
	Author    string `json:"author"`
	Email     string `json:"email"`
	Date      string `json:"date"`
	Timestamp int64  `json:"timestamp,omitempty"`
	Day       string `json:"day,omitempty"`
	Subject   string `json:"subject"`
	Body      string `json:"body,omitempty"`
	Added     int    `json:"added,omitempty"`
	Deleted   int    `json:"deleted,omitempty"`
	LocalOnly bool   `json:"local_only,omitempty"`
}

// ParentHashes returns the commit's parent hashes in order.
func (c CommitMeta) ParentHashes() []string {
	return strings.Fields(c.Parents)
}

// IsMerge reports whether the commit has more than one parent.
func (c CommitMeta) IsMerge() bool {
	return len(c.ParentHashes()) > 1
}

// RebaseCommand returns the safe, explicit autosquash rebase command for this commit.
func (c CommitMeta) RebaseCommand() string {
	ref := c.Short
	if ref == "" {
		ref = c.Hash
	}
	if ref == "" {
		return ""
	}
	if strings.TrimSpace(c.Parents) == "" {
		return "git rebase -i --autosquash --root"
	}
	return fmt.Sprintf("git rebase -i --autosquash %s^", ref)
}

func validateGitRef(ref string) error {
	trimmed := strings.TrimSpace(ref)
	if strings.HasPrefix(trimmed, "-") {
		return fmt.Errorf("invalid git revision %q", ref)
	}
	return nil
}

// ResolveMergeBase resolves `git merge-base a b` safely for three-dot ranges (a...b).
func ResolveMergeBase(ctx context.Context, repoDir, a, b string) (string, error) {
	if a == "" {
		a = "HEAD"
	}
	if b == "" {
		b = "HEAD"
	}
	if err := validateGitRef(a); err != nil {
		return "", err
	}
	if err := validateGitRef(b); err != nil {
		return "", err
	}
	out, err := runGit(ctx, repoDir, "merge-base", a, b)
	if err != nil {
		return "", err
	}
	base := strings.TrimSpace(string(out))
	if base == "" {
		return "", fmt.Errorf("git merge-base %s %s returned empty revision", a, b)
	}
	return base, nil
}

// LoadCommitMeta loads commit header metadata for ref (default HEAD).
func LoadCommitMeta(ctx context.Context, repoDir, ref string) (CommitMeta, error) {
	if ref == "" {
		ref = "HEAD"
	}
	if err := validateGitRef(ref); err != nil {
		return CommitMeta{}, err
	}
	const sep = "\x1f"
	format := "%H" + sep + "%h" + sep + "%P" + sep + "%D" + sep + "%an" + sep + "%ae" + sep + "%ad" + sep + "%ct" + sep + "%s" + sep + "%b"
	cmd := exec.CommandContext(ctx, "git", "log", "-1", "--date=format-local:%Y-%m-%d %H:%M:%SZ", "--decorate=short", "--format="+format, "--end-of-options", ref)
	cmd.Dir = repoDir
	cmd.Env = append(os.Environ(), "GIT_OPTIONAL_LOCKS=0", "TZ=UTC")
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if stderr.Len() > 0 {
			return CommitMeta{}, fmt.Errorf("%s", strings.TrimSpace(stderr.String()))
		}
		return CommitMeta{}, err
	}
	parts := strings.SplitN(stdout.String(), sep, 10)
	if len(parts) < 10 {
		return CommitMeta{}, fmt.Errorf("unexpected git log metadata format for %s", ref)
	}
	ts, _ := strconv.ParseInt(strings.TrimSpace(parts[7]), 10, 64)
	day := ""
	if ts > 0 {
		day = time.Unix(ts, 0).Local().Format("Jan 2, 2006")
	}
	return CommitMeta{
		Hash:      strings.TrimSpace(parts[0]),
		Short:     strings.TrimSpace(parts[1]),
		Parents:   strings.TrimSpace(parts[2]),
		Refs:      strings.TrimSpace(parts[3]),
		Author:    parts[4],
		Email:     parts[5],
		Date:      parts[6],
		Timestamp: ts,
		Day:       day,
		Subject:   parts[8],
		Body:      strings.TrimSpace(parts[9]),
	}, nil
}

// BuildAgentReviewPack formats a full commit (metadata + patch + inline notes + uncovered lines + rebase recipe)
// as a ready-to-paste Markdown prompt for a coding agent.
func BuildAgentReviewPack(ctx context.Context, repoDir, ref string, notes []changeset.Note, pathspecs []string, cov *coverage.Profile) (string, CommitMeta, error) {
	meta, err := LoadCommitMeta(ctx, repoDir, ref)
	if err != nil {
		return "", CommitMeta{}, err
	}
	statArgs := []string{"show", "--first-parent", "--stat", "--format=", "-M", "--no-color", "--no-ext-diff", "--end-of-options", meta.Hash}
	patchArgs := []string{"show", "--first-parent", "--format=", "--patch", "-M", "--no-color", "--no-ext-diff", "-U3", "--end-of-options", meta.Hash}
	if len(pathspecs) > 0 {
		statArgs = append(append(statArgs, "--"), pathspecs...)
		patchArgs = append(append(patchArgs, "--"), pathspecs...)
	}
	statOut, _ := runGit(ctx, repoDir, statArgs...)
	patchOut, err := runGit(ctx, repoDir, patchArgs...)
	if err != nil {
		return "", meta, err
	}

	var b strings.Builder
	fmt.Fprintf(&b, "# Review commit %s — %s\n\n", meta.Short, meta.Subject)
	fmt.Fprintf(&b, "- **Commit:** `%s`\n", meta.Hash)
	if meta.Refs != "" {
		fmt.Fprintf(&b, "- **Refs:** %s\n", meta.Refs)
	}
	fmt.Fprintf(&b, "- **Author:** %s <%s>\n", meta.Author, meta.Email)
	fmt.Fprintf(&b, "- **Date:** %s\n", meta.Date)
	if meta.Body != "" {
		fmt.Fprintf(&b, "\n%s\n", meta.Body)
	}
	if len(notes) > 0 {
		b.WriteString("\n## Review notes\n\n")
		for _, n := range notes {
			loc := n.FilePath
			if n.Line > 0 {
				loc = fmt.Sprintf("%s:%d", n.FilePath, n.Line)
			}
			fmt.Fprintf(&b, "- **%s**: %s", loc, n.Summary)
			if n.Rationale != "" {
				fmt.Fprintf(&b, " — %s", n.Rationale)
			}
			b.WriteByte('\n')
		}
	}
	if len(statOut) > 0 {
		b.WriteString("\n## Files changed\n\n```text\n")
		b.WriteString(strings.TrimSpace(string(statOut)))
		b.WriteString("\n```\n")
	}
	if cov != nil {
		if uncov := uncoveredSummaryFromPatch(cov, patchOut); len(uncov) > 0 {
			b.WriteString("\n## Uncovered changed lines\n\n")
			for _, line := range uncov {
				b.WriteString("- " + line + "\n")
			}
		}
	}
	if rep := analyzeStructuralFromPatch(ctx, repoDir, meta.Hash, patchOut); len(rep.Symbols) > 0 || len(rep.Moved) > 0 {
		b.WriteString("\n## Structural summary\n\n")
		b.WriteString(diff.FormatStructuralSummary(rep))
	}
	b.WriteString("\n## Full diff\n\n```diff\n")
	b.Write(patchOut)
	if !bytes.HasSuffix(patchOut, []byte("\n")) {
		b.WriteByte('\n')
	}
	b.WriteString("```\n")
	b.WriteString("\n## Follow-up workflow\n\n")
	fmt.Fprintf(&b, "Please review this commit and fix any issues found as a fixup commit:\n\n```bash\ngit commit --fixup=%s\n%s\n```\n",
		meta.Short, meta.RebaseCommand())
	return b.String(), meta, nil
}

func uncoveredSummaryFromPatch(cov *coverage.Profile, patch []byte) []string {
	slices := diff.IndexPatch(patch)
	var out []string
	for _, sl := range slices {
		fd := diff.ParseSingleFile(patch[sl.Offset:sl.Offset+sl.Length], sl.Entry)
		var added []int
		for _, hk := range fd.Hunks {
			for _, ln := range hk.Lines {
				if ln.Kind == changeset.LineAdd && ln.NewNum > 0 {
					added = append(added, ln.NewNum)
				}
			}
		}
		if ranges := cov.UncoveredRanges(sl.Entry.Path, added); len(ranges) > 0 {
			c, tot := cov.FileDiffCoverage(sl.Entry.Path, added)
			pct := 0
			if tot > 0 {
				pct = (c * 100) / tot
			}
			out = append(out, fmt.Sprintf("**%s** (%d/%d, %d%%): lines %s", sl.Entry.Path, c, tot, pct, strings.Join(ranges, ", ")))
		}
	}
	return out
}
