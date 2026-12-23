package session

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"
)

// RunDaemonCLI handles `gdiff daemon <serve|status|restart>`.
func RunDaemonCLI(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		printDaemonHelp(stdout)
		return 0
	}
	sub := args[0]
	rest := args[1:]
	asJSON := hasFlag(rest, "--json")
	yes := hasFlag(rest, "--yes")

	switch sub {
	case "serve":
		if hasFlag(rest, "-h") || hasFlag(rest, "--help") {
			fmt.Fprintln(stdout, "Usage: gdiff daemon serve")
			return 0
		}
		cfg, err := ResolveConfig()
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		tok, err := LoadOrCreateToken()
		if err != nil {
			fmt.Fprintf(stderr, "Failed to load session credentials: %v\n", err)
			return 1
		}
		d := NewDaemon(cfg, tok)
		if err := d.Serve(ctx); err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		return 0

	case "status":
		if hasFlag(rest, "-h") || hasFlag(rest, "--help") {
			fmt.Fprintln(stdout, "Usage: gdiff daemon status [--json]")
			return 0
		}
		c, err := NewClient()
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		caps, err := c.Capabilities(ctx)
		if err != nil {
			if asJSON {
				_ = json.NewEncoder(stdout).Encode(map[string]any{"running": false})
				return 0
			}
			fmt.Fprintln(stdout, "No session daemon is running.")
			return 0
		}
		if asJSON {
			enc := json.NewEncoder(stdout)
			enc.SetIndent("", "  ")
			_ = enc.Encode(map[string]any{
				"running":          true,
				"pid":              caps.PID,
				"uptimeMs":         caps.UptimeMs,
				"daemonVersion":    caps.DaemonVersion,
				"cliVersion":       caps.CLIVersion,
				"attachedSessions": caps.AttachedSessions,
				"httpOrigin":       caps.HTTPOrigin,
			})
			return 0
		}
		fmt.Fprintf(stdout, "Session daemon running on %s (pid %d, build %d, %d attached session(s), uptime %dms)\n",
			caps.HTTPOrigin, caps.PID, caps.DaemonVersion, caps.AttachedSessions, caps.UptimeMs)
		return 0

	case "restart":
		if hasFlag(rest, "-h") || hasFlag(rest, "--help") {
			fmt.Fprintln(stdout, "Usage: gdiff daemon restart [--yes] [--json]")
			return 0
		}
		if !yes {
			fmt.Fprintln(stderr, "Pass --yes to confirm restarting the session daemon.")
			return 2
		}
		_ = StopDaemonByPID()
		c, err := EnsureDaemonRunning(ctx)
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		caps, err := c.Capabilities(ctx)
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		if asJSON {
			enc := json.NewEncoder(stdout)
			enc.SetIndent("", "  ")
			_ = enc.Encode(caps)
			return 0
		}
		fmt.Fprintf(stdout, "Session daemon restarted on %s (pid %d, build %d)\n", caps.HTTPOrigin, caps.PID, caps.DaemonVersion)
		return 0

	default:
		fmt.Fprintf(stderr, "Unknown daemon subcommand: %s\n", sub)
		return 2
	}
}

