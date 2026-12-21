# gdiff

A fast terminal diff viewer for large changesets, AST-aware code review, and agent-assisted workflows.

Review massive diffs instantaneously with smooth scrolling and live file watching — no lag, no manual reloads. Switch seamlessly between split and unified views, browse commit history in a timeline sidebar with fast-first oversized blob loading, filter by commit SHA, overlay Go/LCOV test coverage onto changed lines, toggle structural AST diffs (Go, JSON, and C/C++/OpenCL/CUDA/Rust/Python/JS/TS via optional `difft`), stream live coding-agent reviews directly inside the UI over ACP (`agy acp --stdio`) with slash commands, tool timelines, and rebase-safe review-round tracking, and pick from **66 built-in themes** plus live Omarchy theme syncing. Modeled after [Hunk](https://github.com/modem-dev/hunk).

### Split Diff & Coverage Overlay

![gdiff split diff mode with coverage overlay](docs/screenshot-diff.png)

### Commit Timeline Mode (`Shift+Tab`)

![gdiff commit timeline mode](docs/screenshot-commit.png)

### AST Structural Diff Mode (`a`)

![gdiff AST structural diff mode](docs/screenshot-ast.png)

### Agent Streaming Drawer (AGY / ACP Integration)

![gdiff docked AGY agent drawer with thought preview, tool timeline, and streaming response](docs/screenshot-agent.png)

### Agent Slash Commands & Context Selection

![gdiff agent prompt box with /effort autocomplete and @file:line context chip](docs/screenshot-agent-slash.png)

## Install

```bash
curl -fsSL https://raw.githubusercontent.com/analytically/gdiff/main/install.sh | sh
```

*(Downloads the latest release for Linux/macOS (`amd64`/`arm64`), verifies its SHA-256 checksum, and installs to `~/.local/bin`. Override with `GDIFF_VERSION=v1.1.0` or `GDIFF_INSTALL_DIR=/usr/local/bin`.)*

Or with Go:

```bash
go install github.com/analytically/gdiff/cmd/gdiff@latest
```

Or build from source:

```bash
go build -trimpath -ldflags="-s -w" -o gdiff ./cmd/gdiff
```

Optional shell completions:

```bash
gdiff completion bash > ~/.local/share/bash-completion/completions/gdiff
gdiff completion zsh  > ~/.zsh/completions/_gdiff
```

Optional: release archives and Linux packages already bundle [difftastic](https://github.com/Wilfred/difftastic) as a private helper (`gdiff-difft` / `/usr/lib/gdiff/difft`) so AST structural diffs for C, C++, OpenCL, CUDA, Rust, Python, JS/TS, Nix, shell, TOML, and YAML work out of the box without shadowing a system `difft`. If building from source (`go install`), install `difftastic` separately:

```bash
# Arch Linux
sudo pacman -S difftastic
# macOS / Linux (Homebrew)
brew install difftastic
# Debian / Ubuntu (trixie / 24.10+)
sudo apt install difftastic
# Fedora
sudo dnf install difftastic
# Cargo (any platform)
cargo install --locked difftastic
```

## Quick Start

```bash
# Review working tree changes (auto split/unified layout; always watches for changes)
gdiff diff

# Compare against a branch, remote ref, tag, or range directly as the first argument
gdiff origin/main
gdiff origin/main..HEAD

# Filter paths or exclude untracked files
gdiff diff origin/main --exclude-untracked -- . ':!*_test.go'

# Review staged changes or compare two files directly
gdiff diff --staged
gdiff diff --files before.ts after.ts

# Review a commit with pinned raw commit message, AST diffs, and review-round tracking
gdiff show HEAD

# Built-in AST symbol diff + moved-block report (no external tools required)
gdiff structural HEAD
gdiff structural HEAD --json

# Build an agent-ready commit review pack (metadata, AST summary, uncovered lines, diff, rebase recipe)
gdiff review-pack HEAD --record

# Inspect review rounds across branches and mark a commit approved
gdiff reviews
gdiff reviews approve HEAD

# Use as a Git pager or review piped patches
git diff | gdiff patch
git -c core.pager="gdiff pager" log -p -n 3
```

## Comparison with Other Tools

| Feature | **gdiff** | [Hunk](https://github.com/modem-dev/hunk) | [delta](https://github.com/dandavison/delta) | [difftastic](https://github.com/Wilfred/difftastic) | [lazygit](https://github.com/jesseduffield/lazygit) | [tig](https://github.com/jonas/tig) | GitHub PR UI |
|---|:---:|:---:|:---:|:---:|:---:|:---:|:---:|
| Runtime | Go (single binary) | Bun bundle (~186 MiB) | Rust | Rust | Go | C | Browser |
| Interactive TUI + mouse | ✓ | ✓ | — (pager) | — (pager) | ✓ | ✓ | Web |
| Lazy visible-first diffing | ✓ | ✓ | — | — | Partial | Partial | Virtualized |
| Smooth momentum scrolling & text selection | ✓ | ✓ | — | — | Basic | — | Browser |
| Split / Unified / Smart layout | ✓ | ✓ | Side-by-side / Unified | Side-by-side / Inline | Unified | Unified | Split / Unified |
| Inline word-diff emphasis | ✓ (+ AST spans) | ✓ | ✓ | ✓ (AST) | Basic | — | ✓ |
| Built-in AST diff (zero external tools) | Go + JSON | — | — | ✓ (30+ langs) | — | — | — |
| C/C++/OpenCL/CUDA/Rust/Py/JS AST | ✓ (via `difft`) | — | — | ✓ | — | — | — |
| Enclosing symbol & context in AST hunks | ✓ | — | Function header | Optional | — | — | Context |
| Moved-block detection (`↪`) | ✓ | — | — | — | — | — | — |
| Live file watching | ✓ | ✓ | — | — | Manual / poll | Manual | — |
| Commits timeline + pinned raw body scroll | ✓ | — | — | — | ✓ | ✓ | Commit list |
| Diff test coverage overlay (Go / LCOV) | ✓ | — | — | — | — | — | External CI |
| Blame gutter (`B`) | ✓ | — | — | — | File view | ✓ | File view |
| Themes + live preview | 66 + Omarchy live | 65 + terminal | Many (bat) | Basic ANSI | Custom | Basic | Light / Dark |
| Ignore diff modes (trim / ws / ws+blank / fmt) | ✓ | `-w` | `-w` | AST-aware | `-w` | `-w` | Hide whitespace |
| Agent handoff (`review-pack`, Send to agent) | ✓ (ACP streaming + slash cmds) | ✓ (sessions) | — | — | — | — | Comments / API |
| Rebase-safe review-round tracking | ✓ | — | — | — | — | — | — |
| Live HTTP/WS session daemon + `--web` | ✓ | ✓ | — | — | — | — | Native |
| JS/TS plugin runtime | CLI flags only | ✓ | — | — | — | — | Actions / Apps |

**Where each tool shines:**
- Use **`delta`** or **`difft`** when you want a fast stateless pager for `git log -p`.
- Use **`lazygit`** for full interactive staging, rebasing, and branch management.
- Use **`Hunk`** when you want its Shiki/React web UI and JS/TS extension runtime.
- Use **`gdiff`** when you want a fast single binary with instant lazy diffing, AST-aware review (including OpenCL/C/C++ via `difft`), coverage + blame overlays, 66 built-in themes (65 contrast-calibrated + `mono`) with live Omarchy following, smooth scrolling, a commits timeline, and rebase-safe agent review workflows.

## Features

- **Instant lazy diffs & large-repo Git pipeline:** parallel `--raw --numstat -z` index, 4-worker visible-first patch loading, `O(log N)` prefix-sum stream layout, scroll-anchor stability when patches above the viewport load, fast-first oversized blob deferral (`git diff-tree -m` + persistent `git cat-file --batch` / `--batch-check` worker pool), `git diff-pairs -z` (Git 2.50+ with automatic fallback), `GIT_NO_LAZY_FETCH=1`, memoized commit stats cache, and single-string zero-alloc hunk parsing.
- **Live file watching:** always-on background watching with automatic reload on edits, branch switches, and index updates (`vcs/watch/watcher_linux.go`, `vcs/watch/watcher_darwin.go`).
- **Commits timeline mode (`Shift+Tab`):** left sidebar with uniform 5-line cards grouped by day with counts (`○─ Commits (N) today`), inline blue conventional-commit prefixes, `merge` badges with clickable `2 parents:` links (`--first-parent` diffs), unread tracking for incoming commits (auto-scrolls into view), local-only `↑` markers with a `Remote` divider, adaptive author name/initials and relative ages (`23h ago`), compact diffstat bars (`+13k -10k`, hidden uniformly when narrow), drag-resizable and double-click-collapsible sidebar divider (`↔`) and pinned commit header card (`↕`), LRU diff caching, parallel `HEAD` prefetch on mode switch, and a permanent 3-row agent prompt bar (`@ctx · mode · model · effort`).
- **AGY / ACP agent integration:** zero-dependency JSON-RPC 2.0 ACP client (`agent/acp`) over `agy acp --stdio` with persistent warm sessions (commit-scoped in Commits mode, shared in Diff mode), a docked full-width resizable drawer under the diff (`↕` drag handle, braille spinner + elapsed timer, collapsible `▸ Thought` preview, deduplicated `✓`/`✗` tool timeline with `×N` counts, live streaming `▌` cursor, Quiet GitHub Markdown cards with hanging bullet indent, and inline permission prompts with read-only auto-allow in `auto` mode), full slash commands & autocomplete popup (`/effort`, `/model`, `/mode`, `/agent`, `/sandbox`, `/new`, `/resume`, `/usage`, `/clear`), rune-safe cursor editing, prompt history (`↑`/`↓`), and `@file:line` / `@<short>` context chips (`Esc` cancels active turns; `Shift+Enter` opens the session picker).
- **AST structural diffing (`a`):**
  - Built-in declaration diffing (`added`, `removed`, `modified`, `signature`, `renamed`) for `.go` files and path-level structural diffing for `.json`.
  - Optional `difft` (difftastic) backend for `.c`, `.h`, `.cc`, `.cpp`, `.cu`, `.cuh`, `.cl`, `.metal`, `.rs`, `.py`, `.js`, `.jsx`, `.ts`, `.tsx`, `.nix`, `.sh`, `.toml`, and `.yaml`, with OpenCL qualifier masking (preserving comments/literals and original output text), aligned ±2 context lines, enclosing kernel/function names, and `difft`'s exact AST token change spans rendered as word-diff pills.
  - Rolling-window moved-block detection (`↪`) toggled with **`S`**.
- **Best-in-class syntax, selection & inline word diffing:** fast native lexers for Go (GitHub Dark Default palette: sky-blue exported selectors, purple declarations, default call sites), C/C++/OpenCL/CUDA/Metal/GLSL, shell heredocs with embedded language highlighting, Elixir heredoc `LexState` tracking, Markdown (rendered headings, tables, links, `<details>` blocks, sky-blue inline code/bold, and mid-fence hunk detection), and common languages (Chroma fallback), plus inline word-diff emphasis (including atomic 2-char operators and `gofmt` alignment spaces), clickable file-bar collapse chevrons (`⌄`/`›`), visible whitespace markers (`→` tabs, `·` spaces), and IntelliJ-style word-drag, line-drag, and triple-click text selection.
- **Diff test coverage & blame overlays:** parses Go `coverprofile` and LCOV (auto-discovers `cover.out`, `coverage.out`, `coverage/lcov.info`, `lcov.info`), draws green/red gutter markers on added lines, toggles with **`C`**, jumps to next uncovered line with **`U`**, and loads git blame per visible file with **`B`**.
- **66 built-in themes (65 contrast-calibrated + `mono`) + Omarchy live sync:** includes all 65 Hunk bundled themes (plus legacy aliases `graphite`, `midnight`, `paper`, `ember`, `zenburn`), `mono`, and virtual **`omarchy`** theme that reads `$XDG_STATE_HOME/omarchy/current/theme/colors.toml` and live-reloads when `theme.generation` changes. Features a scrollable **Theme** dropdown menu grouped by dark/light, live preview on arrow/wheel navigation (Esc reverts), `t`/`T` cycling, and a contrast-aware tint solver guaranteeing WCAG AA (`>= 4.5`) readability and crisp word-highlight separation (`>= 28`). Automatically keeps light themes opaque on dark terminals so dark ink is never painted over `ColorDefault`.
- **In-place hot reload & footer telemetry:** running sessions automatically reload via `syscall.Exec` when the `gdiff` binary is replaced on disk (preserving view state), and the footer displays live 8-level btop-style sparklines for `CPU`, `GPU`, `MEM`, and `NET` alongside a gradient-colored `DSK` percentage.
- **Commit review rounds & agent handoff:** stores review history in `<git-common-dir>/gdiff/reviews.json` keyed by `Change-Id` (or normalized subject) so counts survive `git rebase`. **`Send to agent`** modal (`o` / `p`) supports `←`/`→`/`Tab` mode switching (`commit`, `pointer`, `message`), clickable tabs/rows, scrolling, match highlighting, and dispatches to Omarchy, Claude, Codex, AGY, or Pi sessions.
- **Built-in profiling & diagnostics:** `--pprof <addr|1>` (exposes `/debug/pprof/` and `/debug/gdiff/metrics` on loopback), `--debug-log <path|1>`, `--cpu-profile <path>`, and `--trace <path>` (plus matching `GDIFF_*` env vars), writing active endpoints to `$XDG_STATE_HOME/gdiff/diag.url`.
- **Modern terminal integration:** Ghostty/Kitty/WezTerm/foot support for DEC-2026 synchronized output, OSC 8 clickable hyperlinks, undercurl, window titles, progress bars, inline PNG previews, smooth IntelliJ-style momentum scrolling, and mouse drag text selection.

## Keybindings

| Key | Action |
|---|---|
| `j` / `k`, `↑` / `↓` | Scroll line / step sidebar or commits cursor |
| `d` / `u`, `Space`, `PgUp` / `PgDn` | Half / full page scroll |
| `g` / `G`, `Home` / `End` | Top / bottom (respects focused sidebar/modal) |
| `]` / `[` | Next / previous hunk |
| `.` / `,` | Next / previous file |
| `}` / `{` | Next / previous note |
| `h` / `l`, `←` / `→` | Horizontal scroll (no-op in wrap mode) |
| `1` / `2` / `3` / `m` | Unified / split / smart / toggle split |
| `w` / `W` | Toggle line wrap / cycle ignore diff mode |
| `s` / `Shift+Tab` | Toggle files sidebar / commits timeline sidebar |
| `B` / `a` / `S` | Toggle blame gutter / structural AST diff / moved blocks |
| `P` / `M` / `I` | Toggle rendered markdown / hide mermaid / hide Go imports |
| `t` / `T` | Cycle theme next / previous (live preview in menu & palette) |
| `Alt+V` / `N` / `A` / `T` | Open View / Navigate / Agent / Theme menus |
| `Tab` | Cycle focus (`files/commits → diff → agent`) / switch modal tabs |
| `/` / `Ctrl-F`, `f` | Search modal / live filter file tree |
| `n` / `N` | Next / previous search match |
| `c` | Focus agent prompt bar (commits mode) / add inline note |
| `Esc` | Cancel active agent turn / dismiss popup or modal |
| `C` / `U` / `z` | Coverage overlay / next uncovered line / expand context gap |
| `y` / `Y` / `R` / `A` | Copy selection or path / copy review pack / copy rebase cmd / approve |
| `o` / `p` | Send commit / code pointer to agent session |
| `F10` / `:` / `Ctrl-P` | Menu bar / Command Palette |
| `r` / `?` / `q` / `Ctrl-C` | Refresh / help / quit (`Ctrl-C` dismisses open modal/input first) |

## Commands

| Command | Description |
|---|---|
| `gdiff diff [target] [-- <pathspec...>]` | Review working tree, revision range, `--staged`, or `--files <left> <right>` |
| `gdiff show [ref] [-- <pathspec...>]` | Review a commit with commit header card and review-round badges |
| `gdiff patch [file]` | Review a patch file or stdin diff |
| `gdiff pager` | Git pager wrapper with automatic diff detection and ANSI stripping |
| `gdiff difftool <left> <right> [path]` | Review Git difftool file pairs |
| `gdiff open [path]` | View a file or browse a directory |
| `gdiff status [--static \| --json]` | Inspect workspace and sibling worktrees |
| `gdiff log [target] [-- <pathspec...>]` | Browse commit history with review-round badges |
| `gdiff gh <pr\|commit\|compare>` | Review changes hosted on GitHub |
| `gdiff stash show [ref]` | Review a Git stash entry |
| `gdiff review-pack [ref] [--record] [--coverage <path>] [--json]` | Print commit diff + structural + coverage + rebase bundle for an agent |
| `gdiff reviews [--json]` / `approve <commit>` | List commit review rounds and branch totals / mark approved |
| `gdiff structural [ref] [--json] [--difft <old> <new>]` | Analyze Go AST symbol changes and moved blocks |
| `gdiff session <subcommand>` | Inspect or control a live session (`list`, `get`, `context`, `review`, `navigate`, `reload`, `comment`, `highlight`, `open`) |
| `gdiff daemon <serve\|status\|restart>` | Manage the local loopback session daemon |
| `gdiff markup <render\|guide>` | Preview experimental STML note markup |
| `gdiff skill <show\|path>` | Print bundled review skill docs |
| `gdiff extension <install\|list\|update\|remove>` | Manage extension packages |
| `gdiff completion <bash\|zsh>` | Generate shell completion scripts |
| `gdiff resume <session-id>` | Reopen a saved review session |
| `gdiff update [version]` / `gdiff feedback` | Update or send feedback |

Run `gdiff --help` or `gdiff <command> --help` for full flags.

## Performance

Measured on Linux (`Intel Core Ultra 7 355`):

| Metric | Result |
|---|---|
| `BenchmarkIndexPatch300Files` | **135.5 µs/op** (**1,300.8 MB/s**, 909 allocs/op) |
| `BenchmarkParseSingleFile` (20 hunks) | **18.5 µs/op** (**188.6 MB/s**, 266 allocs/op) |
| `BenchmarkComputeWordDiff` | **1.56 µs/op** (2,144 B/op, 14 allocs/op) |
| `BenchmarkDetectMovedBlocks` | **17.3 µs/op** (32.6 KB/op, 86 allocs/op) |
| Commits mode wheel scroll (`CommitsSidebarOnly`) | **350 µs/op** (**2.43× faster** than full repaint) |

## Configuration & Compatibility

`gdiff` uses the following config/state paths and environment variables:

- Config: `$XDG_CONFIG_HOME/gdiff/config.toml` (defaults to `~/.config/gdiff/config.toml`)
- Persisted UI preferences: `$XDG_STATE_HOME/gdiff/preferences.json`
- Omarchy live theme: `$XDG_STATE_HOME/omarchy/current/theme/colors.toml` (`theme = "omarchy"` or `--theme omarchy`)
- Review rounds store: `<git-common-dir>/gdiff/reviews.json`
- Diagnostics endpoint: `$XDG_STATE_HOME/gdiff/diag.url` (when `--pprof` / `GDIFF_PPROF` is enabled)
- Environment: `GDIFF_*` (e.g. `GDIFF_PPROF`, `GDIFF_DEBUG_LOG`, `GDIFF_CPU_PROFILE`, `GDIFF_TRACE`, `GDIFF_MCP_DISABLE=1`, `GDIFF_MCP_HOST`, `GDIFF_MCP_PORT`, `GDIFF_SESSION_ID`)

## Development

Seven top-level packages grouped by domain:

- `cmd/gdiff/` — CLI entrypoint, help, and subprocess contract tests (`cli_test.go`)
- `core/` — `changeset`, `config`, `diag`, `theme`, `version`
- `diff/` — unified parser, word diff, AST/difft backend, plus `coverage`, `highlight`, `search`
- `vcs/` — status/log across Git/JJ/Sapling, plus `git` (incl. `cat-file --batch` & `diff-pairs`), `gh`, `watch`, `reviewlog`
- `agent/` — `acp`, `agents`, `session`, `skills`, `stml`
- `tui/` — interactive terminal UI, plus `pager`
- `cli/` — `completion`, `extension`, `feedback`, `update`

Requires **Go 1.27+** (or install the prebuilt binary).

```bash
go vet ./...
go test -race -count=1 ./...
```

## Known Limitations

- **No JS/TS extension runtime:** extension CLI flags and `gdiff extension install|list|update|remove` work, but Go does not execute dynamic JavaScript/TypeScript plugins.
- **Optional external tools:** `difft` (for C/C++/OpenCL/CUDA/Rust/Python/JS/TS AST diffs), `jj`, and `sl` are invoked when installed on `PATH`.
- **AST comment handling:** both the Go AST and `difft` backends surface comment changes (there is no option to hide comment-only edits or pass `--ignore-comments` yet).
- **Daemon auth:** uses owner-private `0600` bearer tokens rather than Ed25519 signed grants.
- **Web view:** `--web` serves a lightweight embedded review page rather than Hunk's React/`@pierre/diffs` web app.

## License

[MIT](LICENSE)

