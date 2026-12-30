# gdiff

A fast, single-binary terminal diff viewer built for large changesets, AST-aware code review, generated-file noise reduction, full-commit search, and live agent-assisted workflows.

Review massive diffs instantaneously with zero-lag lazy loading, IntelliJ-grade trackpad/wheel scrolling, and flicker-free native file watching. Search 100% of a commit (including unloaded or collapsed files, historical trees, and commit history) via `/` or native **`Cmd+F`** on macOS, auto-collapse generated, lockfile, and vendored noise, toggle structural AST diffs, overlay Go/LCOV test coverage and git blame, stream coding-agent reviews in a docked ACP drawer, and choose from **66 built-in themes** with live Omarchy sync. Modeled after [Hunk](https://github.com/modem-dev/hunk).

### Split Diff & Coverage Overlay — `caddyserver/caddy`

![gdiff split diff mode with Go test coverage overlay on caddyserver/caddy](docs/screenshot-diff.png)

### Commit Timeline Mode (`Shift+Tab`) — `vitejs/vite`

![gdiff commit timeline mode browsing vitejs/vite conventional commits](docs/screenshot-commit.png)

### AST Structural Diff Mode (`a`) — `golang/go`

![gdiff AST structural diff mode with signature and declaration banners on golang/go](docs/screenshot-ast.png)

### Agent Streaming Drawer (AGY / ACP Integration) — `redis/redis`

![gdiff docked AGY agent drawer reviewing redis/redis failover timing](docs/screenshot-agent.png)

### Agent Slash Commands & Context Selection — `tokio-rs/tokio`

![gdiff agent prompt box with /effort autocomplete and @file:line selection on tokio-rs/tokio](docs/screenshot-agent-slash.png)

---

## Features

### 1. Instant Large-Changeset Engine & Smooth Scrolling
- **Viewport-first lazy diffing:** Streams visible files first over persistent `git cat-file` pools and `git diff-pairs`, keeping thousand-file changesets instant while preserving your scroll anchor.
- **Desktop-grade scrolling & selection:** 1:1 macOS trackpad scrolling, smooth wheel coasting, dominant-axis gesture lock, top scroll-progress bar, and word/line/triple-click selection.

### 2. Full-Commit Search & Native macOS `Cmd+F`
- **3-scope Search modal (`/`, `Ctrl+F`):** Search **`modified`** (commit message, paths, loaded & unloaded files, and collapsed files), **`repo`** (`ripgrep` or historical `git grep <commit>` with inline peek), and **`commits`** (SHA, message, author, `-S` pickaxe).
- **Native macOS `Cmd+F` bridge:** Syncs with the system Find Pasteboard (Ghostty 1.3+, iTerm2, Terminal.app) to auto-load, auto-expand, and pan to matches across the entire commit, paired with a clickable footer `find:` pill.

### 3. Generated & Vendored Noise Control
- **Auto-collapse generated & vendored diffs (`V`):** Collapses lockfiles, codegen outputs, and vendored directories with `gen`/`vendor` badges, honoring `.gitattributes` overrides, shebangs, and modelines.
- **One-key filters:** Hide Go `import` blocks (`I`), collapse Mermaid diagrams (`M`), expand full file context (`z`), and cycle whitespace/formatting ignore modes (`W`).

### 4. 29 Native Highlighters, Rendered Markdown & PDF Preview
- **Zero-regex syntax highlighting:** 29 hand-tuned linear-time lexers with cross-line state tracking (semantic Go, C/C++/CUDA/OpenCL/Metal, Rust, Python, JS/TS/TSX, Java/Kotlin, Scala 2/3.10, Swift, Zig, Blood, Ruby, SQL, HTML/Vue/Svelte/CSS, Shell heredocs, Nix, HCL, Protobuf, Dockerfile, Markdown/JSON/YAML/TOML/`go.mod`, ASM, PTX/SASS) plus Chroma v3 for 250+ languages.
- **Markdown, word diffs (`P`) & documents:** Styled Markdown headings, alerts, code fences, and aligned tables (including deleted rows), token-aware word-diff emphasis, inline PNG previews, and one-click PDF opening (`Enter`) without raw binary noise.

### 5. Structural AST Diffs (`a`) & Moved Blocks (`S`)
- **Built-in Go/JSON AST + 17+ languages via `difft`:** Zero-dependency declaration diffing (`added`, `removed`, `modified`, `signature`, `renamed`) for Go and JSON, plus bundled `difftastic` support for C/C++/OpenCL/CUDA, Rust, Python, JS/TS, Nix, Shell, TOML, and YAML.
- **Comment filtering & moved blocks:** `--ignore-comments` (**View → Ignore AST comments**) hides comment-only edits across Go AST and `difft`; **`S`** flags relocated code blocks (`↪`).

### 6. Commits Timeline & Rebase-Safe Review Rounds (`Shift+Tab`)
- **Split commit browser:** Day-grouped commit cards with conventional-commit coloring, merge/parent links, unread and unpushed (`↑`) markers, compact diffstats, and drag-resizable sidebar/header panes.
- **Rebase-safe review tracking:** Persists review rounds and approvals (`A`) by `Change-Id` or subject across `git rebase` and `git commit --amend`.

### 7. Live Coding-Agent Drawer, Coverage (`C`) & Blame (`B`)
- **Docked ACP agent drawer:** Streams `agy acp --stdio` reasoning, tool timelines, and Markdown responses with slash-command autocomplete, `@file:line` chips, `review-pack`, and session handoff (`o`/`p` to AGY, Claude, Codex, Omarchy, Pi).
- **Overlays, watching & 66 themes:** Go/LCOV diff coverage (`C`, `U` next uncovered), lazy git blame (`B`), flicker-free FSEvents/`inotify` watching with binary hot-reload, and 66 WCAG-calibrated themes with live Omarchy sync.

---

## Install

```bash
curl -fsSL https://raw.githubusercontent.com/analytically/gdiff/main/install.sh | sh
```

*(Downloads the latest release archive including `gdiff` and bundled `gdiff-difft` for Linux/macOS (`amd64`/`arm64`), verifies its SHA-256 checksum, and installs to `~/.local/bin`. Override with `GDIFF_VERSION=v1.2.1` or `GDIFF_INSTALL_DIR=/usr/local/bin`.)*

Native Linux packages (`.deb`, `.rpm`, Arch `.pkg.tar.zst` with shell completions and `/usr/lib/gdiff/difft`) and Windows `amd64` `.zip` archives are also available on [GitHub Releases](https://github.com/analytically/gdiff/releases/latest).

Or with Go:

```bash
go install github.com/analytically/gdiff/cmd/gdiff@latest
```

Or build from source (requires **Go 1.27+**, with `cgo` on macOS for native FSEvents watching and the `Cmd+F` Find Pasteboard bridge):

```bash
go build -trimpath -ldflags="-s -w" -o gdiff ./cmd/gdiff
```

Optional shell completions (pre-installed by the `.deb`/`.rpm`/Arch packages):

```bash
gdiff completion bash > ~/.local/share/bash-completion/completions/gdiff
gdiff completion zsh  > ~/.zsh/completions/_gdiff
```

Note on `difftastic`: release archives and Linux packages already bundle [difftastic](https://github.com/Wilfred/difftastic) privately (`gdiff-difft` / `/usr/lib/gdiff/difft`) so AST structural diffs for C, C++, OpenCL, CUDA, Rust, Python, JS/TS, Nix, Shell, TOML, and YAML work out of the box without shadowing a system `difft`. Only source builds (`go install` / `go build`) need `difft` installed separately (`brew install difftastic`, `pacman -S difftastic`, `apt install difftastic`, `dnf install difftastic`, or `cargo install --locked difftastic`).

## Quick Start

```bash
# Review working-tree changes, or use --commits to browse history
gdiff diff
gdiff --commits

# Shorthand for branches, remote refs, ranges, or commit SHAs
gdiff origin/main
gdiff origin/main...HEAD
gdiff a0f022b238

# Filter paths, review staged changes, or compare two concrete files
gdiff diff origin/main --exclude-untracked -- . ':!*_test.go'
gdiff diff --staged
gdiff diff --files before.ts after.ts

# Review a commit or enable AST structural diffing while hiding comment-only edits
gdiff show HEAD
gdiff show HEAD --structural --ignore-comments

# CLI AST symbol diff + moved-block report (JSON or Markdown)
gdiff structural HEAD --ignore-comments
gdiff structural HEAD --json

# Build an agent review pack or hand off directly to an active agent session
gdiff review-pack HEAD --record
gdiff send --list
gdiff send --to agy --session "$SESSION_ID" --commit HEAD "Check failover timeout edge cases"

# Track rebase-safe review rounds across branches and mark a commit approved
gdiff reviews
gdiff reviews approve HEAD

# Pipe unified diffs straight into gdiff or use as a Git pager
git diff | gdiff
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
| Generated / vendored auto-collapse | ✓ (`.gitattributes` + `V`) | — | — | — | — | — | ✓ |
| Native highlighters | 29 zero-regex + Chroma v3 | Shiki | syntect (bat) | tree-sitter | Chroma | Basic | Linguist / tree-sitter |
| Inline word-diff emphasis | ✓ (+ AST spans) | ✓ | ✓ | ✓ (AST) | Basic | — | ✓ |
| Built-in AST diff (zero external tools) | Go + JSON | — | — | ✓ (30+ langs) | — | — | — |
| C/C++/OpenCL/CUDA/Rust/Py/JS AST | ✓ (bundled `difft`, `--ignore-comments`) | — | — | ✓ | — | — | — |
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
- Use **`gdiff`** when you want a fast single binary with instant lazy diffing, full-commit `/` and macOS `Cmd+F` search, generated/vendored noise collapsing, 29 zero-regex SOTA syntax highlighters, AST-aware review, coverage + blame overlays, 66 themes with live Omarchy sync, a commits timeline, and live agent review workflows.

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
| `gdiff diff [target] [-- <pathspec...>]` | Review working tree, revision range, `--staged`, or `--files <left> <right>` (shorthand: `gdiff <ref\|range>`) |
| `gdiff show [ref] [-- <pathspec...>]` | Review a commit with commit header card and review-round badges (shorthand: `gdiff <commit-sha>`) |
| `gdiff patch [file]` | Review a patch file or stdin diff (`git diff \| gdiff` also works directly) |
| `gdiff pager` | Git pager wrapper with automatic diff detection and ANSI stripping |
| `gdiff difftool <left> <right> [path]` | Review Git difftool file pairs |
| `gdiff open [path]` | View a file or browse a directory |
| `gdiff status [--static \| --summary \| --json]` | Inspect workspace and sibling worktrees |
| `gdiff log [target] [-- <pathspec...>]` | Browse commit history with review-round badges |
| `gdiff gh <pr\|commit\|compare>` | Review changes hosted on GitHub |
| `gdiff stash show [ref]` | Review a Git stash entry |
| `gdiff review-pack [ref] [--record] [--coverage <path>] [--json]` | Print commit diff + structural + coverage + rebase bundle for an agent |
| `gdiff send [--list \| --to <agent>]` | Discover local AGY/Claude/Codex/Omarchy/Pi sessions or send a commit, pointer, or prompt |
| `gdiff reviews [--json]` / `approve <commit>` | List commit review rounds and branch totals / mark approved |
| `gdiff structural [ref] [--ignore-comments] [--json] [--difft <old> <new>]` | Analyze Go AST symbol changes and moved blocks |
| `gdiff session <subcommand>` | Inspect or control a live session (`list`, `get`, `context`, `review`, `navigate`, `reload`, `comment`, `highlight`, `open`) |
| `gdiff daemon <serve\|status\|restart>` | Manage the local loopback session daemon |
| `gdiff markup <render\|guide>` | Preview experimental STML note markup |
| `gdiff skill <show\|path>` | Print bundled review skill docs |
| `gdiff extension <install\|list\|update\|remove>` | Manage extension packages |
| `gdiff completion <bash\|zsh>` | Generate shell completion scripts |
| `gdiff resume <session-id>` | Reopen a saved review session |
| `gdiff update [version]` / `gdiff feedback` | Check releases, upgrade with Homebrew, or preview feedback with `--dry-run` |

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
- `diff/` — unified parser, word diff, AST/difft backend, plus `coverage`, `highlight` (29 zero-regex lexers + Chroma v3), `proofs`, `search`
- `vcs/` — status/log across Git/JJ/Sapling, plus `git` (incl. `cat-file --batch` & `diff-pairs`), `gh`, `watch`, `reviewlog`
- `agent/` — `acp`, `agents`, `session`, `skills`, `stml`
- `tui/` — interactive terminal UI, macOS Find Pasteboard bridge, plus `pager`
- `cli/` — `completion`, `extension`, `feedback`, `update`

Requires **Go 1.27+** (or install the prebuilt binary).

```bash
go vet ./...
golangci-lint run ./...
go test -race -count=1 ./...
```

## Known Limitations

- **No JS/TS extension runtime:** `gdiff extension install|list|update|remove` work, but Go does not execute dynamic JavaScript/TypeScript plugins.
- **Optional external tools:** prebuilt releases bundle `gdiff-difft`; source builds look up `difft` on `PATH` for non-Go/JSON AST diffs, and `rg`, `jj`, and `sl` are used when installed.
- **Daemon auth:** uses owner-private `0600` bearer tokens rather than Ed25519 signed grants.
- **Web view:** `--web` serves a lightweight embedded review page rather than Hunk's React/`@pierre/diffs` web app.

## License

[MIT](LICENSE)
