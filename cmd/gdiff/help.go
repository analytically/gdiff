package main

import (
	"fmt"
	"io"
)

func printRootHelp(w io.Writer) {
	_, _ = fmt.Fprint(w, `Usage: gdiff <command> [options]

Desktop-inspired terminal diff viewer for agent-authored changesets.

Commands:
  gdiff open [path]                       view a file or browse a directory
  gdiff diff [target] [-- <pathspec...>]   review working tree changes or compare against a target
  gdiff <target|range>                     shorthand for gdiff diff <target|range> (e.g. gdiff origin/main)
  gdiff <commit-sha>                       shorthand for gdiff show <commit-sha>
  gdiff diff <from> <to>                   compare two revisions
  gdiff diff --staged [-- <pathspec...>]   review staged changes
  gdiff diff --files <left> <right>        compare two concrete files
  gdiff show [target] [-- <pathspec...>]   review the last commit or a given target
  gdiff status [--static | --json]          inspect this workspace and sibling worktrees
  gdiff log [target] [-- <pathspec...>]    browse repository history
  gdiff gh <pr|commit|compare>             review changes hosted on GitHub
  gdiff stash show [ref]                   review a stash entry (git only)
  gdiff patch [file]                       review a patch file or stdin
  gdiff resume <session-id>                reopen a review saved for a terminal restart
  gdiff pager                              general Git pager wrapper with diff detection
  gdiff difftool <left> <right> [path]     review Git difftool file pairs
  gdiff review-pack [ref] [--record]       print commit diff + rebase bundle for an agent
  gdiff reviews [approve <commit>]         list commit review rounds and branch totals
  gdiff structural [ref] [--difft <a b>]   analyze Go AST changes and moved blocks
  gdiff send [--list | --to <agent>]       send a commit, pointer, or message to an agent session
  gdiff session <subcommand>               inspect or control a live gdiff session
  gdiff markup render (<file> | -)         preview experimental STML note markup
  gdiff markup guide                       print the experimental STML authoring guide
  gdiff skill show [name]                  print a bundled skill
  gdiff skill path [name]                  print a bundled skill path
  gdiff extension <subcommand>             install and manage shared extensions
  gdiff update [version]                   update gdiff with the package manager that installed it
  gdiff feedback [message...]              send feedback, after confirming it
  gdiff completion <bash|zsh>              print a shell completion script
  gdiff daemon serve                       run the local gdiff session daemon
  gdiff daemon status                      report the daemon's build and attached windows
  gdiff daemon restart                     replace the daemon with one from this gdiff build

Global options:
  -h, --help                              show help
  -v, --version                           show version
  --experimental                          enable experimental review features (currently STML)

Common review options:
  --mode <mode>                           layout mode: auto, split, unified
  --web                                   serve this review in the browser instead of the terminal
  --no-open                               with --web, print the review URL without opening a browser
  --agent-context <path>                  JSON sidecar with agent rationale
  --pager                                 use pager-style chrome
  --line-numbers / --no-line-numbers      show or hide line numbers
  -x, --tab-width <columns>                tab stop width: 1-16 (default: 4)
  --file-gap <rows>                       file separator rows, including ─: 0-8 (default: 1)
  --hunk-gap <rows>                       blank rows before later hunks: 0-8 (default: 0)
  --wrap / --no-wrap                      wrap or truncate long diff lines
  --hunk-headers / --no-hunk-headers      show or hide hunk metadata rows
  --sidebar / --no-sidebar                show or hide files pane by default
  --agent-notes / --no-agent-notes        show or hide agent notes by default
  --transparent-bg / --no-transparent-bg  let terminal background show through gdiff surfaces
  --theme <theme>                         named theme override
  --extension <path>                      load an extension entry file or directory (repeatable)
  --no-extensions                         disable user extensions for this run
  --disable-extension <id>                disable one extension for this run (repeatable)
  --enable-extension <id>                 re-enable one extension for this run (repeatable)

Git diff options:
  --staged, --cached                      review staged changes
  --exclude-untracked                     hide untracked files in working tree reviews

Notes:
  Run `+"`gdiff <command> --help`"+` for command-specific syntax and options.
  "target" refers to a generic set of changes; it can be a ref (git) or revset (jj)
`)
}

