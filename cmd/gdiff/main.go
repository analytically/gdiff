package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/analytically/gdiff/agent/agents"
	"github.com/analytically/gdiff/agent/session"
	"github.com/analytically/gdiff/agent/skills"
	"github.com/analytically/gdiff/agent/stml"
	"github.com/analytically/gdiff/cli/completion"
	"github.com/analytically/gdiff/cli/extension"
	"github.com/analytically/gdiff/cli/feedback"
	"github.com/analytically/gdiff/cli/update"
	"github.com/analytically/gdiff/core/changeset"
	"github.com/analytically/gdiff/core/config"
	"github.com/analytically/gdiff/core/diag"
	"github.com/analytically/gdiff/core/theme"
	"github.com/analytically/gdiff/core/version"
	"github.com/analytically/gdiff/diff"
	"github.com/analytically/gdiff/diff/coverage"
	"github.com/analytically/gdiff/tui"
	"github.com/analytically/gdiff/tui/pager"
	"github.com/analytically/gdiff/vcs"
	"github.com/analytically/gdiff/vcs/gh"
	"github.com/analytically/gdiff/vcs/git"
	"github.com/analytically/gdiff/vcs/reviewlog"
	"golang.org/x/term"
)

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	ctx, stop := notifyShutdownContext(context.Background())
	defer stop()

	// Strip optional leading "--" (e.g. `gdiff -- pager`).
	if len(args) > 0 && args[0] == "--" {
		args = args[1:]
	}

	// Handle leading global flags before checking bare/piped stdin so `git diff | gdiff --experimental` works.
	experimental := false
	diagOpts := diag.OptionsFromEnv()
	var diagSess *diag.Session
	startDiag := func() error {
		if diagSess != nil {
			return nil
		}
		var err error
		diagSess, err = diag.Start(diagOpts)
		return err
	}
	defer func() {
		if diagSess != nil {
			_ = diagSess.Close()
		}
	}()
	var enableExts []string
	var disableExts []string
	for len(args) > 0 {
		switch args[0] {
		case "-h", "--help":
			printRootHelp(os.Stdout)
			return 0
		case "-v", "--version":
			fmt.Println(version.Version)
			return 0
		case "--experimental":
			experimental = true
			args = args[1:]
		case "--no-extensions":
			disableExts = append(disableExts, "hunk.gh")
			args = args[1:]
		case "--pprof":
			if len(args) < 2 || strings.HasPrefix(args[1], "-") {
				fmt.Fprintln(os.Stderr, "`--pprof` requires an address (e.g. 127.0.0.1:6060 or :0).")
				return 1
			}
			diagOpts.PprofAddr = args[1]
			args = args[2:]
		case "--debug-log":
			if len(args) < 2 || strings.HasPrefix(args[1], "-") {
				fmt.Fprintln(os.Stderr, "`--debug-log` requires a file path (or `1`).")
				return 1
			}
			diagOpts.LogPath = args[1]
			args = args[2:]
		case "--cpu-profile":
			if len(args) < 2 || strings.HasPrefix(args[1], "-") {
				fmt.Fprintln(os.Stderr, "`--cpu-profile` requires an output file path.")
				return 1
			}
			diagOpts.CPUProfile = args[1]
			args = args[2:]
		case "--trace":
			if len(args) < 2 || strings.HasPrefix(args[1], "-") {
				fmt.Fprintln(os.Stderr, "`--trace` requires an output file path.")
				return 1
			}
			diagOpts.TracePath = args[1]
			args = args[2:]
		case "--extension":
			if len(args) < 2 || strings.HasPrefix(args[1], "-") {
				fmt.Fprintln(os.Stderr, "`--extension` requires an extension entry path.")
				return 1
			}
			fmt.Fprintln(os.Stderr, "--extension is unavailable in this build")
			return 2
		case "--disable-extension", "--enable-extension":
			if len(args) < 2 || args[1] != "hunk.gh" {
				fmt.Fprintf(os.Stderr, "%s requires the bundled extension ID hunk.gh\n", args[0])
				return 2
			}
			if args[0] == "--enable-extension" {
				enableExts = append(enableExts, args[1])
			} else {
				disableExts = append(disableExts, args[1])
			}
			args = args[2:]
		default:
			goto dispatch
		}
	}

	// Bare `gdiff` (or only global flags): print help unless stdin is piped with a diff/patch.
	if err := startDiag(); err != nil {
		fmt.Fprintf(os.Stderr, "gdiff: %v\n", err)
		return 1
	}
	if fi, err := os.Stdin.Stat(); err == nil && (fi.Mode()&os.ModeCharDevice) == 0 {
		data, err := io.ReadAll(os.Stdin)
		if err != nil {
			fmt.Fprintf(os.Stderr, "gdiff: %v\n", err)
			return 1
		}
		if !pager.ShouldPassthrough(os.Stdout) && pager.LooksLikePatch(data) {
			if bytes.IndexByte(data, 0x1b) >= 0 {
				data = pager.StripANSI(data)
			}
			cwd, _ := os.Getwd()
			cfgDir := cwd
			if r, rerr := git.FindRepoRoot(ctx, cwd); rerr == nil {
				cfgDir = r
			}
			opts := defaultOptions(cfgDir)
			opts.Experimental = experimental
			opts.Source = changeset.SourcePatch
			opts.RawPatch = data
			opts.Label = "stdin"
			if err := tui.New(opts).Run(ctx); err != nil {
				fmt.Fprintf(os.Stderr, "gdiff: %v\n", err)
				return 1
			}
			return 0
		}
		if err := pager.CopyAll(strings.NewReader(string(data)), os.Stdout); err != nil {
			return 1
		}
		return 0
	}
	printRootHelp(os.Stdout)
	return 0

dispatch:
	if err := startDiag(); err != nil {
		fmt.Fprintf(os.Stderr, "gdiff: %v\n", err)
		return 1
	}
	cmd := args[0]
	rest := args[1:]

	switch cmd {
	case "daemon":
		return session.RunDaemonCLI(ctx, rest, os.Stdout, os.Stderr)

	case "session":
		return session.RunSessionCLI(ctx, rest, os.Stdin, os.Stdout, os.Stderr)

	case "completion":
		if len(rest) == 0 || hasFlag(rest, "-h") || hasFlag(rest, "--help") {
			printCompletionHelp(os.Stdout)
			return 0
		}
		script, err := completion.Render(rest[0])
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		fmt.Fprint(os.Stdout, script)
		return 0

	case "skill":
		return runSkill(rest)

	case "markup":
		return runMarkup(rest)

	case "extension", "ext":
		if hasFlag(rest, "-h") || hasFlag(rest, "--help") {
			printExtensionHelp(os.Stdout)
			return 0
		}
		return extension.Run(ctx, rest, os.Stdout, os.Stderr)

	case "update":
		return runUpdate(ctx, rest)

	case "feedback":
		return runFeedback(rest)

	case "status":
		return runStatus(ctx, rest, experimental)

	case "log":
		return runLog(ctx, rest, experimental)

	case "open":
		return runOpen(ctx, rest)

	case "gh":
		cwd, _ := os.Getwd()
		cfg := config.Load(cwd)
		if isExtDisabled("hunk.gh", cfg.Extensions.Disabled, disableExts, enableExts) {
			fmt.Fprintln(os.Stderr, `Extension "hunk.gh" is disabled. Re-enable it for one run by adding `+"`--enable-extension hunk.gh`"+` before `+"`gh`.")
			return 1
		}
		return runGH(ctx, rest, experimental)

	case "stash":
		return runStash(ctx, rest, experimental)

	case "resume":
		return runResume(ctx, rest)

	case "pager":
		return runPager(ctx, rest, experimental)

	case "difftool":
		return runDifftool(ctx, rest, experimental)

	case "diff", "show", "patch":
		return runReview(ctx, cmd, rest, experimental)

	case "review-pack":
		return runReviewPack(ctx, rest)

	case "reviews":
		return runReviews(ctx, rest)

	case "structural":
		return runStructural(ctx, rest)

	case "send":
		return runSend(ctx, rest)

	default:
		// If it looks like a known review flag, range, commit SHA, or git branch/ref, open directly.
		if isReviewFlag(cmd) || cmd == "--" || isHexCommitArg(cmd) {
			return runReview(ctx, "shorthand", args, experimental)
		}
		if isGitRefOrRangeArg(ctx, cmd) {
			return runReview(ctx, "diff", args, experimental)
		}
		fmt.Fprintf(os.Stderr, "Unknown command: %s\nRun `gdiff --help` for usage.\n", cmd)
		return 1
	}
}

func isGitRefOrRangeArg(ctx context.Context, arg string) bool {
	if arg == "" || strings.HasPrefix(arg, "-") {
		return false
	}
	cwd, err := os.Getwd()
	if err != nil {
		return false
	}
	root, err := git.FindRepoRoot(ctx, cwd)
	if err != nil {
		return false
	}
	if left, right, _, ok := splitGitRangeSpec(arg); ok {
		_, lerr := git.LoadCommitMeta(ctx, root, left)
		_, rerr := git.LoadCommitMeta(ctx, root, right)
		return lerr == nil && rerr == nil
	}
	_, err = git.LoadCommitMeta(ctx, root, arg)
	return err == nil
}

func isHexCommitArg(s string) bool {
	if len(s) < 7 || len(s) > 64 {
		return false
	}
	for i := 0; i < len(s); i++ {
		b := s[i]
		if (b < '0' || b > '9') && (b < 'a' || b > 'f') && (b < 'A' || b > 'F') {
			return false
		}
	}
	return true
}

