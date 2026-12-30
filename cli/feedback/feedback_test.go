package feedback

import (
	"bytes"
	"io"
	"os"
	"strings"
	"testing"

	"github.com/analytically/gdiff/core/config"
)

func TestFeedbackDryRunAndGuards(t *testing.T) {
	var out, errBuf bytes.Buffer
	code := Run(Options{Words: []string{"hi"}, DryRun: true, JSON: true}, config.Config{}, strings.NewReader(""), &out, &errBuf)
	if code != 0 || !strings.Contains(out.String(), `"dry-run"`) {
		t.Fatalf("dry-run json: code=%d out=%q err=%q", code, out.String(), errBuf.String())
	}
	out.Reset()
	errBuf.Reset()
	disabled := false
	code = Run(Options{Words: []string{"hi"}, DryRun: true}, config.Config{Feedback: config.FeedbackConfig{Enabled: &disabled}}, strings.NewReader(""), &out, &errBuf)
	if code != 2 || !strings.Contains(errBuf.String(), "disabled") {
		t.Fatalf("disabled: code=%d err=%q", code, errBuf.String())
	}
}

func TestFeedbackPipedStdinAndSkipConfirmJSON(t *testing.T) {
	var out, errBuf bytes.Buffer
	code := Run(
		Options{File: "-", SkipConfirm: true, JSON: true},
		config.Config{},
		strings.NewReader("bug report via pipe\n"),
		&out,
		&errBuf,
	)
	if code != 1 || !strings.Contains(out.String(), `"no-channel-token"`) || !strings.Contains(out.String(), `"bug report via pipe"`) {
		t.Fatalf("expected piped -F - JSON payload, got code=%d out=%q err=%q", code, out.String(), errBuf.String())
	}

	// Verify -F - piped non-TTY stdin still prompts via /dev/tty and emits pure JSON on stdout when cancelled.
	origTTY := openConfirmTTY
	openConfirmTTY = func(_, _ io.Writer) (io.ReadCloser, error) {
		return io.NopCloser(strings.NewReader("n\n")), nil
	}
	defer func() { openConfirmTTY = origTTY }()

	out.Reset()
	errBuf.Reset()
	code = Run(
		Options{File: "-", JSON: true},
		config.Config{},
		strings.NewReader("piped message\n"),
		&out,
		&errBuf,
	)
	if code != 0 || !strings.Contains(out.String(), `"cancelled"`) {
		t.Fatalf("expected cancelled JSON exit 0 for -F - piped input, got code=%d out=%q err=%q", code, out.String(), errBuf.String())
	}

	// Reading message from a regular file + --email disclosure text.
	msgFile := t.TempDir() + "/msg.txt"
	if err := os.WriteFile(msgFile, []byte("from file\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	errBuf.Reset()
	code = Run(Options{File: msgFile, Email: "u@example.com", DryRun: true}, config.Config{}, strings.NewReader(""), &out, &errBuf)
	if code != 0 || !strings.Contains(out.String(), "from file") || !strings.Contains(out.String(), "u@example.com") {
		t.Fatalf("file dry-run failed: code=%d out=%q err=%q", code, out.String(), errBuf.String())
	}

	// Conflicting input sources and missing file return exit 1; empty messages return exit 2.
	for _, tc := range []struct {
		opts Options
		want int
	}{
		{Options{Words: []string{"a"}, MessageFlag: "b", HasMessage: true}, 1},
		{Options{File: msgFile + ".missing", DryRun: true}, 1},
		{Options{MessageFlag: "   ", HasMessage: true, DryRun: true}, 2},
		{Options{DryRun: true}, 2},
	} {
		out.Reset()
		errBuf.Reset()
		if code := Run(tc.opts, config.Config{}, strings.NewReader(""), &out, &errBuf); code != tc.want {
			t.Fatalf("expected exit %d for %+v, got %d (err=%q)", tc.want, tc.opts, code, errBuf.String())
		}
	}

	// Interactive yes confirmation proceeds to send path (no endpoint token -> exit 1).
	openConfirmTTY = func(_, _ io.Writer) (io.ReadCloser, error) {
		return io.NopCloser(strings.NewReader("y\n")), nil
	}
	out.Reset()
	errBuf.Reset()
	if code := Run(Options{MessageFlag: "confirmed", HasMessage: true}, config.Config{}, strings.NewReader(""), &out, &errBuf); code != 1 || !strings.Contains(errBuf.String(), "nothing was sent") {
		t.Fatalf("expected confirmed no-token exit 1, got code=%d err=%q", code, errBuf.String())
	}
	if !strings.Contains(out.String(), "preview only") || strings.Contains(out.String(), "Send this feedback?") {
		t.Fatalf("misleading confirmation prompt: %s", out.String())
	}
}