func printOpenHelp(w io.Writer) {
	_, _ = fmt.Fprint(w, `Usage: open [options] [path]

view a complete file or browse a directory

Arguments:
  path                       file or directory (default: ".")

Options:
  --theme <theme>            named theme override
  --line-numbers             show line numbers
  --no-line-numbers          hide line numbers
  --sidebar                  show the directory tree
  --no-sidebar               hide the directory tree
  --wrap                     wrap long document lines
  --no-wrap                  keep long document lines on one row
  -x, --tab-width <columns>  tab stop width: 1-16
  -h, --help                 display help for command
`)
}

func printDiffHelp(w io.Writer) {
	fmt.Fprint(w, `Usage: diff [options] [targets...]

review diffs or compare two concrete files

Options:
  --mode <mode>                 layout mode: auto, split, unified
  --cursor-line <style>         current-line marker: row, number, off
  --theme <theme>               named theme override
  --agent-context <path>        JSON sidecar with agent rationale
  --pager                       use pager-style chrome
  --experimental                enable experimental features (currently STML)
  --line-numbers                show line numbers
  --no-line-numbers             hide line numbers
  -x, --tab-width <columns>     tab stop width: 1-16
  --file-gap <rows>             file separator rows, including the ─ rule: 0-8
  --hunk-gap <rows>             blank rows before each later hunk: 0-8
  --wheel-scroll-lines <lines>  rows per wheel event: auto or 1-10
  --scroll-off <rows>           rows the current line keeps clear of the viewport edge: 0-40
  --wrap                        wrap long diff lines
  --no-wrap                     truncate long diff lines to one row
  --hunk-headers                show hunk metadata rows
  --no-hunk-headers             hide hunk metadata rows
  --hide-mermaid                collapse fenced mermaid diagrams in Markdown diffs
  --no-hide-mermaid             show fenced mermaid diagrams in Markdown diffs
  --hide-go-imports             collapse import blocks in Go diffs
  --no-hide-go-imports          show import blocks in Go diffs
  --collapse-generated          auto-collapse generated, lockfile, and vendored diffs
  --no-collapse-generated       expand generated, lockfile, and vendored diffs by default
  --structural                  enable AST structural diffing for supported languages
  --no-structural               disable AST structural diffing
  --ignore-comments             ignore comment-only changes in AST structural diffs
  --no-ignore-comments          show comment changes in AST structural diffs
  --render-markdown             render Markdown diffs as styled prose
  --no-render-markdown          show raw Markdown syntax in diffs
  --ignore-whitespace           ignore whitespace-only changes (git diff -w)
  --ignore-all-space            alias for --ignore-whitespace
  --no-ignore-whitespace        show whitespace-only changes
  --coverage <path>             overlay Go coverprofile or LCOV coverage
  --no-coverage                 disable automatic coverage discovery
  --sidebar                     show files pane
  --no-sidebar                  hide files pane
  --agent-notes                 show agent notes by default
  --no-agent-notes              hide agent notes by default
  --transparent-bg              let terminal background show through gdiff surfaces
  --no-transparent-bg           paint gdiff surfaces with the active theme
  --extension <path>            load an extension entry file or directory (repeatable)
  --no-extensions               disable user extensions for this run
  --disable-extension <id>      disable one bundled or user extension for this run (repeatable)
  --enable-extension <id>       re-enable one extension for this run (repeatable)
  --files <paths...>            compare exactly two concrete files: --files <left> <right>
  --staged                      show staged changes instead of the working tree
  --cached                      alias for --staged
  --exclude-untracked           exclude untracked files from working tree reviews
  --web                         serve this review in the browser instead of the terminal
  --no-open                     with --web, print the review URL without opening a browser
  -h, --help                    display help for command
`)
}