func isExtDisabled(id string, cfgDisabled, cliDisabled, cliEnabled []string) bool {
	for _, e := range cliEnabled {
		if e == id {
			return false
		}
	}
	for _, d := range cliDisabled {
		if d == id {
			return true
		}
	}
	for _, d := range cfgDisabled {
		if d == id {
			return true
		}
	}
	return false
}

func isReviewFlag(flag string) bool {
	if !strings.HasPrefix(flag, "-") {
		return false
	}
	name := flag
	if i := strings.IndexByte(name, '='); i >= 0 {
		name = name[:i]
	}
	switch name {
	case "--mode", "--cursor-line", "--theme", "--agent-context", "--coverage", "--no-coverage",
		"--hide-mermaid", "--no-hide-mermaid", "--hide-go-imports", "--no-hide-go-imports",
		"--collapse-generated", "--no-collapse-generated",
		"--structural", "--no-structural",
		"--ignore-comments", "--no-ignore-comments",
		"--render-markdown", "--no-render-markdown",
		"--italic-comments", "--no-italic-comments",
		"--ignore-whitespace", "--no-ignore-whitespace", "--ignore-all-space", "--pager",
		"--line-numbers", "--no-line-numbers", "-x", "--tab-width", "--file-gap",
		"--hunk-gap", "--wheel-scroll-lines", "--scroll-off", "--wrap", "--no-wrap",
		"--hunk-headers", "--no-hunk-headers", "--sidebar", "--no-sidebar", "--commits", "--no-commits",
		"--agent-notes", "--no-agent-notes", "--transparent-bg", "--no-transparent-bg",
		"--web", "--no-open", "--files", "--staged", "--cached",
		"--exclude-untracked", "--no-exclude-untracked", "--benchmark", "--vcs":
		return true
	}
	return false
}

func runSkill(args []string) int {
	if len(args) == 0 || hasFlag(args, "-h") || hasFlag(args, "--help") {
		printSkillHelp(os.Stdout)
		return 0
	}
	sub := args[0]
	name := ""
	if len(args) > 1 {
		name = args[1]
	}
	switch sub {
	case "show":
		doc, err := skills.Read(name)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		fmt.Fprint(os.Stdout, doc)
		return 0
	case "path":
		p, err := skills.Path(name)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		fmt.Fprintln(os.Stdout, p)
		return 0
	default:
		fmt.Fprintf(os.Stderr, "Unknown skill subcommand: %s\n", sub)
		return 2
	}
}

func runMarkup(args []string) int {
	if len(args) == 0 || hasFlag(args, "-h") || hasFlag(args, "--help") {
		printMarkupHelp(os.Stdout)
		return 0
	}
	sub := args[0]
	rest := args[1:]
	switch sub {
	case "guide":
		fmt.Fprint(os.Stdout, stml.Guide())
		return 0
	case "render":
		width := stml.DefaultWidth
		colorMode := "auto"
		themeID := theme.DefaultThemeID
		asJSON := false
		src := ""
		for i := 0; i < len(rest); i++ {
			a := rest[i]
			switch {
			case a == "--json":
				asJSON = true
			case a == "--width" && i+1 < len(rest):
				i++
				if n, err := strconv.Atoi(rest[i]); err == nil && n > 0 {
					width = n
				}
			case a == "--color" && i+1 < len(rest):
				i++
				colorMode = rest[i]
			case a == "--theme" && i+1 < len(rest):
				i++
				themeID = rest[i]
			case !strings.HasPrefix(a, "-") || a == "-":
				src = a
			}
		}
		if src == "" {
			fmt.Fprintln(os.Stderr, "Usage: gdiff markup render (<file> | -)")
			return 2
		}
		var data []byte
		var err error
		if src == "-" {
			data, err = io.ReadAll(os.Stdin)
		} else {
			data, err = os.ReadFile(src)
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		useColor := shouldUseColor(colorMode)
		res := stml.Render(string(data), width, useColor, themeID)
		if asJSON {
			enc := json.NewEncoder(os.Stdout)
			enc.SetIndent("", "  ")
			_ = enc.Encode(res)
			return 0
		}
		for _, ln := range res.Lines {
			fmt.Fprintln(os.Stdout, ln)
		}
		for _, note := range res.Notes {
			fmt.Fprintf(os.Stderr, "note: %s\n", note)
		}
		return 0
	default:
		fmt.Fprintf(os.Stderr, "Unknown markup subcommand: %s\n", sub)
		return 2
	}
}

func runUpdate(ctx context.Context, args []string) int {
	if hasFlag(args, "-h") || hasFlag(args, "--help") {
		printUpdateHelp(os.Stdout)
		return 0
	}
	var opts update.Options
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--check":
			opts.Check = true
		case a == "--method":
			if i+1 >= len(args) {
				fmt.Fprintln(os.Stderr, "--method requires a value")
				return 1
			}
			i++
			opts.Method = args[i]
		case strings.HasPrefix(a, "--method="):
			opts.Method = strings.TrimPrefix(a, "--method=")
		case strings.HasPrefix(a, "-"):
			fmt.Fprintf(os.Stderr, "error: unknown option '%s'\n", a)
			return 1
		default:
			opts.Version = a
		}
	}
	return update.Run(ctx, opts, os.Stdout, os.Stderr)
}

func runFeedback(args []string) int {
	if hasFlag(args, "-h") || hasFlag(args, "--help") {
		printFeedbackHelp(os.Stdout)
		return 0
	}
	var opts feedback.Options
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--dry-run":
			opts.DryRun = true
		case a == "--skip-confirm":
			opts.SkipConfirm = true
		case a == "--json":
			opts.JSON = true
		case (a == "-m" || a == "--message") && i+1 < len(args):
			i++
			opts.MessageFlag = args[i]
			opts.HasMessage = true
		case strings.HasPrefix(a, "--message="):
			opts.MessageFlag = strings.TrimPrefix(a, "--message=")
			opts.HasMessage = true
		case (a == "-F" || a == "--file") && i+1 < len(args):
			i++
			opts.File = args[i]
		case strings.HasPrefix(a, "--file="):
			opts.File = strings.TrimPrefix(a, "--file=")
		case a == "--email" && i+1 < len(args):
			i++
			opts.Email = args[i]
		case strings.HasPrefix(a, "--email="):
			opts.Email = strings.TrimPrefix(a, "--email=")
		case strings.HasPrefix(a, "-"):
			fmt.Fprintf(os.Stderr, "error: unknown option '%s'\n", a)
			return 1
		default:
			opts.Words = append(opts.Words, a)
		}
	}
	cwd, _ := os.Getwd()
	cfg := config.Load(cwd)
	return feedback.Run(opts, cfg, os.Stdin, os.Stdout, os.Stderr)
}

func runStatus(ctx context.Context, args []string, experimental bool) int {
	if hasFlag(args, "-h") || hasFlag(args, "--help") {
		printStatusHelp(os.Stdout)
		return 0
	}
	for i := 0; i < len(args); i++ {
		name, _, hasEq := strings.Cut(args[i], "=")
		switch name {
		case "--vcs", "--color", "--theme":
			v, err := optionValue(args, &i)
			if err != nil || v == "" || (name == "--color" && v != "auto" && v != "always" && v != "never") {
				fmt.Fprintln(os.Stderr, "invalid value for", name)
				return 2
			}
		case "--static", "--json", "--summary", "--no-extensions":
			if hasEq {
				fmt.Fprintln(os.Stderr, "unknown status option", args[i])
				return 2
			}
		default:
			fmt.Fprintln(os.Stderr, "unknown status option", args[i])
			return 2
		}
	}
	asJSON := hasFlag(args, "--json")
	asSummary := hasFlag(args, "--summary")
	static := hasFlag(args, "--static")
	vcsOverride := flagVal(args, "--vcs")
	themeID := flagVal(args, "--theme")

	cwd, _ := os.Getwd()
	snap, err := vcs.CollectStatus(ctx, cwd, vcsOverride)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	if asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(snap)
		return 0
	}
	if asSummary {
		fmt.Fprint(os.Stdout, vcs.FormatStatusSummary(&snap))
		return 0
	}
	isTTY := term.IsTerminal(int(os.Stdin.Fd())) && term.IsTerminal(int(os.Stdout.Fd()))
	if static || !isTTY {
		out := vcs.FormatStatusText(snap)
		if shouldUseColor(flagVal(args, "--color")) {
			first, rest, found := strings.Cut(out, "\n")
			out = theme.TrueColorFG(theme.Resolve(themeID).Accent) + first + "\x1b[0m"
			if found {
				out += "\n" + rest
			}
		}
		fmt.Fprint(os.Stdout, out)
		return 0
	}
	opts := defaultOptions(cwd)
	opts.Experimental = experimental
	if themeID != "" {
		opts.Theme = themeID
	}
	if err := tui.RunStatus(ctx, snap, opts); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return 0
}

