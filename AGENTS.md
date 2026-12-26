# AGENTS.md

Engineering rules and architecture invariants for coding agents working in `gdiff`.

## 1. Strict TDD Workflow (Mandatory)

Every bug fix, behavior change, and new feature **must** follow **Red → Green → Refactor**:

1. **Red (failing test first):** Write or extend a `*_test.go` test reproducing the target behavior or edge case *before* editing production code. Run `go test` and observe it fail for the expected reason.
2. **Green (minimal implementation):** Write only the production code required to make the failing test pass while keeping existing tests green.
3. **Refactor & verify:** Clean up duplication, run `gofmt`, and verify with `go vet ./...` and `go test -race` on every touched package before considering the task complete.

Never batch untested fixes first and write tests after the fact.

## 2. Build, Verify & Local Install

Requires **Go 1.27+** (with `cgo` on macOS for FSEvents and the Find Pasteboard bridge).

```bash
# Static analysis & formatting
gofmt -w .
go vet ./...

# Full test suite with race detector
go test -race -count=1 ./...

# Install local binary (running gdiff TUI sessions hot-reload automatically via syscall.Exec)
go build -o ~/.local/bin/gdiff ./cmd/gdiff
```

## 3. Package Architecture

- `cmd/gdiff/` — CLI entrypoint, flag parsing, help text, and black-box subprocess contract tests (`cli_test.go`).
- `core/` — Domain models & shared configuration (`changeset`, `config`, `diag`, `linguist`, `theme`, `version`). Must not import `tui`, `vcs`, or `agent`.
- `diff/` — Unified diff parser, token-aware word diffs, Go/JSON AST structural engine, `difft` adapter, `coverage`, `highlight` (27 zero-regex native lexers + Chroma v3 fallback), `proofs`, and `search`.
- `vcs/` — Git/JJ/Sapling providers, persistent `git cat-file --batch` pools, `git diff-pairs` fast-first commit loading (`vcs/git`), GitHub integration (`vcs/gh`), native FSEvents/`inotify` watching (`vcs/watch`), and rebase-safe review tracking (`vcs/reviewlog`).
- `agent/` — JSON-RPC 2.0 ACP streaming client (`agent/acp`), external session bridges (`agent/agents`), loopback HTTP/WS daemon (`agent/session`), skills, and STML note markup.
- `tui/` — Interactive terminal UI (`tcell` + custom DEC-2026 `fastScreen`), macOS Find Pasteboard (`kPasteboardFind`) bridge, and `tui/pager`.
- `cli/` — Shell completions, extension management, feedback, and self-update.

## 4. Performance, Security & Git Hygiene Invariants

- **Path & subprocess safety:** Confine workspace file reads with `os.OpenRoot(repoDir)` and reject `..` / symlink escapes. Always pass `--end-of-options` and/or `--` before user refs, queries, and pathspecs when invoking `git`, `rg`, or `difft`.
- **Linear-time hot paths:** Keep syntax highlighters, `.gitattributes` globs, and search matchers strictly linear-time or bounded dynamic programming (no backtracking regex engines). Keep idle TUI ticks and `fastScreen` cell comparisons zero-allocation.
- **UI stability:** Background file-watcher probes and index refreshes must coalesce silently without flickering footer progress bars or resetting unchanged diff slots.
- **Git hygiene:** Never stage editor directories (`.idea/`), temporary profiles, or local binaries. Do not push to remotes unless explicitly requested by the user.