// RunSessionCLI handles `gdiff session <subcommand>`.
func RunSessionCLI(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		printSessionHelp(stdout)
		return 0
	}
	sub := args[0]
	rest := args[1:]

	var req Request
	asJSON := hasFlag(rest, "--json")

	switch sub {
	case "list":
		req = Request{Action: "list"}

	case "get":
		req = Request{Action: "get", Selector: parseSelector(rest)}

	case "context":
		req = Request{Action: "context", Selector: parseSelector(rest)}

	case "review":
		req = Request{
			Action:       "review",
			Selector:     parseSelector(rest),
			IncludePatch: hasFlag(rest, "--include-patch"),
			IncludeNotes: hasFlag(rest, "--include-notes"),
		}

	case "navigate":
		req = Request{
			Action:     "navigate",
			Selector:   parseSelector(rest),
			FilePath:   flagVal(rest, "--file"),
			HunkNumber: flagInt(rest, "--hunk"),
			CommentID:  flagVal(rest, "--comment"),
		}
		nextC := hasFlag(rest, "--next-comment")
		prevC := hasFlag(rest, "--prev-comment")
		if nextC && prevC {
			fmt.Fprintln(stderr, "Specify either --next-comment or --prev-comment, not both.")
			return 2
		}
		if nextC {
			req.CommentDirection = "next"
		} else if prevC {
			req.CommentDirection = "prev"
		} else if req.CommentID == "" {
			oldL := flagInt(rest, "--old-line")
			newL := flagInt(rest, "--new-line")
			targets := 0
			if req.HunkNumber > 0 {
				targets++
			}
			if oldL > 0 {
				targets++
				req.Side = "old"
				req.Line = oldL
			}
			if newL > 0 {
				targets++
				req.Side = "new"
				req.Line = newL
			}
			if targets != 1 {
				fmt.Fprintln(stderr, "Specify exactly one navigation target: --hunk, --old-line, or --new-line.")
				return 2
			}
		}

	case "reload":
		if hasFlag(rest, "-h") || hasFlag(rest, "--help") {
			_, _ = fmt.Fprint(stdout, `Usage: session reload [options] [sessionId] -- (diff|show) [ref] [-- <pathspec...>]

replace the contents of one live gdiff session

Examples:
  gdiff session reload --repo . -- diff
  gdiff session reload --repo . -- show HEAD~1
`)
			return 0
		}
		sep := -1
		for i, a := range rest {
			if a == "--" {
				sep = i
				break
			}
		}
		if sep < 0 {
			fmt.Fprintln(stderr, "Pass the replacement gdiff command after `--`.")
			return 2
		}
		before := rest[:sep]
		after := rest[sep+1:]
		asJSON = hasFlag(before, "--json")
		req = Request{
			Action:     "reload",
			Selector:   parseSelector(before),
			SourcePath: flagVal(before, "--source"),
			ReloadArgs: after,
		}

	case "open":
		req = Request{
			Action:   "open",
			Selector: parseSelector(rest),
			NoOpen:   hasFlag(rest, "--no-open"),
		}

	case "comment":
		if len(rest) == 0 {
			printSessionHelp(stdout)
			return 2
		}
		cSub := rest[0]
		cRest := rest[1:]
		asJSON = hasFlag(cRest, "--json")
		switch cSub {
		case "add":
			req = Request{
				Action:    "comment-add",
				Selector:  parseSelector(cRest),
				FilePath:  flagVal(cRest, "--file"),
				ReplyTo:   flagVal(cRest, "--reply-to"),
				Summary:   flagVal(cRest, "--summary"),
				Rationale: flagVal(cRest, "--rationale"),
				Markup:    flagVal(cRest, "--markup"),
				Author:    flagVal(cRest, "--author"),
				Reveal:    hasFlag(cRest, "--focus"),
			}
			if req.Summary == "" {
				fmt.Fprintln(stderr, "--summary is required.")
				return 2
			}
			if req.ReplyTo == "" {
				oldL := flagInt(cRest, "--old-line")
				newL := flagInt(cRest, "--new-line")
				if (oldL > 0) == (newL > 0) {
					fmt.Fprintln(stderr, "Specify exactly one comment target: --old-line or --new-line.")
					return 2
				}
				if oldL > 0 {
					req.Side = "old"
					req.Line = oldL
				} else {
					req.Side = "new"
					req.Line = newL
				}
			}

		case "apply":
			if !hasFlag(cRest, "--stdin") {
				fmt.Fprintln(stderr, "Pass --stdin to read batch comments from stdin JSON.")
				return 2
			}
			raw, err := io.ReadAll(stdin)
			if err != nil {
				fmt.Fprintln(stderr, err)
				return 1
			}
			var payload struct {
				Comments []CommentBatchItem `json:"comments"`
			}
			if err := json.Unmarshal(raw, &payload); err != nil {
				fmt.Fprintf(stderr, "Invalid batch JSON: %v\n", err)
				return 2
			}
			req = Request{
				Action:   "comment-apply",
				Selector: parseSelector(cRest),
				Comments: payload.Comments,
				Reveal:   hasFlag(cRest, "--focus"),
			}

		case "list":
			req = Request{
				Action:      "comment-list",
				Selector:    parseSelector(cRest),
				FilePath:    flagVal(cRest, "--file"),
				CommentType: flagVal(cRest, "--type"),
			}

		case "rm":
			pos := positionals(cRest)
			if len(pos) == 0 {
				fmt.Fprintln(stderr, "Specify <comment-id>.")
				return 2
			}
			sel := parseSelector(cRest)
			commentID := pos[len(pos)-1]
			if len(pos) >= 2 {
				sel.SessionID = pos[0]
			}
			req = Request{
				Action:    "comment-rm",
				Selector:  sel,
				CommentID: commentID,
			}

		case "clear":
			if !hasFlag(cRest, "--yes") {
				fmt.Fprintln(stderr, "Pass --yes to confirm clearing comments.")
				return 2
			}
			req = Request{
				Action:      "comment-clear",
				Selector:    parseSelector(cRest),
				FilePath:    flagVal(cRest, "--file"),
				IncludeUser: hasFlag(cRest, "--include-user"),
				All:         hasFlag(cRest, "--all"),
			}

		default:
			fmt.Fprintf(stderr, "Unknown session comment subcommand: %s\n", cSub)
			return 2
		}

	case "highlight":
		if len(rest) == 0 {
			printSessionHelp(stdout)
			return 2
		}
		hSub := rest[0]
		hRest := rest[1:]
		asJSON = hasFlag(hRest, "--json")
		switch hSub {
		case "add":
			oldL := flagInt(hRest, "--old-line")
			newL := flagInt(hRest, "--new-line")
			if (oldL > 0) == (newL > 0) {
				fmt.Fprintln(stderr, "Specify exactly one highlight target: --old-line or --new-line.")
				return 2
			}
			start := flagInt(hRest, "--start")
			end := flagInt(hRest, "--end")
			if end <= start {
				fmt.Fprintln(stderr, "Highlight --end must be greater than --start")
				return 2
			}
			side, line := "new", newL
			if oldL > 0 {
				side, line = "old", oldL
			}
			req = Request{
				Action:   "highlight-add",
				Selector: parseSelector(hRest),
				FilePath: flagVal(hRest, "--file"),
				Side:     side,
				Line:     line,
				Start:    start,
				End:      end,
				Tone:     flagVal(hRest, "--tone"),
				Reveal:   hasFlag(hRest, "--focus"),
			}
		case "clear":
			req = Request{
				Action:   "highlight-clear",
				Selector: parseSelector(hRest),
				FilePath: flagVal(hRest, "--file"),
			}
		default:
			fmt.Fprintf(stderr, "Unknown session highlight subcommand: %s\n", hSub)
			return 2
		}

	default:
		fmt.Fprintf(stderr, "Unknown session subcommand: %s\n", sub)
		return 2
	}

	c, err := NewClient()
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}

	caps, err := c.Capabilities(ctx)
	if err != nil {
		if sub == "list" {
			if asJSON {
				_ = json.NewEncoder(stdout).Encode(map[string]any{"sessions": []any{}})
				return 0
			}
			fmt.Fprintln(stdout, "No active gdiff sessions.")
			return 0
		}
		fmt.Fprintln(stderr, "No active gdiff sessions.")
		return 1
	}
	if err := CheckMismatch(caps); err != nil {
		if asJSON {
			_ = json.NewEncoder(stdout).Encode(map[string]any{"ok": false, "code": "daemon-build-mismatch", "error": err.Error()})
			return 1
		}
		fmt.Fprintln(stderr, err)
		return 1
	}

	resp, err := c.Call(ctx, req)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	if !resp.OK {
		fmt.Fprintln(stderr, resp.Error)
		return 1
	}

	if asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(resp.Data)
		return 0
	}
	raw, _ := json.MarshalIndent(resp.Data, "", "  ")
	fmt.Fprintln(stdout, string(raw))
	return 0
}