func runLog(ctx context.Context, args []string, experimental bool) int {
	if hasFlag(args, "-h") || hasFlag(args, "--help") {
		printLogHelp(os.Stdout)
		return 0
	}
	cwd, _ := os.Getwd()
	cfg := config.Load(cwd)
	lopts := vcs.LogOptions{
		Dir:     cwd,
		Format:  "medium",
		Color:   "auto",
		ThemeID: cfg.Theme,
	}
	if lopts.ThemeID == "" {
		lopts.ThemeID = theme.DefaultThemeID
	}
	static := false
	inPathspecs := false
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			inPathspecs = true
			continue
		}
		if inPathspecs {
			lopts.Pathspecs = append(lopts.Pathspecs, a)
			continue
		}
		switch {
		case a == "--all":
			lopts.All = true
		case a == "--first-parent":
			lopts.FirstParent = true
		case a == "--oneline":
			lopts.Oneline = true
		case a == "--ascii":
			lopts.ASCII = true
		case a == "--static":
			static = true
		case (a == "-n" || a == "--max-count") && i+1 < len(args):
			i++
			n, err := strconv.Atoi(args[i])
			if err != nil || n < 0 {
				fmt.Fprintf(os.Stderr, "error: invalid max-count '%s'\n", args[i])
				return 1
			}
			lopts.MaxCount = n
			lopts.HasMaxCount = true
		case strings.HasPrefix(a, "-n") && len(a) > 2 && !strings.HasPrefix(a, "--"):
			n, err := strconv.Atoi(a[2:])
			if err != nil || n < 0 {
				fmt.Fprintf(os.Stderr, "error: invalid max-count '%s'\n", a[2:])
				return 1
			}
			lopts.MaxCount = n
			lopts.HasMaxCount = true
		case strings.HasPrefix(a, "--max-count="):
			val := strings.TrimPrefix(a, "--max-count=")
			n, err := strconv.Atoi(val)
			if err != nil || n < 0 {
				fmt.Fprintf(os.Stderr, "error: invalid max-count '%s'\n", val)
				return 1
			}
			lopts.MaxCount = n
			lopts.HasMaxCount = true
		case a == "--author" && i+1 < len(args):
			i++
			lopts.Author = args[i]
		case strings.HasPrefix(a, "--author="):
			lopts.Author = strings.TrimPrefix(a, "--author=")
		case a == "--grep" && i+1 < len(args):
			i++
			lopts.Grep = args[i]
		case strings.HasPrefix(a, "--grep="):
			lopts.Grep = strings.TrimPrefix(a, "--grep=")
		case a == "--since" && i+1 < len(args):
			i++
			lopts.Since = args[i]
		case strings.HasPrefix(a, "--since="):
			lopts.Since = strings.TrimPrefix(a, "--since=")
		case a == "--until" && i+1 < len(args):
			i++
			lopts.Until = args[i]
		case strings.HasPrefix(a, "--until="):
			lopts.Until = strings.TrimPrefix(a, "--until=")
		case a == "--color" && i+1 < len(args):
			i++
			lopts.Color = args[i]
		case strings.HasPrefix(a, "--color="):
			lopts.Color = strings.TrimPrefix(a, "--color=")
		case a == "--format" && i+1 < len(args):
			i++
			lopts.Format = args[i]
		case strings.HasPrefix(a, "--format="):
			lopts.Format = strings.TrimPrefix(a, "--format=")
		case a == "--theme" && i+1 < len(args):
			i++
			lopts.ThemeID = args[i]
		case strings.HasPrefix(a, "--theme="):
			lopts.ThemeID = strings.TrimPrefix(a, "--theme=")
		case a == "--vcs" && i+1 < len(args):
			i++
			lopts.VCS = args[i]
		case strings.HasPrefix(a, "--vcs="):
			lopts.VCS = strings.TrimPrefix(a, "--vcs=")
		case a == "--extension" || a == "--disable-extension" || a == "--enable-extension":
			fmt.Fprintf(os.Stderr, "%s is unavailable for review commands\n", a)
			return 2
		case a == "--no-extensions":
		case strings.HasPrefix(a, "-"):
			fmt.Fprintf(os.Stderr, "error: unknown option '%s'\n", a)
			return 1
		default:
			lopts.Target = a
		}
	}

	commits, err := vcs.LoadLog(ctx, lopts)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	isTTY := term.IsTerminal(int(os.Stdin.Fd())) && term.IsTerminal(int(os.Stdout.Fd()))
	if static || !isTTY || lopts.Oneline || lopts.Color != "auto" {
		useColor := shouldUseColor(lopts.Color)
		fmt.Fprint(os.Stdout, vcs.FormatLog(commits, lopts, useColor))
		return 0
	}
	opts := defaultOptions(cwd)
	if r, rerr := git.FindRepoRoot(ctx, cwd); rerr == nil {
		opts.RepoDir = r
	}
	opts.Experimental = experimental
	opts.Theme = lopts.ThemeID
	if err := tui.RunLogWithLoader(ctx, commits, opts, func(rctx context.Context) ([]vcs.CommitEntry, error) {
		return vcs.LoadLog(rctx, lopts)
	}); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return 0
}

func runOpen(ctx context.Context, args []string) int {
	if hasFlag(args, "-h") || hasFlag(args, "--help") {
		printOpenHelp(os.Stdout)
		return 0
	}
	cwd, _ := os.Getwd()
	opts := defaultOptions(cwd)
	target := "."
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--sidebar":
			opts.ShowSidebar = true
		case a == "--no-sidebar":
			opts.ShowSidebar = false
		case a == "--commits":
			opts.CommitsMode = true
		case a == "--no-commits":
			opts.CommitsMode = false
		case a == "--wrap":
			opts.Wrap = true
		case a == "--no-wrap":
			opts.Wrap = false
		case a == "--line-numbers":
			opts.LineNumbers = true
		case a == "--no-line-numbers":
			opts.LineNumbers = false
		case a == "--theme" && i+1 < len(args):
			i++
			opts.Theme = args[i]
		case strings.HasPrefix(a, "-x") || a == "--tab-width" || strings.HasPrefix(a, "--tab-width="):
			if err := parseLayoutNumber(&opts, args, &i); err != nil {
				fmt.Fprintln(os.Stderr, err)
				return 2
			}
		case !strings.HasPrefix(a, "-"):
			target = a
		}
	}
	if err := tui.RunOpen(ctx, target, opts); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return 0
}