func printShowHelp(w io.Writer) {
	fmt.Fprint(w, `Usage: show [options] [ref]

review the last commit or a given ref

Options:
  --mode <mode>                 layout mode: auto, split, unified
  --cursor-line <style>         current-line marker: row, number, off
  --theme <theme>               named theme override
  --agent-context <path>        JSON sidecar with agent rationale
  --pager                       use pager-style chrome
  --experimental                enable experimental features (currently STML)
  --line-numbers                show line numbers
  --no-line-numbers             hide line numbers
  -x, --tab-width <columns>     tab stop width: 1-16
  --file-gap <rows>             file separator rows, including the ─ rule: 0-8
  --hunk-gap <rows>             blank rows before each later hunk: 0-8
  --wheel-scroll-lines <lines>  rows per wheel event: auto or 1-10
  --scroll-off <rows>           rows the current line keeps clear of the viewport edge: 0-40
  --wrap                        wrap long diff lines
  --no-wrap                     truncate long diff lines to one row
  --hunk-headers                show hunk metadata rows
  --no-hunk-headers             hide hunk metadata rows
  --hide-mermaid                collapse fenced mermaid diagrams in Markdown diffs
  --no-hide-mermaid             show fenced mermaid diagrams in Markdown diffs
  --hide-go-imports             collapse import blocks in Go diffs
  --no-hide-go-imports          show import blocks in Go diffs
  --collapse-generated          auto-collapse generated, lockfile, and vendored diffs
  --no-collapse-generated       expand generated, lockfile, and vendored diffs by default
  --structural                  enable AST structural diffing for supported languages
  --no-structural               disable AST structural diffing
  --ignore-comments             ignore comment-only changes in AST structural diffs
  --no-ignore-comments          show comment changes in AST structural diffs
  --render-markdown             render Markdown diffs as styled prose
  --no-render-markdown          show raw Markdown syntax in diffs
  --ignore-whitespace           ignore whitespace-only changes (git diff -w)
  --ignore-all-space            alias for --ignore-whitespace
  --no-ignore-whitespace        show whitespace-only changes
  --coverage <path>             overlay Go coverprofile or LCOV coverage
  --no-coverage                 disable automatic coverage discovery
  --sidebar                     show files pane
  --no-sidebar                  hide files pane
  --agent-notes                 show agent notes by default
  --no-agent-notes              hide agent notes by default
  --transparent-bg              let terminal background show through gdiff surfaces
  --no-transparent-bg           paint gdiff surfaces with the active theme
  --web                         serve this review in the browser instead of the terminal
  --no-open                     with --web, print the review URL without opening a browser
  -h, --help                    display help for command
`)
}

func printPatchHelp(w io.Writer) {
	fmt.Fprint(w, `Usage: patch [options] [file]

review a patch file, or read a patch from stdin

Options:
  --mode <mode>                 layout mode: auto, split, unified
  --theme <theme>               named theme override
  --agent-context <path>        JSON sidecar with agent rationale
  --pager                       use pager-style chrome
  --experimental                enable experimental features (currently STML)
  --web                         serve this review in the browser instead of the terminal
  --no-open                     with --web, print the review URL without opening a browser
  -h, --help                    display help for command
`)
}

func printPagerHelp(w io.Writer) {
	fmt.Fprint(w, `Usage: pager [options]

general Git pager wrapper with diff detection

Options:
  --mode <mode>                 layout mode: auto, split, unified
  --theme <theme>               named theme override
  -h, --help                    display help for command
`)
}

