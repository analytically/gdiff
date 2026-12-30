// Package vcs formats repository status and commit log views across supported VCS tools.
package vcs

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"strconv"
	"strings"

	"github.com/analytically/gdiff/core/theme"
)

// LogOptions configures `gdiff log`.
type LogOptions struct {
	Dir         string
	Target      string
	Pathspecs   []string
	All         bool
	FirstParent bool
	MaxCount    int
	HasMaxCount bool
	Author      string
	Grep        string
	Since       string
	Until       string
	Format      string // "medium" or "compact"
	Oneline     bool
	Color       string // "auto", "always", "never"
	ThemeID     string
	ASCII       bool
	VCS         string
}

// CommitEntry represents one commit in repository history.
type CommitEntry struct {
	Hash      string
	Short     string
	Parents   []string
	Refs      string
	Author    string
	Email     string
	Date      string
	Timestamp int64
	Subject   string
	Body      string
}

// LoadLog fetches repository commit history using Git (or JJ/Sapling if selected/detected).
func LoadLog(ctx context.Context, opts LogOptions) ([]CommitEntry, error) {
	if strings.HasPrefix(strings.TrimSpace(opts.Target), "-") {
		return nil, fmt.Errorf("invalid log target %q", opts.Target)
	}
	prov := Provider(opts.VCS)
	if prov == "" {
		prov = Detect(opts.Dir)
	}
	if (prov == ProviderJJ || prov == ProviderSapling) && (opts.Author != "" || opts.Grep != "" || opts.Since != "" || opts.Until != "" || opts.All || opts.FirstParent || len(opts.Pathspecs) > 0) {
		return nil, fmt.Errorf("%s history supports only revision and count filters", prov)
	}
	switch prov {
	case ProviderJJ:
		return loadJJLog(ctx, opts)
	case ProviderSapling:
		return loadSaplingLog(ctx, opts)
	case ProviderGit, "":
		return loadGitLog(ctx, opts)
	default:
		return nil, fmt.Errorf("unknown VCS provider %q", prov)
	}
}

func loadGitLog(ctx context.Context, opts LogOptions) ([]CommitEntry, error) {
	const recSep = "\x1e"
	const fieldSep = "\x1f"
	format := "%H" + fieldSep + "%h" + fieldSep + "%P" + fieldSep + "%D" + fieldSep +
		"%an" + fieldSep + "%ae" + fieldSep + "%ad" + fieldSep + "%ct" + fieldSep + "%s" + fieldSep + "%b" + recSep

	args := []string{
		"log",
		"--format=" + format,
		"--date=format-local:%Y-%m-%d %H:%M:%SZ",
		"--decorate=short",
	}
	if opts.All {
		args = append(args, "--all")
	}
	if opts.FirstParent {
		args = append(args, "--first-parent")
	}
	if opts.HasMaxCount && opts.MaxCount == 0 {
		return nil, nil
	}
	if opts.HasMaxCount && opts.MaxCount > 0 {
		args = append(args, "-n", strconv.Itoa(opts.MaxCount))
	}
	if opts.Author != "" {
		args = append(args, "--author="+opts.Author)
	}
	if opts.Grep != "" {
		args = append(args, "--grep="+opts.Grep)
	}
	if opts.Since != "" {
		args = append(args, "--since="+opts.Since)
	}
	if opts.Until != "" {
		args = append(args, "--until="+opts.Until)
	}
	if opts.Target != "" {
		args = append(args, "--end-of-options", opts.Target)
	}
	if len(opts.Pathspecs) > 0 {
		args = append(args, "--")
		args = append(args, opts.Pathspecs...)
	}

	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = opts.Dir
	cmd.Env = append(cmd.Environ(), "GIT_OPTIONAL_LOCKS=0", "TZ=UTC")
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if stderr.Len() > 0 {
			msg := strings.TrimSpace(stderr.String())
			return nil, fmt.Errorf("%s", msg)
		}
		return nil, fmt.Errorf("git log: %w", err)
	}

	raw := stdout.String()
	var commits []CommitEntry
	for _, rec := range strings.Split(raw, recSep) {
		rec = strings.TrimLeft(rec, "\r\n")
		if rec == "" {
			continue
		}
		parts := strings.SplitN(rec, fieldSep, 10)
		if len(parts) < 10 {
			continue
		}
		var parents []string
		if p := strings.TrimSpace(parts[2]); p != "" {
			parents = strings.Fields(p)
		}
		ts, _ := strconv.ParseInt(strings.TrimSpace(parts[7]), 10, 64)
		commits = append(commits, CommitEntry{
			Hash:      parts[0],
			Short:     parts[1],
			Parents:   parents,
			Refs:      strings.TrimSpace(parts[3]),
			Author:    parts[4],
			Email:     parts[5],
			Date:      parts[6],
			Timestamp: ts,
			Subject:   parts[8],
			Body:      strings.TrimSpace(parts[9]),
		})
	}
	return commits, nil
}