func runGH(ctx context.Context, args []string, experimental bool) int {
	if len(args) == 0 || hasFlag(args, "-h") || hasFlag(args, "--help") {
		printGHHelp(os.Stdout)
		return 0
	}
	sub := args[0]
	rest := args[1:]
	repo := flagVal(rest, "--repo")
	web := hasFlag(rest, "--web")
	noOpen := hasFlag(rest, "--no-open")
	var reviewFlags []string
	target := ""
	for i := 0; i < len(rest); i++ {
		a := rest[i]
		if a == "--" {
			if i+1 < len(rest) && target == "" {
				target = rest[i+1]
			}
			break
		}
		if a == "--repo" && i+1 < len(rest) {
			i++
			continue
		}
		if strings.HasPrefix(a, "--repo=") || a == "--web" || a == "--no-open" {
			continue
		}
		if strings.HasPrefix(a, "-") {
			reviewFlags = append(reviewFlags, a)
			switch a {
			case "--mode", "--theme", "--cursor-line", "-x", "--tab-width", "--scroll-off", "--wheel-scroll-lines", "--file-gap", "--hunk-gap":
				if i+1 < len(rest) {
					i++
					reviewFlags = append(reviewFlags, rest[i])
				}
			}
			continue
		}
		if target == "" {
			target = a
		}
	}
	cwd, _ := os.Getwd()
	cfgDir := cwd
	if r, rerr := git.FindRepoRoot(ctx, cwd); rerr == nil {
		cfgDir = r
	}
	opts := defaultOptions(cfgDir)
	if err := applyReviewFlags(&opts, reviewFlags); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	var patch []byte
	var label string
	var err error
	switch sub {
	case "pr":
		patch, label, err = gh.FetchPRPatch(ctx, target, repo, cwd)
	case "commit":
		patch, label, err = gh.FetchCommitPatch(ctx, target, repo, cwd)
	case "compare":
		patch, label, err = gh.FetchComparePatch(ctx, target, repo, cwd)
	default:
		fmt.Fprintf(os.Stderr, "Unknown gh subcommand: %s\n", sub)
		return 2
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	opts.Source = changeset.SourcePatch
	opts.RawPatch = patch
	opts.Label = label
	opts.Experimental = experimental
	opts.Web = web
	opts.NoOpen = noOpen
	if opts.Web {
		if err := tui.RunWeb(ctx, opts); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		return 0
	}
	if err := tui.New(opts).Run(ctx); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return 0
}

func runStash(ctx context.Context, args []string, experimental bool) int {
	if len(args) == 0 || hasFlag(args, "-h") || hasFlag(args, "--help") {
		printStashHelp(os.Stdout)
		return 0
	}
	if args[0] != "show" {
		fmt.Fprintf(os.Stderr, "Unknown stash subcommand: %s\n", args[0])
		return 2
	}
	cwd, _ := os.Getwd()
	root, err := git.FindRepoRoot(ctx, cwd)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	ref := "stash@{0}"
	if len(args) > 1 {
		if strings.HasPrefix(args[1], "-") {
			fmt.Fprintf(os.Stderr, "error: invalid stash ref %q\n", args[1])
			return 1
		}
		ref = args[1]
	}
	opts := defaultOptions(root)
	opts.Source = changeset.SourceStash
	opts.Target = ref
	opts.RepoDir = root
	opts.Label = ref
	opts.Experimental = experimental
	if err := tui.New(opts).Run(ctx); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return 0
}

func runResume(ctx context.Context, args []string) int {
	_ = ctx
	if len(args) == 0 || hasFlag(args, "-h") || hasFlag(args, "--help") {
		fmt.Fprintln(os.Stdout, "Usage: resume [options] <session-id>\n\nreopen the review a terminal saved for one session")
		return 0
	}
	rec, err := config.LoadResume(args[0])
	if err != nil {
		fmt.Fprintf(os.Stderr, "No saved review session found for %q.\n", args[0])
		return 1
	}
	cmdName := strings.TrimSpace(rec.Command)
	if cmdName != "diff" && cmdName != "show" {
		fmt.Fprintf(os.Stderr, "Invalid saved review command %q for session %q.\n", rec.Command, args[0])
		return 1
	}
	if rec.RepoDir != "" {
		origWD, _ := os.Getwd()
		if err := os.Chdir(rec.RepoDir); err != nil {
			fmt.Fprintf(os.Stderr, "gdiff: cannot open saved repository %q: %v\n", rec.RepoDir, err)
			return 1
		}
		if origWD != "" {
			defer func() { _ = os.Chdir(origWD) }()
		}
	}
	return run(append([]string{cmdName}, rec.Args...))
}

func runPager(ctx context.Context, args []string, experimental bool) int {
	if hasFlag(args, "-h") || hasFlag(args, "--help") {
		printPagerHelp(os.Stdout)
		return 0
	}
	cwd, _ := os.Getwd()
	opts := defaultOptions(cwd)
	opts.Source = changeset.SourcePatch
	opts.Label = "pager"
	opts.Pager = true
	opts.Experimental = experimental
	if err := applyReviewFlags(&opts, args); err != nil {
		fmt.Fprintf(os.Stderr, "%v\n", err)
		return 1
	}
	if pager.ShouldPassthrough(os.Stdout) {
		data, err := io.ReadAll(os.Stdin)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		if !pager.LooksLikePatch(data) && !pager.IsCapturedPagerHost() {
			data = pager.StripANSI(data)
		}
		if _, err := os.Stdout.Write(data); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		return 0
	}
	data, err := io.ReadAll(os.Stdin)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	if !pager.LooksLikePatch(data) {
		if err := pager.CopyAll(strings.NewReader(string(data)), os.Stdout); err != nil {
			return 1
		}
		return 0
	}
	if bytes.IndexByte(data, 0x1b) >= 0 {
		data = pager.StripANSI(data)
	}
	opts.RawPatch = data
	if err := tui.New(opts).Run(ctx); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return 0
}

func runDifftool(ctx context.Context, args []string, experimental bool) int {
	if hasFlag(args, "-h") || hasFlag(args, "--help") {
		fmt.Fprintln(os.Stdout, "Usage: difftool [options] <left> <right> [path]\n\nreview Git difftool file pairs")
		return 0
	}
	flagArgs, pos := splitDifftoolArgs(args)
	if len(pos) < 2 {
		fmt.Fprintln(os.Stderr, "Usage: gdiff difftool <left> <right> [path]")
		return 2
	}
	cwd, _ := os.Getwd()
	opts := defaultOptions(cwd)
	if err := applyReviewFlags(&opts, flagArgs); err != nil {
		fmt.Fprintf(os.Stderr, "%v\n", err)
		return 1
	}
	opts.Source = changeset.SourceFiles
	opts.From = pos[0]
	opts.To = pos[1]
	if len(pos) >= 3 {
		opts.Label = pos[2]
	} else {
		opts.Label = pos[0] + " ↔ " + pos[1]
	}
	opts.Experimental = experimental
	if err := tui.New(opts).Run(ctx); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return 0
}

func runReviewPack(ctx context.Context, args []string) int {
	if hasFlag(args, "-h") || hasFlag(args, "--help") {
		fmt.Fprintln(os.Stdout, "Usage: gdiff review-pack [ref] [--json] [--record] [--coverage <path> | --no-coverage] [-- <pathspec...>]\n\nPrint a commit metadata + diff + rebase handoff bundle ready for a coding agent.")
		return 0
	}
	var asJSON, record, noCov bool
	var ref, covPath string
	var pathspecs []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			pathspecs = args[i+1:]
			break
		}
		switch {
		case a == "--json":
			asJSON = true
		case a == "--record":
			record = true
		case a == "--no-coverage":
			noCov = true
		case a == "--coverage" || strings.HasPrefix(a, "--coverage="):
			v, err := optionValue(args, &i)
			if err != nil || v == "" || strings.HasPrefix(v, "--") {
				fmt.Fprintln(os.Stderr, "--coverage requires a path")
				return 2
			}
			covPath = v
		case strings.HasPrefix(a, "-") || ref != "":
			fmt.Fprintf(os.Stderr, "unexpected review-pack argument %q\n", a)
			return 2
		default:
			ref = a
		}
	}
	explicitCoverage := covPath != ""
	cwd, _ := os.Getwd()
	root, err := git.FindRepoRoot(ctx, cwd)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	pathspecs = rebasePathspecsToRoot(cwd, root, pathspecs)
	var prof *coverage.Profile
	if !noCov {
		if covPath == "" {
			if p, ok := coverage.AutoDiscover(root); ok {
				covPath = p
			}
		}
		if covPath != "" {
			if p, err := coverage.LoadFile(covPath, root); err == nil {
				prof = p
			} else if explicitCoverage {
				fmt.Fprintln(os.Stderr, err)
				return 1
			}
		}
	}
	pack, meta, err := git.BuildAgentReviewPack(ctx, root, ref, nil, pathspecs, prof)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	var recordedRound *reviewlog.Round
	if record {
		st, err := reviewlog.Open(ctx, root)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		branch := reviewlog.CurrentBranch(ctx, root)
		r := st.RecordSent(meta.Hash, meta.Short, meta.Subject, meta.Body, branch, nil, 0)
		if err := st.Save(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		recordedRound = &r
	}
	if asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		payload := map[string]any{
			"commit":        meta,
			"rebaseCommand": meta.RebaseCommand(),
			"markdown":      pack,
		}
		if recordedRound != nil {
			payload["round"] = recordedRound
		}
		_ = enc.Encode(payload)
		return 0
	}
	fmt.Fprint(os.Stdout, pack)
	return 0
}

func runReviews(ctx context.Context, args []string) int {
	if hasFlag(args, "-h") || hasFlag(args, "--help") {
		fmt.Fprint(os.Stdout, `Usage:
  gdiff reviews [--json]            list commit review rounds and branch totals
  gdiff reviews approve [commit]    mark a commit approved
`)
		return 0
	}
	if len(args) > 0 && !(len(args) == 1 && args[0] == "--json") && !(len(args) <= 2 && args[0] == "approve") {
		fmt.Fprintln(os.Stderr, "expected reviews [--json] or reviews approve [commit]")
		return 2
	}
	cwd, _ := os.Getwd()
	root, err := git.FindRepoRoot(ctx, cwd)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	st, err := reviewlog.Open(ctx, root)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	if len(args) >= 1 && args[0] == "approve" {
		ref := "HEAD"
		if len(args) >= 2 {
			ref = args[1]
		}
		if strings.HasPrefix(strings.TrimSpace(ref), "-") {
			fmt.Fprintf(os.Stderr, "error: invalid commit ref %q\n", ref)
			return 1
		}
		meta, err := git.LoadCommitMeta(ctx, root, ref)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		branch := reviewlog.CurrentBranch(ctx, root)
		st.Approve(meta.Hash, meta.Short, meta.Subject, meta.Body, branch)
		if err := st.Save(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		fmt.Printf("Approved %s (%s)\n", meta.Short, st.FormatBadge(meta.Subject, meta.Body, meta.Hash))
		return 0
	}
	entries := st.SortedEntries()
	if hasFlag(args, "--json") {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(map[string]any{
			"branchTotals": st.BranchTotals,
			"entries":      entries,
		})
		return 0
	}
	if len(st.BranchTotals) > 0 {
		branches := make([]string, 0, len(st.BranchTotals))
		for br := range st.BranchTotals {
			branches = append(branches, br)
		}
		sort.Strings(branches)
		fmt.Println("Branch totals:")
		for _, br := range branches {
			fmt.Printf("  %-24s %d round(s)\n", br, st.BranchTotals[br])
		}
		fmt.Println()
	}
	if len(entries) == 0 {
		fmt.Println("No review rounds recorded yet. Press Y in `gdiff show` or run `gdiff review-pack --record`.")
		return 0
	}
	fmt.Println("Commits:")
	for _, e := range entries {
		badge := st.FormatBadge(e.Subject, "", "")
		if n := len(e.Commits); n > 0 {
			sent := countSent(e)
			if sent == 0 && e.Approved {
				badge = "rev ✓"
			} else {
				badge = fmt.Sprintf("rev×%d", sent)
				if e.Approved {
					badge += " ✓"
				}
			}
		}
		br := e.Branch
		if br == "" {
			br = "-"
		}
		fmt.Printf("  %-10s  %-16s  %s\n", badge, br, e.Subject)
	}
	return 0
}

func runStructural(ctx context.Context, args []string) int {
	if hasFlag(args, "-h") || hasFlag(args, "--help") {
		fmt.Fprint(os.Stdout, `Usage:
  gdiff structural [ref] [--ignore-comments] [--json] [-- <pathspec...>]
  gdiff structural --difft [--ignore-comments] <old> <new>

Analyze AST symbol changes (Go) and moved code blocks (all languages).
With --ignore-comments, suppresses comment-only changes and moved comment blocks.
With --difft, runs difftastic (difft) side-by-side when installed.
`)
		return 0
	}
	for _, arg := range args {
		if arg == "--" {
			break
		}
		if strings.HasPrefix(arg, "-") && arg != "--ignore-comments" && arg != "--json" && arg != "--difft" {
			fmt.Fprintln(os.Stderr, "unknown structural option", arg)
			return 2
		}
	}
	ignoreComments := hasFlag(args, "--ignore-comments")
	if hasFlag(args, "--difft") {
		var files []string
		for _, a := range args {
			if a != "--difft" && !strings.HasPrefix(a, "-") {
				files = append(files, a)
			}
		}
		if len(files) != 2 {
			fmt.Fprintln(os.Stderr, "Usage: gdiff structural --difft [--ignore-comments] <old> <new>")
			return 2
		}
		width := 120
		if w, _, err := term.GetSize(int(os.Stdout.Fd())); err == nil && w > 60 {
			width = w
		}
		out, err := diff.RunDifftWithOptions(ctx, files[0], files[1], width, term.IsTerminal(int(os.Stdout.Fd())), diff.DifftOptions{
			IgnoreComments: ignoreComments,
		})
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		fmt.Fprint(os.Stdout, out)
		return 0
	}
	asJSON := hasFlag(args, "--json")
	ref := ""
	var pathspecs []string
	inPaths := false
	for _, a := range args {
		if a == "--" {
			inPaths = true
			continue
		}
		if inPaths {
			pathspecs = append(pathspecs, a)
			continue
		}
		if !strings.HasPrefix(a, "-") {
			ref = a
		}
	}
	cwd, _ := os.Getwd()
	root, err := git.FindRepoRoot(ctx, cwd)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	pathspecs = rebasePathspecsToRoot(cwd, root, pathspecs)
	rep, err := git.AnalyzeStructuralWithOptions(ctx, root, ref, pathspecs, ignoreComments)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	if asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(rep)
		return 0
	}
	md := diff.FormatStructuralSummary(rep)
	if md == "" {
		fmt.Println("No AST symbol changes or moved blocks detected.")
		return 0
	}
	fmt.Fprint(os.Stdout, md)
	return 0
}

