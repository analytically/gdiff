package git

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestFirstParagraphAndSummarizeCommit(t *testing.T) {
	meta := CommitMeta{
		Hash:    "abcdef1234567890",
		Short:   "abcdef1",
		Subject: "feat: add pure-Go AST structural diff mode",
		Body: "Adds a zero-CGO structural diff mode for Go and JSON.\nIt ignores formatting and key order.\n\n" +
			"- Detects renamed functions via canonical AST body hash.\n" +
			"- Emits signature and modified semantic hunk headers.\n" +
			"Verified with: go test -race ./...\n" +
			"Signed-off-by: Dev <dev@example.com>\n",
	}
	para := FirstParagraph(meta.Body)
	if para != "Adds a zero-CGO structural diff mode for Go and JSON. It ignores formatting and key order." {
		t.Fatalf("unexpected FirstParagraph: %q", para)
	}
	lines := SummarizeCommit(meta)
	if len(lines) < 3 || len(lines) > 4 {
		t.Fatalf("expected 3-4 summary lines, got %d: %+v", len(lines), lines)
	}
	joined := strings.Join(lines, "\n")
	if strings.Contains(joined, "Signed-off-by") || strings.Contains(joined, "Verified with") {
		t.Fatalf("expected trailers and verification boilerplate filtered, got:\n%s", joined)
	}

	// Optional local LLM endpoint override via GDIFF_SUMMARY_URL.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"response": "Added pure-Go AST structural diffing.\nIgnores gofmt and JSON key order.\nHighlights renames and signature changes.",
		})
	}))
	defer srv.Close()
	t.Setenv("GDIFF_SUMMARY_URL", srv.URL)
	llmLines, ok := SummarizeCommitWithLLM(context.Background(), meta)
	if !ok || len(llmLines) != 3 {
		t.Fatalf("expected 3 LLM summary lines with ok=true, got ok=%v lines=%+v", ok, llmLines)
	}
}

func FuzzSummarizeCommit(f *testing.F) {
	f.Add("feat: title", "First para.\n\n- bullet\nSigned-off-by: x\n")
	f.Add("", "")
	f.Add(strings.Repeat("a", 500), strings.Repeat("word ", 200))

	f.Fuzz(func(t *testing.T, subj, body string) {
		meta := CommitMeta{Subject: subj, Body: body}
		_ = FirstParagraph(body)
		lines := SummarizeCommit(meta)
		if len(lines) == 0 || len(lines) > 4 {
			t.Fatalf("expected 1..4 lines, got %d", len(lines))
		}
	})
}