func printStatusHelp(w io.Writer) {
	fmt.Fprint(w, `Usage: status [options]

inspect the current workspace and sibling worktrees

Options:
  --vcs <id>                    select a VCS status provider
  --static                      print one snapshot, paging when needed
  --json                        emit a version 1 JSON snapshot
  --summary                     print a single-line status summary for bars/tmux
  --color <mode>                color output: auto, always, never (default: "auto")
  --theme <theme>               named theme override
  -h, --help                    display help for command
`)
}

func printLogHelp(w io.Writer) {
	fmt.Fprint(w, `Usage: log [options] [target]

browse repository history

Options:
  --all                     include history from every provider-visible head
  --first-parent            follow only the first parent of merge commits
  -n, --max-count <count>   stop after this many commits
  --author <pattern>        limit commits by author
  --grep <pattern>          limit commits by subject or message
  --since <date>            show commits newer than a provider date
  --until <date>            show commits older than a provider date
  --color <mode>            color output: auto, always, never (default: "auto")
  --format <format>         static record format: medium or compact (default: "medium")
  --oneline                 alias for static --format compact
  --theme <id>              use the same theme as gdiff review
  --ascii                   use an ASCII graph
  --static                  print static output, paging when needed
  --vcs <id>                select a VCS history provider
  -h, --help                display help for command
`)
}

func printGHHelp(w io.Writer) {
	fmt.Fprint(w, `Usage: gdiff gh <command>

GitHub commands:
  pr [pull-request] [--repo <[host/]owner/repo>] [--web] [--no-open]
  commit <commit> [--repo <[host/]owner/repo>] [--web] [--no-open]
  compare <base>...<head> [--repo <[host/]owner/repo>] [--web] [--no-open]
`)
}

func printStashHelp(w io.Writer) {
	fmt.Fprint(w, `Usage: gdiff stash show [ref] [options]

Review a stash entry as a full gdiff changeset.

Examples:
  gdiff stash show
  gdiff stash show stash@{1}
`)
}

func printMarkupHelp(w io.Writer) {
	fmt.Fprint(w, `Usage:
  gdiff markup render (<file> | -) [--width <n>] [--color <auto|always|never>] [--theme <id>] [--json]
  gdiff markup guide

Experimental STML authoring tools.
`)
}

func printSkillHelp(w io.Writer) {
	fmt.Fprint(w, `Usage:
  gdiff skill show [skill]
  gdiff skill path [skill]

Skills:
  gdiff-review (default, "review")   review a live gdiff session with `+"`gdiff session`"+` commands
`)
}

func printExtensionHelp(w io.Writer) {
	fmt.Fprint(w, `Usage:
  gdiff extension install <source> [--yes]
  gdiff extension list
  gdiff extension update [name]
  gdiff extension remove <name>
`)
}

func printUpdateHelp(w io.Writer) {
	fmt.Fprint(w, `Usage: update [options] [version]

update gdiff with the package manager that installed it

Arguments:
  version            version to install; the newest release when omitted

Options:
  --method <method>  install method instead of the detected one: npm, brew, curl
  --check            report the installed and available versions without installing
  -h, --help         display help for command

Examples:
  gdiff update
  gdiff update 1.2.3
  gdiff update --check
  gdiff update --method brew
  gdiff update --method curl
`)
}

func printFeedbackHelp(w io.Writer) {
	fmt.Fprint(w, `Usage: feedback [options] [message...]

send feedback for gdiff, after showing exactly what is sent

Options:
  -m, --message <text>  message text instead of the positional words
  -F, --file <path>     read the message from a file, or stdin with -
  --email <address>     optional reply address, sent only if given
  --dry-run             print exactly what would be sent, then exit without sending
  --skip-confirm        send without the confirmation prompt (required without a terminal)
  --json                print the result as JSON
  -h, --help            display help for command
`)
}

func printCompletionHelp(w io.Writer) {
	fmt.Fprint(w, `Usage: completion [options] <shell>

print a shell completion script

Arguments:
  shell       shell to complete for: bash, zsh

Options:
  -h, --help  display help for command
`)
}