func parseSelector(args []string) Selector {
	sel := Selector{
		Repo:        flagVal(args, "--repo"),
		SessionPath: flagVal(args, "--session-path"),
	}
	pos := positionals(args)
	if len(pos) > 0 && sel.Repo == "" && sel.SessionPath == "" {
		sel.SessionID = pos[0]
	}
	return sel
}

func hasFlag(args []string, name string) bool {
	for _, a := range args {
		if a == name {
			return true
		}
	}
	return false
}

func flagVal(args []string, name string) string {
	for i := 0; i < len(args); i++ {
		if args[i] == name && i+1 < len(args) {
			return args[i+1]
		}
		if strings.HasPrefix(args[i], name+"=") {
			return strings.TrimPrefix(args[i], name+"=")
		}
	}
	return ""
}

func flagInt(args []string, name string) int {
	v := flagVal(args, name)
	if v == "" {
		return 0
	}
	n, _ := strconv.Atoi(v)
	return n
}

func positionals(args []string) []string {
	valueFlags := map[string]bool{
		"--repo": true, "--session-path": true, "--source": true, "--file": true,
		"--hunk": true, "--old-line": true, "--new-line": true, "--comment": true,
		"--reply-to": true, "--summary": true, "--rationale": true, "--markup": true,
		"--author": true, "--type": true, "--start": true, "--end": true, "--tone": true,
	}
	var out []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if valueFlags[a] {
			i++
			continue
		}
		if strings.HasPrefix(a, "-") {
			continue
		}
		out = append(out, a)
	}
	return out
}

