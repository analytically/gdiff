# gdiff

A fast, single-binary terminal diff viewer built for large changesets, AST-aware code review, GitHub Linguist noise reduction, full-commit search, and live agent-assisted workflows.

Review massive diffs instantaneously with zero-lag lazy loading, IntelliJ-grade trackpad/wheel scrolling, and flicker-free native file watching. Search 100% of a commit (including unloaded or collapsed files, historical trees, and commit history) via `/` or native **`Cmd+F`** on macOS, auto-collapse generated and vendored noise via GitHub Linguist rules, toggle structural AST diffs, overlay Go/LCOV test coverage and git blame, stream coding-agent reviews in a docked ACP drawer, and choose from **66 built-in themes** with live Omarchy sync. Modeled after [Hunk](https://github.com/modem-dev/hunk).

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

---

## Features

### 1. Instant Large-Changeset Engine & Scroll Precision
- **Visible-first lazy diffing:** Parallel `git diff --raw --numstat -z` indexing, a 4-worker patch pool prioritized to the active viewport, `O(log N)` prefix-sum stream layout, and automatic scroll-anchor preservation as upstream files finish loading.
- **Fast-first Git object pipeline:** Persistent `git cat-file --batch` / `--batch-check` pools, `git diff-tree -m` with oversized-blob deferral, `git diff-pairs -z` on Git 2.50+ (with automatic fallback), `GIT_NO_LAZY_FETCH=1`, memoized commit stats, and zero-alloc hunk parsing.
- **Desktop-grade scrolling & selection:** Direct 1:1 macOS precise trackpad scrolling paired with Monotone Cubic Hermite Spline mouse-wheel coasting, dominant-axis trackpad gesture locking, an 8× sub-cell vertical scrollbar, a top scroll-progress indicator on large commits, automatic horizontal scroll disabling when all visible code fits the pane, and word-drag / line-drag / triple-click text selection.

### 2. Full-Commit Search & Native macOS `Cmd+F` Integration
- **3-scope interactive Search modal (`/`, `Ctrl+F`):**
  - **`modified`:** Searches 100% of the active changeset or commit—commit message subject/body/author/SHA, file paths, all loaded hunks, **unloaded files** beyond the initial preload batch, and **auto-collapsed** generated/vendored files.
  - **`repo`:** Searches the full repository via `ripgrep` (working tree) or **`git grep <commit>`** (exact historical tree when viewing a past commit or range), with live syntax-highlighted code previews read straight from `git cat-file` and an inline file-peek overlay for matches outside the diff.
  - **`commits`:** Searches repository commit history by SHA prefix, `--grep` message, `--author`, and `-S` code pickaxe, jumping directly to the selected commit on `Enter`.
- **Zero-config macOS `Cmd+F` Find Pasteboard bridge:** Integrates directly with macOS's system Find Pasteboard (`NSPasteboardNameFind` / `kPasteboardFind`) used by **Ghostty 1.3+**, **iTerm2**, and **Apple Terminal.app**. Pressing **`Cmd+F`** (or **`Cmd+E`** "Use Selection for Find") live-scrolls `gdiff` across the entire commit—auto-loading unloaded files, auto-expanding collapsed files, and horizontally panning long unwrapped lines so matches appear on screen for both `gdiff` and the terminal's native Find overlay—with strict frontmost-terminal focus isolation and bidirectional `/` sync.
- **Interactive footer `find:` pill:** Displays `find: <query> (1/N) ▲ ▼ ×` in the status bar so you can click `▲`/`▼` (even while the terminal's `Cmd+F` bar holds keyboard focus), press `n`/`N` to walk matches in top-to-bottom commit order, or click the pill label to open the full 3-tab Search modal.

### 3. GitHub Linguist Classification & Diff Noise Control
- **Auto-collapse generated & vendored files (`V`):** Automatically detects and collapses lockfiles (`go.sum`, `package-lock.json`, `pnpm-lock.yaml`, `Cargo.lock`, `uv.lock`, `poetry.lock`, `flake.lock`, etc.), codegen outputs (`*.pb.go`, `*_string.go`, `*.gen.go`, `zz_generated.*.go`, `*.g.dart`, `*.min.js`, source maps, `__snapshots__/*.snap`), machine-generated file headers (`// Code generated ... DO NOT EDIT.`, `@generated`), and vendored trees (`vendor/`, `third_party/`, `node_modules/`, Gradle/Maven wrappers) with `gen` and `vendor` badges—while auto-expanding whenever jumped to from search or the sidebar.
- **`.gitattributes` & content heuristics:** Honors root `.gitattributes` and `.git/info/attributes` (including linked worktrees and `**` globs) for `linguist-generated`, `linguist-vendored`, and `linguist-language=...`, plus Vim/Emacs modelines, polyglot shebangs (`#!/usr/bin/env -S uv run`, `go run`, `cargo -Zscript`, `npx tsx`, `#!nix-shell -i`), and content disambiguation for ambiguous extensions (`.m` Obj-C vs. MATLAB, `.v` SystemVerilog vs. Coq, `.sass` CSS vs. NVIDIA GPU SASS, `.pl` Perl vs. Prolog, `.mod` Go module vs. AMPL/Modula).
- **One-key noise filters:** Hide Go `import (...)` churn (**`I`**), collapse Mermaid diagram diffs (**`M`**), fuse single-line context gaps automatically, expand full file context (**`z`**), and cycle whitespace/formatting ignore modes (**`W`**).

### 4. 27 Zero-Regex SOTA Highlighters, Rendered Markdown & Word Diffs
- **27 native hand-tuned lexers + Chroma v3 fallback:** Zero-backtracking scanners (no `regexp2` runtime overhead) for **Go** (semantic declaration, type, struct-field, and selector coloring across every theme), **`go.mod`/`go.sum`**, **C/C++/CUDA/OpenCL/Metal/GLSL**, **Rust**, **Python**, **JS/TS/JSX/TSX**, **Java**, **Kotlin**, **Swift**, **Zig**, **Ruby**, **SQL**, **Shell** (with embedded-language heredoc highlighting), **Nix**, **HTML/Vue/Svelte**, **CSS/SCSS/Indented `.sass`**, **HCL/Terraform**, **Protobuf**, **Dockerfile**, **YAML**, **TOML**, **JSON/JSONC**, **Assembly**, **NVIDIA PTX/SASS**, **`.gitignore`**, **`.gitattributes`**, and **Markdown**, backed by **Chroma v3** for 250+ additional languages.
- **Rich Markdown & inline word diffs (`P`):** Renders Markdown headings, aligned tables (including deleted rows and context gaps), alerts, links, `<details>` blocks, inline code, and mid-fence code blocks, paired with token-aware inline word-diff emphasis (atomic multi-char operators and `gofmt` alignment spaces) and optional visible whitespace markers (`→` tabs, `·` spaces).

### 5. Structural AST Diffs (`a`) & Moved-Block Detection (`S`)
- **Zero-dependency Go & JSON AST engine:** Built-in declaration-level diffing (`added`, `removed`, `modified`, `signature`, `renamed` via canonical AST body hashing) for `.go` and path-level structural diffing for `.json`.
- **17+ languages via `difft` (difftastic):** Bundled in release archives for C, C++, OpenCL, CUDA, Metal, Rust, Python, JS/TS, Nix, Shell, TOML, and YAML—rendering enclosing function/kernel names, aligned ±2 context lines, OpenCL qualifier masking, and exact AST token change spans as word-diff pills.
- **Optional comment filtering (`--ignore-comments`):** Suppresses comment-only edits across both the built-in Go AST engine (doc, inline, trailing, and multiline `/* … */` comments while preserving string/raw literals) and `difft --ignore-comments`, toggled live via **View → Ignore AST comments** or `ignore_comments = true` in `config.toml`.
- **Moved-block detection (`S`):** Highlights relocated code blocks with `↪` origin/destination cross-references.

### 6. Commits Timeline & Rebase-Safe Review Rounds (`Shift+Tab`)
- **Split commit browser:** Uniform 5-line commit cards grouped by day (`○─ Commits (N) today`) with conventional-commit prefix coloring, `merge` badges and clickable parent links (`--first-parent` diffs), unread commit tracking, local-only `↑` markers above a `Remote` divider, adaptive author names/initials, compact diffstats, LRU commit diff caching, and drag-resizable / double-click-collapsible dividers for both the sidebar (`↔`) and pinned commit message card (`↕`).
- **Rebase-safe review tracking:** Stores review rounds and approvals (`A`) in `<git-common-dir>/gdiff/reviews.json` keyed by `Change-Id` or normalized subject so round counts survive `git rebase` and `git commit --amend`.

### 7. Live Coding-Agent Streaming Drawer (AGY / ACP)
- **Built-in ACP client (`agy acp --stdio`):** Persistent warm agent sessions (commit-scoped in Commits mode, shared in Diff mode) rendered in a resizable docked drawer with a live braille spinner, elapsed timer, collapsible `▸ Thought` reasoning preview, deduplicated `✓`/`✗` tool-call timeline (`×N`), streaming Markdown cards, and inline permission prompts.
- **Slash commands & agent handoff:** Full autocomplete popup (`/effort`, `/model`, `/mode`, `/agent`, `/sandbox`, `/new`, `/resume`, `/usage`, `/clear`), `@file:line` and `@<short-sha>` context chips, `gdiff review-pack`, and **`Send to agent`** (`o` commit / `p` code pointer) supporting AGY, Claude, Codex, Omarchy, and Pi sessions.

### 8. Test Coverage (`C`), Git Blame (`B`) & Diagnostics
- **Diff coverage overlay (`C`, `U`):** Auto-discovers Go `coverprofile` (`cover.out`, `coverage.out`) and LCOV (`lcov.info`, `coverage/lcov.info`), paints green/red gutter markers on added lines, reports diff coverage percentage in the footer, and jumps straight to the next uncovered added line with **`U`**.
- **Per-file git blame (`B`):** Lazy-loads old/new blame annotations per visible file with click-to-highlight author runs.
- **Flicker-free native file watching & hot reload:** Native macOS FSEvents and Linux `inotify` watchers distinguish `.git/index` touches from `HEAD`/`refs` updates (including linked-worktree common git dirs), ignore transient editor swap/probe files (`.swp`, `.swpx`, `___jb_tmp___`, `.#`), coalesce refreshes without footer progress blips, and hot-reload the running TUI in place via `syscall.Exec` when the `gdiff` binary is updated on disk.
- **66 themes, live Omarchy sync & modern terminal protocols:** 65 WCAG AA contrast-calibrated dark/light themes + `mono` + live **`omarchy`** desktop theme tracking, live hover/arrow theme preview, btop-style `CPU`/`GPU`/`MEM`/`NET`/`DSK` footer telemetry, DEC-2026 synchronized frames, OSC 8 hyperlinks, OSC 9;4 window progress bars, OSC 22 pointer cursors, undercurls, and Kitty inline PNG graphics.

---

## Install

```bash
curl -fsSL https://raw.githubusercontent.com/analytically/gdiff/main/install.sh | sh
```

*(Downloads the latest release for Linux/macOS (`amd64`/`arm64`), verifies its SHA-256 checksum, and installs to `~/.local/bin`. Override with `GDIFF_VERSION=v1.2.0` or `GDIFF_INSTALL_DIR=/usr/local/bin`.)*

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
# macOS / Linux (Homebrew)
brew install difftastic
# Arch Linux
sudo pacman -S difftastic
# Debian / Ubuntu (trixie / 24.10+)
sudo apt install difftastic
# Fedora
sudo dnf install difftastic
# Cargo (any platform)
cargo install --locked difftastic
```

## Quick Start

```bash
# Launch interactive viewer (working-tree diff when dirty, or commits timeline when clean)
gdiff

# Compare against a branch, remote ref, tag, range, or commit SHA directly
gdiff origin/main
gdiff origin/main..HEAD
gdiff 0d59e1cf0a

# Filter paths or exclude untracked files
gdiff diff origin/main --exclude-untracked -- . ':!*_test.go'

# Review staged changes or compare two concrete files
gdiff diff --staged
gdiff diff --files before.ts after.ts

# Review a commit with pinned commit message, Linguist noise collapsing, and review-round badges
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
| Smooth trackpad/wheel scrolling & selection | ✓ | ✓ | — | — | Basic | — | Browser |
| Split / Unified / Smart layout | ✓ | ✓ | Side-by-side / Unified | Side-by-side / Inline | Unified | Unified | Split / Unified |
| Full-commit, historical tree & history search | ✓ (`/` + macOS `Cmd+F`) | Basic | Pager `less` | — | Basic | Basic | ✓ |
| GitHub Linguist generated/vendored collapse | ✓ (`.gitattributes` + `V`) | — | — | — | — | — | ✓ |
| Native highlighters | 27 zero-regex + Chroma v3 | Shiki | syntect (bat) | tree-sitter | Chroma | Basic | Linguist / tree-sitter |
| Inline word-diff emphasis | ✓ (+ AST spans) | ✓ | ✓ | ✓ (AST) | Basic | — | ✓ |
| Built-in AST diff (zero external tools) | Go + JSON | — | — | ✓ (30+ langs) | — | — | — |
| C/C++/OpenCL/CUDA/Rust/Py/JS AST | ✓ (via `difft`) | — | — | ✓ | — | — | — |
| Moved-block detection (`↪`) | ✓ | — | — | — | — | — | — |
| Native flicker-free file watching | ✓ (FSEvents / `inotify`) | ✓ | — | — | Manual / poll | Manual | — |
| Commits timeline + pinned body scroll | ✓ | — | — | — | ✓ | ✓ | Commit list |
| Diff test coverage overlay (Go / LCOV) | ✓ | — | — | — | — | — | External CI |
| Blame gutter (`B`) | ✓ | — | — | — | File view | ✓ | File view |
| Themes + live preview | 66 + Omarchy live | 65 + terminal | Many (bat) | Basic ANSI | Custom | Basic | Light / Dark |
| Agent integration (`review-pack`, ACP) | ✓ (ACP streaming + slash cmds) | ✓ (sessions) | — | — | — | — | Comments / API |
| Rebase-safe review-round tracking | ✓ | — | — | — | — | — | — |
| Live HTTP/WS session daemon + `--web` | ✓ | ✓ | — | — | — | — | Native |

**Where each tool shines:**
- Use **`delta`** or **`difft`** when you want a fast stateless pager for `git log -p`.
- Use **`lazygit`** for full interactive staging, rebasing, and branch management.
- Use **`Hunk`** when you want its Shiki/React web UI and JS/TS extension runtime.
- Use **`gdiff`** when you want a fast single binary with instant lazy diffing, full-commit `/` and macOS `Cmd+F` search, GitHub Linguist generated/vendored noise collapsing, 27 zero-regex SOTA syntax highlighters, AST-aware review, coverage + blame overlays, 66 themes with live Omarchy sync, a commits timeline, and live agent review workflows.

## Keybindings

| Key | Action |
|---|---|
| `j` / `k`, `↑` / `↓` | Scroll line / step sidebar or commits cursor |
| `d` / `u`, `Space`, `PgUp` / `PgDn` | Half / full page scroll |
| `g` / `G`, `Home` / `End` | Top / bottom (respects focused sidebar/modal) |
| `]` / `[` | Next / previous hunk |
| `.` / `,` | Next / previous file |
| `}` / `{` | Next / previous note |
| `h` / `l`, `←` / `→` | Horizontal scroll (auto-disabled when code fits viewport) |
| `1` / `2` / `3` / `m` | Unified / split / smart / toggle split |
| `w` / `W` | Toggle line wrap / cycle ignore diff mode |
| `s` / `Shift+Tab` | Toggle files sidebar / commits timeline sidebar |
| `/`, `Ctrl-F`, `Cmd-F` (macOS) | Search active commit, historical repo tree, or commit history |
| `n` / `N`, `Cmd-G` / `Cmd-Shift-G` | Next / previous search match across the entire commit |
| `f` | Live filter file tree or commits list |
| `V` | Toggle auto-collapse of generated, lockfile, and vendored diffs |
| `B` / `a` / `S` | Toggle blame gutter / structural AST diff / moved blocks |
| `P` / `M` / `I` | Toggle rendered Markdown / hide Mermaid / hide Go imports |
| `C` / `U` / `z` | Coverage overlay / next uncovered line / expand context gap |
| `t` / `T` | Cycle theme next / previous (live preview in menu & palette) |
| `Alt+V` / `N` / `A` / `T` | Open View / Navigate / Agent / Theme menus |
| `Tab` | Cycle focus (`files/commits → diff → agent`) / switch modal scopes |
| `c` | Focus agent prompt bar (commits mode) / add inline note |
| `Esc` | Cancel active agent turn / clear active search / dismiss popup |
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
| `gdiff structural [ref] [--ignore-comments] [--json] [--difft <old> <new>]` | Analyze Go AST symbol changes and moved blocks |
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
- Environment: `GDIFF_*` (e.g. `GDIFF_PPROF`, `GDIFF_DEBUG_LOG`, `GDIFF_CPU_PROFILE`, `GDIFF_TRACE`, `GDIFF_NO_FIND_PASTEBOARD=1`, `GDIFF_MCP_DISABLE=1`, `GDIFF_MCP_HOST`, `GDIFF_MCP_PORT`, `GDIFF_SESSION_ID`)

## Development

Seven top-level packages grouped by domain:

- `cmd/gdiff/` — CLI entrypoint, help, and subprocess contract tests (`cli_test.go`)
- `core/` — `changeset`, `config`, `diag`, `linguist`, `theme`, `version`
- `diff/` — unified parser, word diff, AST/difft backend, plus `coverage`, `highlight` (27 zero-regex lexers + Chroma v3), `proofs`, `search`
- `vcs/` — status/log across Git/JJ/Sapling, plus `git` (incl. `cat-file --batch` & `diff-pairs`), `gh`, `watch`, `reviewlog`
- `agent/` — `acp`, `agents`, `session`, `skills`, `stml`
- `tui/` — interactive terminal UI, macOS Find Pasteboard bridge, plus `pager`
- `cli/` — `completion`, `extension`, `feedback`, `update`

Requires **Go 1.27+** (or install the prebuilt binary).

```bash
go vet ./...
go test -race -count=1 ./...
```

## Known Limitations

- **No JS/TS extension runtime:** extension CLI flags and `gdiff extension install|list|update|remove` work, but Go does not execute dynamic JavaScript/TypeScript plugins.
- **Optional external tools:** `difft` (for C/C++/OpenCL/CUDA/Rust/Python/JS/TS AST diffs), `jj`, and `sl` are invoked when installed on `PATH`.
- **Daemon auth:** uses owner-private `0600` bearer tokens rather than Ed25519 signed grants.
- **Web view:** `--web` serves a lightweight embedded review page rather than Hunk's React/`@pierre/diffs` web app.

## License

[MIT](LICENSE)