func loadJJLog(ctx context.Context, opts LogOptions) ([]CommitEntry, error) {
	if _, err := exec.LookPath("jj"); err != nil {
		return nil, fmt.Errorf("jj is not installed on PATH")
	}
	tmpl := `commit_id ++ "\x1f" ++ commit_id.short() ++ "\x1f" ++ parents.map(|p| p.commit_id()).join(" ") ++ "\x1f" ++ bookmarks.join(", ") ++ "\x1f" ++ author.name() ++ "\x1f" ++ author.email() ++ "\x1f" ++ author.timestamp() ++ "\x1f" ++ description.first_line() ++ "\x1f" ++ description ++ "\x1e"`
	args := []string{"log", "--no-graph", "-T", tmpl}
	if opts.HasMaxCount && opts.MaxCount == 0 {
		return nil, nil
	}
	if opts.HasMaxCount && opts.MaxCount > 0 {
		args = append(args, "-n", strconv.Itoa(opts.MaxCount))
	}
	if opts.Target != "" {
		args = append(args, "-r", opts.Target)
	}
	cmd := exec.CommandContext(ctx, "jj", args...)
	cmd.Dir = opts.Dir
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("jj log: %w", err)
	}
	var commits []CommitEntry
	for _, rec := range strings.Split(string(out), "\x1e") {
		rec = strings.TrimSpace(rec)
		if rec == "" {
			continue
		}
		parts := strings.Split(rec, "\x1f")
		if len(parts) < 9 {
			continue
		}
		commits = append(commits, CommitEntry{
			Hash:    parts[0],
			Short:   parts[1],
			Parents: strings.Fields(parts[2]),
			Refs:    parts[3],
			Author:  parts[4],
			Email:   parts[5],
			Date:    parts[6],
			Subject: parts[7],
			Body:    strings.TrimSpace(parts[8]),
		})
	}
	return commits, nil
}

func loadSaplingLog(ctx context.Context, opts LogOptions) ([]CommitEntry, error) {
	if _, err := exec.LookPath("sl"); err != nil {
		return nil, fmt.Errorf("sl (Sapling) is not installed on PATH")
	}
	tmpl := `{node}\x1f{node|short}\x1f{p1node}\x1f{bookmarks}\x1f{author|person}\x1f{author|email}\x1f{date|isodate}\x1f{desc|firstline}\x1f{desc}\x1e`
	args := []string{"log", "-T", tmpl}
	if opts.HasMaxCount && opts.MaxCount == 0 {
		return nil, nil
	}
	if opts.MaxCount > 0 {
		args = append(args, "-l", strconv.Itoa(opts.MaxCount))
	}
	if opts.Target != "" {
		args = append(args, "-r", opts.Target)
	}
	cmd := exec.CommandContext(ctx, "sl", args...)
	cmd.Dir = opts.Dir
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("sl log: %w", err)
	}
	var commits []CommitEntry
	for _, rec := range strings.Split(string(out), "\x1e") {
		rec = strings.TrimSpace(rec)
		if rec == "" {
			continue
		}
		parts := strings.Split(rec, "\x1f")
		if len(parts) < 9 {
			continue
		}
		commits = append(commits, CommitEntry{
			Hash:    parts[0],
			Short:   parts[1],
			Parents: strings.Fields(parts[2]),
			Refs:    parts[3],
			Author:  parts[4],
			Email:   parts[5],
			Date:    parts[6],
			Subject: parts[7],
			Body:    strings.TrimSpace(parts[8]),
		})
	}
	return commits, nil
}

// FormatLog formats commits as medium or compact static output honoring theme & color.
func FormatLog(commits []CommitEntry, opts LogOptions, color bool) string {
	th := theme.Resolve(opts.ThemeID)
	paint := func(s, code string) string {
		if !color || code == "" {
			return s
		}
		return code + s + "\x1b[0m"
	}
	hashCol := theme.TrueColorFG(th.ModFG)
	refCol := theme.TrueColorFG(th.Accent)
	mutedCol := theme.TrueColorFG(th.Muted)
	compact := opts.Oneline || strings.EqualFold(opts.Format, "compact")

	bullet := "●"
	if opts.ASCII {
		bullet = "*"
	}

	var b strings.Builder
	for i, c := range commits {
		if compact {
			refs := ""
			if c.Refs != "" {
				refs = " " + paint("("+c.Refs+")", refCol)
			}
			fmt.Fprintf(&b, "%s %s%s %s\n", paint(bullet, refCol), paint(c.Short, hashCol), refs, c.Subject)
			continue
		}
		if i > 0 {
			b.WriteByte('\n')
		}
		refs := ""
		if c.Refs != "" {
			refs = " " + paint("("+c.Refs+")", refCol)
		}
		fmt.Fprintf(&b, "%s  %s %s%s\n", paint(bullet, refCol), paint("commit", hashCol), paint(c.Hash, hashCol), refs)
		fmt.Fprintf(&b, "Author: %s <%s>\n", c.Author, c.Email)
		fmt.Fprintf(&b, "Date:   %s\n", paint(c.Date, mutedCol))
		fmt.Fprintf(&b, "\n    %s\n", c.Subject)
		if c.Body != "" {
			for _, ln := range strings.Split(c.Body, "\n") {
				fmt.Fprintf(&b, "    %s\n", ln)
			}
		}
	}
	return b.String()
}