func runSend(ctx context.Context, args []string) int {
	if hasFlag(args, "-h") || hasFlag(args, "--help") {
		fmt.Fprint(os.Stdout, `Usage:
  gdiff send --list [--repo <dir>] [--json]
  gdiff send --to <omarchy|claude|agy|codex|pi> [--session <id>] [--commit <ref>] [--pointer <file:line>] [message...]

List local Omarchy/Claude/AGY/Codex/Pi sessions or send a commit review pack,
code pointer, or message to a selected session.
The full --session ID from --list is required for every provider except Omarchy.
`)
		return 0
	}
	cwd, _ := os.Getwd()
	repo := cwd
	if r := flagVal(args, "--repo"); r != "" {
		repo = r
	}
	if hasFlag(args, "--list") {
		list := agents.Discover(ctx, repo)
		if hasFlag(args, "--json") {
			enc := json.NewEncoder(os.Stdout)
			enc.SetIndent("", "  ")
			_ = enc.Encode(list)
			return 0
		}
		if len(list) == 0 {
			fmt.Println("No agent sessions found.")
			return 0
		}
		for _, s := range list {
			mark := " "
			if s.SameRepo && s.Provider != agents.ProviderOmarchy {
				mark = "*"
			}
			fmt.Printf("%s %-8s  %-10s  %s\n", mark, s.Provider, s.ID, s.Title)
		}
		return 0
	}

	to := flagVal(args, "--to")
	if to == "" {
		to = string(agents.ProviderOmarchy)
	}
	sessID := flagVal(args, "--session")
	commitRef := flagVal(args, "--commit")
	pointer := flagVal(args, "--pointer")
	var msgWords []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch a {
		case "--repo", "--to", "--session", "--commit", "--pointer":
			i++
		case "--json", "--list":
		default:
			if !strings.HasPrefix(a, "-") {
				msgWords = append(msgWords, a)
			}
		}
	}
	extra := strings.TrimSpace(strings.Join(msgWords, " "))

	var parts []string
	if commitRef != "" {
		if strings.HasPrefix(strings.TrimSpace(commitRef), "-") {
			fmt.Fprintf(os.Stderr, "error: invalid commit ref %q\n", commitRef)
			return 1
		}
		root, err := git.FindRepoRoot(ctx, repo)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		var prof *coverage.Profile
		if p, ok := coverage.AutoDiscover(root); ok {
			prof, _ = coverage.LoadFile(p, root)
		}
		pack, _, err := git.BuildAgentReviewPack(ctx, root, commitRef, nil, nil, prof)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		parts = append(parts, pack)
	}
	if pointer != "" {
		parts = append(parts, fmt.Sprintf("`%s`", pointer))
	}
	if extra != "" {
		parts = append(parts, extra)
	}
	payload := strings.TrimSpace(strings.Join(parts, "\n\n"))
	if payload == "" {
		fmt.Fprintln(os.Stderr, "gdiff send requires --commit, --pointer, or a message (or pass --list).")
		return 2
	}

	target := agents.Session{Provider: agents.Provider(to), ID: sessID, CWD: repo}
	msg, err := agents.Send(ctx, target, payload)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	fmt.Println(msg)
	return 0
}

func countSent(e *reviewlog.Entry) int {
	n := 0
	for _, r := range e.Rounds {
		if r.Action == "sent" {
			n++
		}
	}
	return n
}

