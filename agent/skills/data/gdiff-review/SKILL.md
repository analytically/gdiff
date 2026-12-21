---
name: gdiff-review
description: Inspect and control live gdiff review sessions through the local daemon using `gdiff session` commands (list, get, context, review, navigate, reload, comment, highlight, open).
---

# gdiff Review

`gdiff` is an interactive terminal diff viewer with an optional local browser review page. Do not launch interactive `gdiff diff` or `gdiff show` commands on behalf of the user; instead, inspect and drive already-running sessions with `gdiff session` commands through the local daemon.

If no session is running, ask the user to start `gdiff` first.

## Workflow

```bash
gdiff session list
gdiff session get --repo .
gdiff session review --repo . --json
gdiff session context --repo .
```

Use `--repo <path>` or `<session-id>` to target a specific session (auto-resolved when only one session is active). Pass `--include-patch` to `review` only when raw diff text is needed, and `--include-notes` to include live review notes.

## Commands

### Inspect

```bash
gdiff session list [--json]
gdiff session get (<session-id> | --repo <path>) [--json]
gdiff session context (<session-id> | --repo <path>) [--json]
gdiff session review (<session-id> | --repo <path>) [--include-patch] [--include-notes] [--json]
```

### Navigate

```bash
gdiff session navigate (<session-id> | --repo <path>) --file <path> (--hunk <n> | --old-line <n> | --new-line <n>) [--json]
gdiff session navigate (<session-id> | --repo <path>) --comment <id> [--json]
gdiff session navigate (<session-id> | --repo <path>) (--next-comment | --prev-comment) [--json]
```

### Reload

```bash
gdiff session reload (<session-id> | --repo <path> | --session-path <path>) [--source <path>] [--json] -- diff [ref] [-- <pathspec...>]
gdiff session reload (<session-id> | --repo <path> | --session-path <path>) [--source <path>] [--json] -- show [ref] [-- <pathspec...>]
```

### Comments

```bash
gdiff session comment add (<session-id> | --repo <path>) (--reply-to <note-id> | --file <path> (--old-line <n> | --new-line <n>)) --summary <text> [--rationale <text>] [--author <name>] [--markup <stml>] [--focus] [--json]
gdiff session comment apply (<session-id> | --repo <path>) --stdin [--focus] [--json]
gdiff session comment list (<session-id> | --repo <path>) [--file <path>] [--type <live|all|ai|agent|user>] [--json]
gdiff session comment rm (<session-id> | --repo <path>) <comment-id> [--json]
gdiff session comment clear (<session-id> | --repo <path>) [--file <path>] [--include-user|--all] --yes [--json]
```

### Highlights & browser view

```bash
gdiff session highlight add (<session-id> | --repo <path>) --file <path> (--old-line <n> | --new-line <n>) --start <n> --end <n> [--tone <tone>] [--focus] [--json]
gdiff session highlight clear (<session-id> | --repo <path>) [--file <path>] [--json]
gdiff session open (<session-id> | --repo <path>) [--no-open] [--json]
```

## Daemon

```bash
gdiff daemon serve
gdiff daemon status [--json]
gdiff daemon restart [--yes] [--json]
```
