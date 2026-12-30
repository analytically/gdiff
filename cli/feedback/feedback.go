// Package feedback formats and confirms CLI feedback submissions.
package feedback

import (
	"bufio"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"runtime"
	"strings"

	"github.com/analytically/gdiff/core/config"
	"github.com/analytically/gdiff/core/version"
	"golang.org/x/term"
)

// Options holds parsed `gdiff feedback` arguments.
type Options struct {
	Words       []string
	MessageFlag string
	HasMessage  bool
	File        string
	Email       string
	DryRun      bool
	SkipConfirm bool
	JSON        bool
}

// Payload matches the feedback payload schema.
type Payload struct {
	ID      string            `json:"id"`
	Message string            `json:"message"`
	Email   string            `json:"email,omitempty"`
	Source  string            `json:"source"`
	Version string            `json:"version"`
	Tags    map[string]string `json:"tags"`
}

// Result is emitted by `--json`.
type Result struct {
	Sent    bool    `json:"sent"`
	Reason  string  `json:"reason"`
	Payload Payload `json:"payload"`
}

func hasTerminalOutput(stdout, stderr io.Writer) bool {
	if f, ok := stdout.(*os.File); ok && term.IsTerminal(int(f.Fd())) {
		return true
	}
	if f, ok := stderr.(*os.File); ok && term.IsTerminal(int(f.Fd())) {
		return true
	}
	return false
}

var openConfirmTTY = func(stdout, stderr io.Writer) (io.ReadCloser, error) {
	if !hasTerminalOutput(stdout, stderr) {
		return nil, os.ErrInvalid
	}
	return os.Open("/dev/tty")
}

// Run executes `gdiff feedback`. Returns the desired exit code.
func Run(opts Options, cfg config.Config, stdin io.Reader, stdout, stderr io.Writer) int {
	if !cfg.FeedbackEnabled() {
		_, _ = fmt.Fprintln(stderr, "Feedback is disabled by configuration ([feedback] enabled = false).")
		return 2
	}

	ways := 0
	if len(opts.Words) > 0 {
		ways++
	}
	if opts.HasMessage {
		ways++
	}
	if opts.File != "" {
		ways++
	}
	if ways > 1 {
		_, _ = fmt.Fprintln(stderr, "Pass the feedback message one way: positional text, --message, or --file.")
		return 1
	}

	var msg string
	switch {
	case len(opts.Words) > 0:
		msg = strings.Join(opts.Words, " ")
	case opts.HasMessage:
		msg = opts.MessageFlag
	case opts.File == "-":
		data, err := io.ReadAll(stdin)
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "Failed to read stdin: %v\n", err)
			return 1
		}
		msg = string(data)
	case opts.File != "":
		data, err := os.ReadFile(opts.File)
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "Failed to read %s: %v\n", opts.File, err)
			return 1
		}
		msg = string(data)
	}
	msg = strings.TrimSpace(msg)

	isTTY := false
	if f, ok := stdin.(*os.File); ok {
		isTTY = term.IsTerminal(int(f.Fd()))
	}

	if msg == "" {
		if opts.DryRun {
			_, _ = fmt.Fprintln(stderr, "--dry-run needs a message.")
			return 2
		}
		if !isTTY {
			_, _ = fmt.Fprintln(stderr, "gdiff feedback needs a message without a terminal.")
			return 2
		}
		_, _ = fmt.Fprintln(stderr, "Feedback message cannot be empty.")
		return 2
	}

	var idBytes [8]byte
	_, _ = rand.Read(idBytes[:])
	payload := Payload{
		ID:      hex.EncodeToString(idBytes[:]),
		Message: msg,
		Email:   strings.TrimSpace(opts.Email),
		Source:  "tui",
		Version: version.Version,
		Tags: map[string]string{
			"category": "user_feedback",
			"os":       runtime.GOOS,
			"surface":  "cli",
		},
	}

	if opts.DryRun {
		if opts.JSON {
			enc := json.NewEncoder(stdout)
			enc.SetIndent("", "  ")
			_ = enc.Encode(Result{Sent: false, Reason: "dry-run", Payload: payload})
			return 0
		}
		printDisclosure(stdout, payload)
		_, _ = fmt.Fprintln(stdout, "Dry run: nothing was sent.")
		return 0
	}

	if !opts.SkipConfirm {
		var confirmReader io.Reader
		tty, err := openConfirmTTY(stdout, stderr)
		if err == nil {
			defer func() { _ = tty.Close() }()
			confirmReader = tty
		} else if opts.File != "-" && isTTY {
			confirmReader = stdin
		} else {
			fmt.Fprintln(stderr, "gdiff feedback needs confirmation; pass --skip-confirm without a terminal.")
			return 2
		}
		promptOut := stdout
		if opts.JSON {
			promptOut = stderr
		} else if f, ok := stdout.(*os.File); ok && !term.IsTerminal(int(f.Fd())) {
			promptOut = stderr
		}
		printDisclosure(promptOut, payload)
		_, _ = fmt.Fprint(promptOut, "Continue without sending? [y/N]: ")
		line, _ := bufio.NewReader(confirmReader).ReadString('\n')
		ans := strings.ToLower(strings.TrimSpace(line))
		if ans != "y" && ans != "yes" {
			if opts.JSON {
				enc := json.NewEncoder(stdout)
				enc.SetIndent("", "  ")
				_ = enc.Encode(Result{Sent: false, Reason: "cancelled", Payload: payload})
				return 0
			}
			fmt.Fprintln(stdout, "Cancelled.")
			return 0
		}
	}

	// Never transmit telemetry silently from the Go port without an explicitly configured token.
	if opts.JSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(Result{Sent: false, Reason: "no-channel-token", Payload: payload})
		return 1
	}
	fmt.Fprintln(stderr, "This build carries no feedback endpoint; nothing was sent.")
	return 1
}

func printDisclosure(w io.Writer, p Payload) {
	fmt.Fprintln(w, "Feedback preview only. This build has no feedback endpoint.\nDestination: https://github.com/analytically/gdiff/issues (manual submission)")
	_, _ = fmt.Fprintf(w, "Message:     %s\n", p.Message)
	if p.Email != "" {
		_, _ = fmt.Fprintf(w, "Reply email: %s\n", p.Email)
	}
	_, _ = fmt.Fprintf(w, "Included:    gdiff version (%s), OS (%s), surface (%s), and a random ID to avoid duplicate retries.\n",
		p.Version, p.Tags["os"], p.Tags["surface"])
}