func runReview(ctx context.Context, cmd string, args []string, experimental bool) int {
	if hasFlag(args, "-h") || hasFlag(args, "--help") {
		switch cmd {
		case "show":
			printShowHelp(os.Stdout)
		case "patch":
			printPatchHelp(os.Stdout)
		default:
			printDiffHelp(os.Stdout)
		}
		return 0
	}

	cwd, _ := os.Getwd()
	cfgDir := cwd
	if r, rerr := git.FindRepoRoot(ctx, cwd); rerr == nil {
		cfgDir = r
	}
	opts := defaultOptions(cfgDir)
	opts.Experimental = experimental

	var flagPart, pathspecs []string
	for i, a := range args {
		if a == "--" {
			flagPart = args[:i]
			pathspecs = args[i+1:]
			break
		}
	}
	if flagPart == nil {
		flagPart = args
	}

	var pos []string
	filesMode := false
	explicitCommitsFlag := false
	for i := 0; i < len(flagPart); i++ {
		a := flagPart[i]
		switch {
		case a == "--commits":
			opts.CommitsMode = true
			explicitCommitsFlag = true
		case a == "--no-commits":
			opts.CommitsMode = false
			explicitCommitsFlag = true
		case a == "--staged" || a == "--cached":
			opts.Staged = true
		case a == "--exclude-untracked":
			opts.ExcludeUntracked = true
		case a == "--no-exclude-untracked":
			opts.ExcludeUntracked = false
		case a == "--web":
			opts.Web = true
		case a == "--no-open":
			opts.NoOpen = true
		case a == "--pager":
			opts.Pager = true
		case a == "--experimental":
			opts.Experimental = true
		case a == "--sidebar":
			opts.ShowSidebar = true
		case a == "--no-sidebar":
			opts.ShowSidebar = false
		case a == "--wrap":
			opts.Wrap = true
		case a == "--no-wrap":
			opts.Wrap = false
		case a == "--line-numbers":
			opts.LineNumbers = true
		case a == "--no-line-numbers":
			opts.LineNumbers = false
		case a == "--hunk-headers":
			opts.HunkHeaders = true
		case a == "--no-hunk-headers":
			opts.HunkHeaders = false
		case a == "--agent-notes":
			opts.AgentNotes = true
			opts.NoAgentNotes = false
		case a == "--no-agent-notes":
			opts.AgentNotes = false
			opts.NoAgentNotes = true
		case a == "--transparent-bg":
			opts.TransparentBG = true
		case a == "--no-transparent-bg":
			opts.TransparentBG = false
		case a == "--hide-mermaid":
			opts.HideMermaid = true
		case a == "--no-hide-mermaid":
			opts.HideMermaid = false
		case a == "--hide-go-imports":
			opts.HideGoImports = true
		case a == "--no-hide-go-imports":
			opts.HideGoImports = false
		case a == "--collapse-generated":
			opts.CollapseGenerated = true
		case a == "--no-collapse-generated":
			opts.CollapseGenerated = false
		case a == "--structural":
			opts.Structural = true
		case a == "--no-structural":
			opts.Structural = false
		case a == "--ignore-comments":
			opts.IgnoreComments = true
		case a == "--no-ignore-comments":
			opts.IgnoreComments = false
		case a == "--render-markdown":
			opts.RenderMarkdown = true
		case a == "--no-render-markdown":
			opts.RenderMarkdown = false
		case a == "--italic-comments":
			opts.ItalicComments = true
			opts.NoItalicComments = false
		case a == "--no-italic-comments":
			opts.ItalicComments = false
			opts.NoItalicComments = true
		case a == "--ignore-whitespace" || a == "--ignore-all-space":
			opts.IgnoreWhitespace = true
			opts.IgnoreMode = changeset.IgnoreWhitespace
		case a == "--no-ignore-whitespace":
			opts.IgnoreWhitespace = false
			opts.IgnoreMode = changeset.IgnoreNone
		case a == "--benchmark":
			opts.Benchmark = true
		case a == "--files":
			filesMode = true
		case a == "--agent-context" && i+1 < len(flagPart):
			i++
			opts.AgentContextPath = flagPart[i]
		case strings.HasPrefix(a, "--agent-context="):
			opts.AgentContextPath = strings.TrimPrefix(a, "--agent-context=")
		case a == "--coverage" && i+1 < len(flagPart):
			i++
			opts.CoveragePath = flagPart[i]
			opts.NoCoverage = false
		case strings.HasPrefix(a, "--coverage="):
			opts.CoveragePath = strings.TrimPrefix(a, "--coverage=")
			opts.NoCoverage = false
		case a == "--no-coverage":
			opts.NoCoverage = true
		case a == "--vcs" && i+1 < len(flagPart):
			i++
			opts.VCS = flagPart[i]
		case strings.HasPrefix(a, "--vcs="):
			opts.VCS = strings.TrimPrefix(a, "--vcs=")
		case isLayoutFlag(a):
			if err := parseLayoutFlag(&opts, flagPart, &i); err != nil {
				fmt.Fprintln(os.Stderr, err)
				return 2
			}
		case a == "--extension" || a == "--disable-extension" || a == "--enable-extension":
			fmt.Fprintf(os.Stderr, "%s is unavailable for review commands\n", a)
			return 2
		case a == "--no-extensions":
		case strings.HasPrefix(a, "-") && a != "-":
			fmt.Fprintf(os.Stderr, "error: unknown option '%s'\n", a)
			return 1
		default:
			pos = append(pos, a)
		}
	}
	if cmd == "shorthand" {
		cmd = "diff"
		if len(pos) == 1 && isHexCommitArg(pos[0]) && !filesMode && !opts.Staged {
			cmd = "show"
		}
	}
	if filesMode && cmd != "diff" {
		fmt.Fprintln(os.Stderr, "--files requires diff")
		return 2
	}
	if cmd == "patch" && len(pos) > 1 {
		fmt.Fprintln(os.Stderr, "patch takes at most one file")
		return 2
	}
	if opts.Staged && (cmd == "show" || cmd == "patch" || filesMode) {
		fmt.Fprintln(os.Stderr, "--staged requires a repository diff")
		return 2
	}
	if opts.VCS != "" && opts.VCS != "git" && opts.VCS != "auto" && !filesMode && cmd != "patch" {
		fmt.Fprintln(os.Stderr, "diff and show require the Git provider")
		return 2
	}
	opts.Pathspecs = pathspecs
	if !explicitCommitsFlag && (filesMode || cmd == "patch" || opts.Staged || len(pos) > 0) {
		opts.CommitsMode = false
	}

	if filesMode {
		if len(pos) != 2 {
			fmt.Fprintln(os.Stderr, "--files requires exactly two paths: --files <left> <right>")
			return 2
		}
		opts.Source = changeset.SourceFiles
		opts.From = pos[0]
		opts.To = pos[1]
		opts.RepoDir = cwd
		opts.Label = filepath.Base(pos[0]) + " ↔ " + filepath.Base(pos[1])
	} else {
		switch cmd {
		case "patch":
			opts.Source = changeset.SourcePatch
			var data []byte
			var err error
			if len(pos) == 0 || pos[0] == "-" {
				data, err = io.ReadAll(os.Stdin)
				opts.Label = "stdin"
			} else {
				data, err = os.ReadFile(pos[0])
				opts.Label = pos[0]
			}
			if err != nil {
				fmt.Fprintf(os.Stderr, "gdiff: %v\n", err)
				return 1
			}
			if bytes.IndexByte(data, 0x1b) >= 0 && pager.LooksLikePatch(data) {
				data = pager.StripANSI(data)
			}
			opts.RawPatch = data
			opts.RepoDir = cwd
		case "show":
			root, err := git.FindRepoRoot(ctx, cwd)
			if err != nil {
				fmt.Fprintln(os.Stderr, "gdiff: `gdiff show` must be run inside a Git repository.")
				return 1
			}
			opts.RepoDir = root
			opts.Pathspecs = rebasePathspecsToRoot(cwd, root, opts.Pathspecs)
			opts.Source = changeset.SourceShow
			if len(pos) > 1 {
				fmt.Fprintln(os.Stderr, "gdiff: `gdiff show` takes at most one revision; pass file filters after `--`.")
				return 2
			}
			if len(pos) > 0 {
				opts.Target = pos[0]
				opts.Label = "show " + pos[0]
			} else {
				opts.Target = "HEAD"
				opts.Label = "show HEAD"
			}
		default:
			root, err := git.FindRepoRoot(ctx, cwd)
			if err != nil {
				fmt.Fprintln(os.Stderr, "gdiff: `gdiff diff` must be run inside a Git repository.\nTry `gdiff diff --files <before-file> <after-file>` to compare two files directly.")
				return 1
			}
			opts.RepoDir = root
			opts.Pathspecs = rebasePathspecsToRoot(cwd, root, opts.Pathspecs)
			switch {
			case opts.Staged:
				if len(pos) > 1 {
					fmt.Fprintln(os.Stderr, "gdiff: `gdiff diff --staged` takes at most one revision; pass file filters after `--`.")
					return 2
				}
				opts.Source = changeset.SourceStaged
				if len(pos) == 1 {
					opts.Target = pos[0]
					opts.Label = "staged vs " + pos[0]
				} else {
					opts.Label = "staged"
				}
			case len(pos) == 0:
				opts.Source = changeset.SourceWorkingTree
				opts.Label = "working tree"
			case len(pos) == 1:
				if left, right, threeDot, ok := splitGitRangeSpec(pos[0]); ok {
					if threeDot {
						base, err := git.ResolveMergeBase(ctx, root, left, right)
						if err != nil {
							fmt.Fprintln(os.Stderr, err)
							return 1
						}
						opts.Source = changeset.SourceRange
						opts.From = base
						opts.To = right
						opts.Label = pos[0]
					} else {
						opts.Source = changeset.SourceRange
						opts.From = left
						opts.To = right
						opts.Label = pos[0]
					}
				} else {
					opts.Source = changeset.SourceRef
					opts.Target = pos[0]
					opts.Label = pos[0]
				}
			case len(pos) == 2:
				opts.Source = changeset.SourceRange
				opts.From = pos[0]
				opts.To = pos[1]
				opts.Label = pos[0] + " → " + pos[1]
			default:
				fmt.Fprintln(os.Stderr, "gdiff: `gdiff diff` takes at most two revisions; pass file filters after `--`.")
				return 2
			}
		}
	}

	if sid := strings.TrimSpace(os.Getenv("GDIFF_SESSION_ID")); config.IsValidSessionID(sid) && opts.Source != changeset.SourcePatch {
		savedArgs := append([]string(nil), args...)
		if opts.Experimental && !hasFlag(savedArgs, "--experimental") {
			savedArgs = append([]string{"--experimental"}, savedArgs...)
		}
		_ = config.SaveResume(config.ResumeRecord{
			SessionID: sid,
			RepoDir:   cwd,
			Command:   cmd,
			Args:      savedArgs,
		})
	}

	if opts.Benchmark {
		res, err := tui.RunBenchmark(ctx, opts)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		fmt.Printf("files=%d added=+%d deleted=-%d index=%s first_load=%s render=%s alloc=%.2fMiB\n",
			res.Files, res.Added, res.Deleted, res.IndexTime, res.FirstLoadTime, res.RenderTime,
			float64(res.AllocBytes)/(1024*1024))
		return 0
	}

	if opts.Web {
		if err := tui.RunWeb(ctx, opts); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		return 0
	}

	// In non-TTY contexts, validate inputs and emit a clean static review (no ANSI, no truncation).
	if !term.IsTerminal(int(os.Stdout.Fd())) {
		cfg := config.Load(opts.RepoDir)
		for _, notice := range cfg.Notices {
			fmt.Fprintf(os.Stderr, "gdiff: warning: %s\n", notice)
		}
		if opts.Source == changeset.SourcePatch && len(strings.TrimSpace(string(opts.RawPatch))) > 0 {
			entries, err := git.LoadIndex(ctx, opts)
			if err != nil {
				fmt.Fprintln(os.Stderr, err)
				return 1
			}
			if len(entries) == 0 {
				label := opts.Label
				if label == "stdin" {
					label = "stdin patch"
				}
				fmt.Fprintf(os.Stderr, "No recognizable file changes in patch input (%s); check the command producing the patch.\n", label)
				return 1
			}
			if err := printStaticReview(os.Stdout, ctx, opts, entries); err != nil {
				fmt.Fprintln(os.Stderr, err)
				return 1
			}
			return 0
		}
		entries, err := git.LoadIndex(ctx, opts)
		if err != nil {
			if opts.Source == changeset.SourceShow && strings.Contains(err.Error(), "unknown revision") {
				fmt.Fprintf(os.Stderr, "gdiff: `gdiff show %s` could not resolve Git ref `%s`.\nCheck the ref name and try again.\n", opts.Target, opts.Target)
				return 1
			}
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		if err := printStaticReview(os.Stdout, ctx, opts, entries); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		return 0
	}

	if err := tui.New(opts).Run(ctx); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return 0
}

func defaultOptions(repoDir string) changeset.Options {
	cfg := config.Load(repoDir)
	opts := changeset.Options{
		Source:            changeset.SourceWorkingTree,
		Mode:              parseMode(cfg.Mode),
		CursorLine:        "row",
		ShowSidebar:       true,
		LineNumbers:       true,
		HunkHeaders:       true,
		AgentNotes:        true,
		ItalicComments:    true,
		CollapseGenerated: true,
		TabWidth:          4,
		FileGap:           1,
		ScrollOff:         3,
		Theme:             cfg.Theme,
		RepoDir:           repoDir,
	}
	if opts.Theme == "" {
		opts.Theme = theme.DefaultThemeID
	}
	if cfg.CursorLine != "" {
		opts.CursorLine = cfg.CursorLine
	}
	if cfg.LineNumbers != nil {
		opts.LineNumbers = *cfg.LineNumbers
	}
	if cfg.WrapLines != nil {
		opts.Wrap = *cfg.WrapLines
	}
	if cfg.HunkHeaders != nil {
		opts.HunkHeaders = *cfg.HunkHeaders
	}
	if cfg.ShowSidebar != nil {
		opts.ShowSidebar = *cfg.ShowSidebar
	}
	if cfg.CommitsMode != nil {
		opts.CommitsMode = *cfg.CommitsMode
	}
	if cfg.AgentNotes != nil {
		opts.AgentNotes = *cfg.AgentNotes
		opts.NoAgentNotes = !*cfg.AgentNotes
	}
	if cfg.HideMermaid != nil {
		opts.HideMermaid = *cfg.HideMermaid
	}
	if cfg.HideGoImports != nil {
		opts.HideGoImports = *cfg.HideGoImports
	}
	if cfg.CollapseGenerated != nil {
		opts.CollapseGenerated = *cfg.CollapseGenerated
	}
	if cfg.RenderMarkdown != nil {
		opts.RenderMarkdown = *cfg.RenderMarkdown
	}
	if cfg.IgnoreWhitespace != nil {
		opts.IgnoreWhitespace = *cfg.IgnoreWhitespace
	}
	if cfg.IgnoreMode != "" {
		opts.IgnoreMode = changeset.ParseIgnoreMode(cfg.IgnoreMode)
	}
	if cfg.ShowWhitespaces != nil {
		opts.ShowWhitespaces = *cfg.ShowWhitespaces
	}
	if cfg.ItalicComments != nil {
		opts.ItalicComments = *cfg.ItalicComments
		opts.NoItalicComments = !*cfg.ItalicComments
	}
	if cfg.Structural != nil {
		opts.Structural = *cfg.Structural
	}
	if cfg.IgnoreComments != nil {
		opts.IgnoreComments = *cfg.IgnoreComments
	}
	if cfg.Breadcrumbs != "" {
		opts.Breadcrumbs = cfg.Breadcrumbs
	}
	if cfg.TransparentBG != nil {
		opts.TransparentBG = *cfg.TransparentBG
	}
	if cfg.TransparentSidebar != nil {
		opts.TransparentSidebar = *cfg.TransparentSidebar
	}
	if cfg.TransparentCode != nil {
		opts.TransparentCode = *cfg.TransparentCode
	}
	if cfg.ExcludeUntracked != nil {
		opts.ExcludeUntracked = *cfg.ExcludeUntracked
	}
	if cfg.TabWidth != nil && *cfg.TabWidth >= 1 && *cfg.TabWidth <= 16 {
		opts.TabWidth = *cfg.TabWidth
	}
	if cfg.FileGap != nil && *cfg.FileGap >= 0 && *cfg.FileGap <= 8 {
		opts.FileGap = *cfg.FileGap
	}
	if cfg.HunkGap != nil && *cfg.HunkGap >= 0 && *cfg.HunkGap <= 8 {
		opts.HunkGap = *cfg.HunkGap
	}
	if cfg.ScrollOff != nil && *cfg.ScrollOff >= 0 && *cfg.ScrollOff <= 40 {
		opts.ScrollOff = *cfg.ScrollOff
	}
	if w := cfg.WheelScrollLinesInt(); w > 0 {
		opts.WheelScrollLines = w
	}
	if cfg.MenuWheelDebounceMs != nil {
		v := cfg.EffectiveMenuWheelDebounceMs()
		opts.MenuWheelDebounceMs = &v
	}
	if cfg.AutoSplitMinWidth != nil && *cfg.AutoSplitMinWidth >= 40 && *cfg.AutoSplitMinWidth <= 400 {
		opts.AutoSplitMinWidth = *cfg.AutoSplitMinWidth
	}
	if cfg.VCS.Provider != "" {
		opts.VCS = cfg.VCS.Provider
	}

	// Overlay persisted UI preferences (toggled interactively in previous runs).
	// Explicit CLI flags parsed afterward still take precedence for this invocation.
	prefs := config.LoadPreferences()
	if prefs.Mode != "" {
		opts.Mode = parseMode(prefs.Mode)
	}
	if prefs.Theme != "" {
		opts.Theme = prefs.Theme
	}
	if prefs.CursorLine != "" {
		opts.CursorLine = prefs.CursorLine
	}
	if prefs.LineNumbers != nil {
		opts.LineNumbers = *prefs.LineNumbers
	}
	if prefs.Wrap != nil {
		opts.Wrap = *prefs.Wrap
	}
	if prefs.HunkHeaders != nil {
		opts.HunkHeaders = *prefs.HunkHeaders
	}
	if prefs.ShowSidebar != nil {
		opts.ShowSidebar = *prefs.ShowSidebar
	}
	if prefs.CommitsMode != nil {
		opts.CommitsMode = *prefs.CommitsMode
	}
	if prefs.AgentNotes != nil {
		opts.AgentNotes = *prefs.AgentNotes
		opts.NoAgentNotes = !*prefs.AgentNotes
	}
	if prefs.TransparentBG != nil {
		opts.TransparentBG = *prefs.TransparentBG
	}
	if prefs.TransparentSidebar != nil {
		opts.TransparentSidebar = *prefs.TransparentSidebar
	}
	if prefs.TransparentCode != nil {
		opts.TransparentCode = *prefs.TransparentCode
	}
	if prefs.HideMermaid != nil {
		opts.HideMermaid = *prefs.HideMermaid
	}
	if prefs.HideGoImports != nil {
		opts.HideGoImports = *prefs.HideGoImports
	}
	if prefs.CollapseGenerated != nil {
		opts.CollapseGenerated = *prefs.CollapseGenerated
	}
	if prefs.RenderMarkdown != nil {
		opts.RenderMarkdown = *prefs.RenderMarkdown
	}
	if prefs.IgnoreWhitespace != nil {
		opts.IgnoreWhitespace = *prefs.IgnoreWhitespace
	}
	if prefs.IgnoreMode != "" {
		opts.IgnoreMode = changeset.ParseIgnoreMode(prefs.IgnoreMode)
	}
	if prefs.ShowWhitespaces != nil {
		opts.ShowWhitespaces = *prefs.ShowWhitespaces
	}
	if prefs.ItalicComments != nil {
		opts.ItalicComments = *prefs.ItalicComments
		opts.NoItalicComments = !*prefs.ItalicComments
	}
	if prefs.Breadcrumbs != "" {
		opts.Breadcrumbs = prefs.Breadcrumbs
	}
	if prefs.Blame != nil {
		opts.Blame = *prefs.Blame
	}
	if prefs.Structural != nil {
		opts.Structural = *prefs.Structural
	}
	if prefs.IgnoreComments != nil {
		opts.IgnoreComments = *prefs.IgnoreComments
	}
	if prefs.ShowCoverage != nil {
		v := *prefs.ShowCoverage
		opts.ShowCoverage = &v
	}
	if prefs.ShowMoved != nil {
		opts.ShowMoved = *prefs.ShowMoved
	}
	opts.PersistPrefs = true
	return opts
}

func validMode(s string) bool {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "auto", "split", "smart", "unified", "stack":
		return true
	}
	return false
}