func printDaemonHelp(w io.Writer) {
	_, _ = fmt.Fprint(w, `Usage: gdiff daemon <subcommand>

Subcommands:
  gdiff daemon serve                  run the local gdiff session daemon and websocket session broker
  gdiff daemon status [--json]        report the daemon's build, uptime, and attached windows
  gdiff daemon restart [--yes]        replace the daemon with one from this gdiff build

Environment:
  GDIFF_MCP_HOST                  bind host (default 127.0.0.1; loopback only unless explicitly overridden)
  GDIFF_MCP_PORT                  bind port (default 47657)
  GDIFF_MCP_UNSAFE_ALLOW_REMOTE   set to 1 to allow non-loopback binding (unsafe)
`)
}

func printSessionHelp(w io.Writer) {
	_, _ = fmt.Fprint(w, `Usage: gdiff session <subcommand> [options]

Inspect and control live gdiff review sessions through the local daemon.

Commands:
  gdiff session list [--json]
  gdiff session get (<session-id> | --repo <path>) [--json]
  gdiff session context (<session-id> | --repo <path>) [--json]
  gdiff session review (<session-id> | --repo <path>) [--include-patch] [--include-notes] [--json]
  gdiff session navigate (<session-id> | --repo <path>) --file <path> (--hunk <n> | --old-line <n> | --new-line <n>) [--json]
  gdiff session navigate (<session-id> | --repo <path>) --comment <id> [--json]
  gdiff session navigate (<session-id> | --repo <path>) (--next-comment | --prev-comment) [--json]
  gdiff session reload (<session-id> | --repo <path> | --session-path <path>) [--source <path>] [--json] -- diff [ref] [-- <pathspec...>]
  gdiff session reload (<session-id> | --repo <path> | --session-path <path>) [--source <path>] [--json] -- show [ref] [-- <pathspec...>]
  gdiff session comment add (<session-id> | --repo <path>) (--reply-to <note-id> | --file <path> (--old-line <n> | --new-line <n>)) --summary <text> [--rationale <text>] [--author <name>] [--markup <stml>] [--focus] [--json]
  gdiff session comment apply (<session-id> | --repo <path>) --stdin [--focus] [--json]
  gdiff session comment list (<session-id> | --repo <path>) [--file <path>] [--type <live|all|ai|agent|user>] [--json]
  gdiff session comment rm (<session-id> | --repo <path>) <comment-id> [--json]
  gdiff session comment clear (<session-id> | --repo <path>) [--file <path>] [--include-user|--all] --yes [--json]
  gdiff session highlight add (<session-id> | --repo <path>) --file <path> (--old-line <n> | --new-line <n>) --start <n> --end <n> [--tone <tone>] [--focus] [--json]
  gdiff session highlight clear (<session-id> | --repo <path>) [--file <path>] [--json]
  gdiff session open (<session-id> | --repo <path>) [--no-open] [--json]
`)
}