func optionValue(args []string, i *int) (string, error) {
	name, v, ok := strings.Cut(args[*i], "=")
	if ok {
		return v, nil
	}
	if *i+1 >= len(args) {
		return "", fmt.Errorf("%s requires a value", name)
	}
	(*i)++
	return args[*i], nil
}

func isLayoutFlag(a string) bool {
	name, _, _ := strings.Cut(a, "=")
	switch name {
	case "--mode", "--cursor-line", "--theme", "--wheel-scroll-lines", "--tab-width", "--scroll-off", "--file-gap", "--hunk-gap":
		return true
	}
	return strings.HasPrefix(a, "-x")
}

func parseLayoutFlag(opts *changeset.Options, args []string, i *int) error {
	name, _, _ := strings.Cut(args[*i], "=")
	switch name {
	case "--mode", "--theme", "--cursor-line", "--wheel-scroll-lines":
		v, err := optionValue(args, i)
		if err != nil {
			return err
		}
		switch name {
		case "--mode":
			if !validMode(v) {
				return fmt.Errorf("invalid layout mode %q", v)
			}
			opts.Mode = parseMode(v)
		case "--theme":
			opts.Theme = v
		case "--cursor-line":
			if v != "row" && v != "number" && v != "off" {
				return fmt.Errorf("invalid cursor-line %q (expected row, number or off)", v)
			}
			opts.CursorLine = v
		case "--wheel-scroll-lines":
			n, ok := parseWheelLinesArg(v)
			if !ok {
				return fmt.Errorf("invalid wheel-scroll-lines '%s'", v)
			}
			opts.WheelScrollLines = n
		}
		return nil
	default:
		return parseLayoutNumber(opts, args, i)
	}
}

func parseLayoutNumber(opts *changeset.Options, args []string, i *int) error {
	a := args[*i]
	name, _, _ := strings.Cut(a, "=")
	var v string
	if strings.HasPrefix(a, "-x") && len(a) > 2 {
		name, v = "-x", a[2:]
	} else {
		var err error
		v, err = optionValue(args, i)
		if err != nil {
			return err
		}
	}
	ptr, lo, hi := &opts.TabWidth, 1, 16
	switch name {
	case "--file-gap":
		ptr, lo, hi = &opts.FileGap, 0, 8
	case "--hunk-gap":
		ptr, lo, hi = &opts.HunkGap, 0, 8
	case "--scroll-off":
		ptr, lo, hi = &opts.ScrollOff, 0, 40
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < lo || n > hi {
		return fmt.Errorf("invalid %s %q (expected %d-%d)", name, v, lo, hi)
	}
	*ptr = n
	return nil
}

func parseMode(s string) changeset.DiffMode {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "split":
		return changeset.ModeSplit
	case "unified", "stack":
		return changeset.ModeUnified
	case "smart":
		return changeset.ModeSmart
	default:
		return changeset.ModeAuto
	}
}

func applyReviewFlags(opts *changeset.Options, args []string) error {
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--wrap":
			opts.Wrap = true
		case a == "--no-wrap":
			opts.Wrap = false
		case a == "--line-numbers":
			opts.LineNumbers = true
		case a == "--no-line-numbers":
			opts.LineNumbers = false
		case a == "--hunk-headers":
			opts.HunkHeaders = true
		case a == "--no-hunk-headers":
			opts.HunkHeaders = false
		case a == "--sidebar":
			opts.ShowSidebar = true
		case a == "--no-sidebar":
			opts.ShowSidebar = false
		case a == "--commits":
			opts.CommitsMode = true
		case a == "--no-commits":
			opts.CommitsMode = false
		case a == "--transparent-bg":
			opts.TransparentBG = true
		case a == "--no-transparent-bg":
			opts.TransparentBG = false
		case a == "--hide-mermaid":
			opts.HideMermaid = true
		case a == "--no-hide-mermaid":
			opts.HideMermaid = false
		case a == "--hide-go-imports":
			opts.HideGoImports = true
		case a == "--no-hide-go-imports":
			opts.HideGoImports = false
		case a == "--collapse-generated":
			opts.CollapseGenerated = true
		case a == "--no-collapse-generated":
			opts.CollapseGenerated = false
		case a == "--structural":
			opts.Structural = true
		case a == "--no-structural":
			opts.Structural = false
		case a == "--ignore-comments":
			opts.IgnoreComments = true
		case a == "--no-ignore-comments":
			opts.IgnoreComments = false
		case a == "--render-markdown":
			opts.RenderMarkdown = true
		case a == "--no-render-markdown":
			opts.RenderMarkdown = false
		case a == "--italic-comments":
			opts.ItalicComments = true
			opts.NoItalicComments = false
		case a == "--no-italic-comments":
			opts.ItalicComments = false
			opts.NoItalicComments = true
		case a == "--ignore-whitespace" || a == "--ignore-all-space":
			opts.IgnoreWhitespace = true
			opts.IgnoreMode = changeset.IgnoreWhitespace
		case a == "--no-ignore-whitespace":
			opts.IgnoreWhitespace = false
			opts.IgnoreMode = changeset.IgnoreNone
		case isLayoutFlag(a):
			if err := parseLayoutFlag(opts, args, &i); err != nil {
				return err
			}
		case strings.HasPrefix(a, "-") && a != "-":
			return fmt.Errorf("error: unknown option '%s'", a)
		}
	}
	return nil
}

func printStaticReview(w io.Writer, ctx context.Context, opts changeset.Options, entries []changeset.FileEntry) error {
	_ = diff.ParseSingleFile
	for i, e := range entries {
		if i > 0 {
			fmt.Fprintln(w)
		}
		status := "modified"
		switch e.Status {
		case changeset.StatusAdded:
			status = "added"
		case changeset.StatusDeleted:
			status = "deleted"
		case changeset.StatusRenamed:
			status = "renamed"
		case changeset.StatusCopied:
			status = "copied"
		case changeset.StatusUntracked:
			status = "untracked"
		}
		displayPath := e.Path
		if opts.Source == changeset.SourceFiles {
			displayPath = e.Path
			if idx := strings.LastIndex(displayPath, "/"); idx >= 0 {
				displayPath = displayPath[idx+1:]
			}
		}
		var fd changeset.FileDiff
		var haveStructural bool
		if opts.Structural {
			if sfd, ok := git.LoadFileStructuralDiff(ctx, opts, e); ok {
				fd = sfd
				e.Added = sfd.Entry.Added
				e.Deleted = sfd.Entry.Deleted
				haveStructural = true
			}
		}
		if !haveStructural {
			fd = git.LoadFileDiff(ctx, opts, e)
			if e.Untracked {
				e.Added, e.Deleted = fd.Entry.Added, fd.Entry.Deleted
			}
		}
		fmt.Fprintf(w, "%s %s +%d -%d\n", displayPath, status, e.Added, e.Deleted)
		if fd.LoadErr != nil {
			return fd.LoadErr
		}
		if fd.Binary {
			fmt.Fprintln(w, "binary file changed")
			continue
		}
		if fd.Skipped {
			fmt.Fprintf(w, "skipped: %s\n", fd.SkipReason)
			continue
		}
		for _, hk := range fd.Hunks {
			fmt.Fprintln(w, hk.Header)
			for _, ln := range hk.Lines {
				switch ln.Kind {
				case changeset.LineAdd:
					fmt.Fprintf(w, "+%s\n", ln.Text)
				case changeset.LineDelete:
					fmt.Fprintf(w, "-%s\n", ln.Text)
				default:
					fmt.Fprintf(w, " %s\n", ln.Text)
				}
				if ln.NoNewline {
					fmt.Fprintln(w, "\\ No newline at end of file")
				}
			}
		}
	}
	return nil
}

func splitDifftoolArgs(args []string) (flags []string, pos []string) {
	inPos := false
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" && !inPos {
			inPos = true
			continue
		}
		if inPos || !strings.HasPrefix(a, "-") || a == "-" {
			pos = append(pos, a)
			continue
		}
		flags = append(flags, a)
		switch a {
		case "--mode", "--theme", "--cursor-line", "-x", "--tab-width", "--scroll-off", "--wheel-scroll-lines", "--file-gap", "--hunk-gap":
			if i+1 < len(args) {
				i++
				flags = append(flags, args[i])
			}
		}
	}
	return flags, pos
}

func parseWheelLinesArg(raw string) (int, bool) {
	if strings.EqualFold(strings.TrimSpace(raw), "auto") {
		return 0, true
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 1 || n > 10 {
		return 0, false
	}
	return n, true
}

func splitGitRangeSpec(spec string) (left, right string, threeDot, ok bool) {
	if strings.HasPrefix(spec, ":/") {
		return "", "", false, false
	}
	braceDepth := 0
	for i := 0; i+1 < len(spec); i++ {
		switch spec[i] {
		case '{':
			braceDepth++
		case '}':
			if braceDepth > 0 {
				braceDepth--
			}
		case '.':
			if braceDepth > 0 {
				continue
			}
			if i+2 < len(spec) && spec[i+1] == '.' && spec[i+2] == '.' {
				l, r := spec[:i], spec[i+3:]
				if strings.Contains(r, "..") {
					return "", "", false, false
				}
				if l == "" {
					l = "HEAD"
				}
				if r == "" {
					r = "HEAD"
				}
				return l, r, true, true
			}
			if spec[i+1] == '.' {
				l, r := spec[:i], spec[i+2:]
				if strings.Contains(r, "..") {
					return "", "", false, false
				}
				if l == "" {
					l = "HEAD"
				}
				if r == "" {
					r = "HEAD"
				}
				return l, r, false, true
			}
		}
	}
	return "", "", false, false
}

func isParentRelPath(p string) bool {
	return p == ".." || strings.HasPrefix(p, ".."+string(filepath.Separator)) || strings.HasPrefix(p, "../")
}

func rebasePathspecsToRoot(cwd, root string, specs []string) []string {
	if len(specs) == 0 || cwd == "" || root == "" {
		return specs
	}
	evalCwd, err := filepath.EvalSymlinks(cwd)
	if err != nil {
		evalCwd, err = filepath.Abs(cwd)
		if err != nil {
			return specs
		}
	}
	evalRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		evalRoot, err = filepath.Abs(root)
		if err != nil {
			return specs
		}
	}
	rel, err := filepath.Rel(evalRoot, evalCwd)
	if err != nil || isParentRelPath(rel) {
		return specs
	}
	inSubdir := rel != "" && rel != "."
	out := make([]string, 0, len(specs))
	for _, sp := range specs {
		if sp == "" || sp == ":" || strings.HasPrefix(sp, ":/") || strings.HasPrefix(sp, ":(top") {
			out = append(out, sp)
			continue
		}
		if strings.HasPrefix(sp, ":") {
			if !inSubdir {
				out = append(out, sp)
				continue
			}
			// Rebase non-top magic pathspecs (e.g. ':!skip.txt', ':^foo', ':(exclude)bar').
			var prefix, pat string
			if strings.HasPrefix(sp, ":(") {
				if closeIdx := strings.IndexByte(sp, ')'); closeIdx >= 0 {
					prefix = sp[:closeIdx+1]
					pat = sp[closeIdx+1:]
				}
			} else if len(sp) >= 2 && (sp[1] == '!' || sp[1] == '^') {
				prefix = sp[:2]
				pat = sp[2:]
			}
			magic := strings.TrimSuffix(strings.TrimPrefix(prefix, ":("), ")")
			if prefix != "" && pat != "" && !slices.Contains(strings.Split(magic, ","), "top") {
				joined := filepath.Clean(filepath.Join(rel, pat))
				if !isParentRelPath(joined) {
					out = append(out, prefix+filepath.ToSlash(joined))
					continue
				}
			}
			out = append(out, sp)
			continue
		}
		if filepath.IsAbs(sp) {
			evalSP := sp
			if real, err := filepath.EvalSymlinks(sp); err == nil {
				evalSP = real
			}
			if r, err := filepath.Rel(evalRoot, evalSP); err == nil && !isParentRelPath(r) {
				out = append(out, filepath.ToSlash(r))
				continue
			}
			out = append(out, sp)
			continue
		}
		if !inSubdir {
			out = append(out, sp)
			continue
		}
		joined := filepath.Clean(filepath.Join(rel, sp))
		if !isParentRelPath(joined) {
			out = append(out, filepath.ToSlash(joined))
			continue
		}
		out = append(out, sp)
	}
	return out
}

func shouldUseColor(mode string) bool {
	switch strings.ToLower(mode) {
	case "always":
		return true
	case "never":
		return false
	default:
		return term.IsTerminal(int(os.Stdout.Fd()))
	}
}

func hasFlag(args []string, name string) bool {
	for _, a := range args {
		if a == "--" {
			return false
		}
		if a == name {
			return true
		}
	}
	return false
}

func flagVal(args []string, name string) string {
	for i := 0; i < len(args); i++ {
		if args[i] == "--" {
			return ""
		}
		if args[i] == name && i+1 < len(args) {
			return args[i+1]
		}
		if strings.HasPrefix(args[i], name+"=") {
			return strings.TrimPrefix(args[i], name+"=")
		}
	}
	return ""
}
