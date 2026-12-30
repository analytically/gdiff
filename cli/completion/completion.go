// Package completion renders bash and zsh shell completion scripts for gdiff.
package completion

import (
	"fmt"
	"strings"
)

// Render returns a Bash or Zsh completion script for gdiff.
func Render(shell string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(shell)) {
	case "bash":
		return bashScript, nil
	case "zsh":
		return zshScript, nil
	default:
		return "", fmt.Errorf("Unsupported shell %q (expected bash or zsh).", shell)
	}
}

const bashScript = `# bash completion for gdiff
_gdiff_complete() {
  local cur prev words cword
  if declare -F _get_comp_words_by_ref >/dev/null; then
    _get_comp_words_by_ref -n =: cur words cword
  else
    words=("${COMP_WORDS[@]}")
    cword=$COMP_CWORD
    cur="${COMP_WORDS[COMP_CWORD]}"
  fi
  prev=""
  if (( cword > 0 )); then
    prev="${words[cword-1]}"
  fi

  local top_cmds="open diff show status log gh stash patch resume pager difftool review-pack reviews structural send session markup skill extension ext update feedback completion daemon"
  local common_flags="--mode --cursor-line --theme --agent-context --coverage --no-coverage --hide-mermaid --no-hide-mermaid --hide-go-imports --no-hide-go-imports --collapse-generated --no-collapse-generated --structural --no-structural --ignore-comments --no-ignore-comments --render-markdown --no-render-markdown --ignore-whitespace --no-ignore-whitespace --ignore-all-space --pager --experimental --line-numbers --no-line-numbers -x --tab-width --file-gap --hunk-gap --wheel-scroll-lines --scroll-off --wrap --no-wrap --hunk-headers --no-hunk-headers --sidebar --no-sidebar --agent-notes --no-agent-notes --transparent-bg --no-transparent-bg --vcs --no-extensions -h --help"

  case "$prev" in
    --mode) COMPREPLY=( $(compgen -W "auto split unified smart" -- "$cur") ); return 0 ;;
    --cursor-line) COMPREPLY=( $(compgen -W "row number off" -- "$cur") ); return 0 ;;
    --color) COMPREPLY=( $(compgen -W "auto always never" -- "$cur") ); return 0 ;;
    --format) COMPREPLY=( $(compgen -W "medium compact" -- "$cur") ); return 0 ;;
    --method) COMPREPLY=( $(compgen -W "npm brew curl" -- "$cur") ); return 0 ;;
    --tone) COMPREPLY=( $(compgen -W "match current info warning error dim" -- "$cur") ); return 0 ;;
    --type) COMPREPLY=( $(compgen -W "live all ai agent user" -- "$cur") ); return 0 ;;
    --wheel-scroll-lines) COMPREPLY=( $(compgen -W "auto 1 2 3 4 5 6 7 8 9 10" -- "$cur") ); return 0 ;;
  esac

  if (( cword == 1 )); then
    COMPREPLY=( $(compgen -W "$top_cmds -h --help -v --version --experimental" -- "$cur") )
    return 0
  fi

  local cmd="${words[1]}"
  case "$cmd" in
    diff)
      COMPREPLY=( $(compgen -W "$common_flags --web --no-open --files --commits --no-commits --staged --cached --exclude-untracked --no-exclude-untracked --benchmark" -- "$cur") ) ;;
    show|patch)
      COMPREPLY=( $(compgen -W "$common_flags --web --no-open --benchmark" -- "$cur") ) ;;
    difftool|pager)
      COMPREPLY=( $(compgen -W "--mode --cursor-line --theme --hide-mermaid --no-hide-mermaid --hide-go-imports --no-hide-go-imports --render-markdown --no-render-markdown --ignore-whitespace --no-ignore-whitespace --ignore-all-space --line-numbers --no-line-numbers -x --tab-width --wheel-scroll-lines --scroll-off --wrap --no-wrap --hunk-headers --no-hunk-headers --sidebar --no-sidebar --transparent-bg --no-transparent-bg -h --help" -- "$cur") ) ;;
    resume)
      COMPREPLY=( $(compgen -W "-h --help" -- "$cur") ) ;;
    open)
      COMPREPLY=( $(compgen -W "--theme --line-numbers --no-line-numbers --sidebar --no-sidebar --wrap --no-wrap -x --tab-width -h --help" -- "$cur") ) ;;
    status)
      COMPREPLY=( $(compgen -W "--vcs --static --json --color --theme --summary -h --help" -- "$cur") ) ;;
    log)
      COMPREPLY=( $(compgen -W "--all --first-parent -n --max-count --author --grep --since --until --color --format --oneline --theme --ascii --static --vcs -h --help" -- "$cur") ) ;;
    gh)
      if (( cword == 2 )); then
        COMPREPLY=( $(compgen -W "pr commit compare -h --help" -- "$cur") )
      else
        COMPREPLY=( $(compgen -W "--repo --web --no-open -h --help" -- "$cur") )
      fi ;;
    stash)
      COMPREPLY=( $(compgen -W "show -h --help" -- "$cur") ) ;;
    session)
      if (( cword == 2 )); then
        COMPREPLY=( $(compgen -W "list get context review navigate reload comment highlight open -h --help" -- "$cur") )
      elif [[ "${words[2]}" == "comment" && $cword -eq 3 ]]; then
        COMPREPLY=( $(compgen -W "add apply list rm clear -h --help" -- "$cur") )
      elif [[ "${words[2]}" == "highlight" && $cword -eq 3 ]]; then
        COMPREPLY=( $(compgen -W "add clear -h --help" -- "$cur") )
      else
        COMPREPLY=( $(compgen -W "--repo --file --hunk --old-line --new-line --comment --next-comment --prev-comment --summary --rationale --author --markup --reply-to --stdin --focus --type --include-user --all --yes --start --end --tone --include-patch --include-notes --session-path --source --no-open --json -h --help" -- "$cur") )
      fi ;;
    markup)
      COMPREPLY=( $(compgen -W "render guide --width --color --theme --json -h --help" -- "$cur") ) ;;
    skill)
      if (( cword == 2 )); then
        COMPREPLY=( $(compgen -W "show path -h --help" -- "$cur") )
      else
        COMPREPLY=( $(compgen -W "gdiff-review review" -- "$cur") )
      fi ;;
    extension|ext)
      COMPREPLY=( $(compgen -W "install list update remove --yes -h --help" -- "$cur") ) ;;
    update)
      COMPREPLY=( $(compgen -W "--method --check -h --help" -- "$cur") ) ;;
    feedback)
      COMPREPLY=( $(compgen -W "-m --message -F --file --email --dry-run --skip-confirm --json -h --help" -- "$cur") ) ;;
    completion)
      COMPREPLY=( $(compgen -W "bash zsh -h --help" -- "$cur") ) ;;
    daemon)
      COMPREPLY=( $(compgen -W "serve status restart --yes --json -h --help" -- "$cur") ) ;;
    review-pack)
      COMPREPLY=( $(compgen -W "--record --coverage --no-coverage --json -h --help" -- "$cur") ) ;;
    reviews)
      COMPREPLY=( $(compgen -W "approve --json -h --help" -- "$cur") ) ;;
    structural)
      COMPREPLY=( $(compgen -W "--difft --ignore-comments --json -h --help" -- "$cur") ) ;;
    send)
      COMPREPLY=( $(compgen -W "--list --to --session --commit --pointer --repo --json -h --help" -- "$cur") ) ;;
    *)
      COMPREPLY=( $(compgen -W "$common_flags" -- "$cur") ) ;;
  esac
}
complete -o bashdefault -o default -F _gdiff_complete gdiff
`

const zshScript = `#compdef gdiff
_gdiff() {
  local -a commands
  commands=(
    'open:view a complete file or browse a directory'
    'diff:review diffs or compare two concrete files'
    'show:review the last commit or a given ref'
    'status:inspect the current workspace and sibling worktrees'
    'log:browse repository history'
    'gh:review changes hosted on GitHub'
    'stash:review a stash entry'
    'patch:review a patch file or stdin'
    'resume:reopen a review saved for a terminal restart'
    'pager:general Git pager wrapper with diff detection'
    'difftool:review Git difftool file pairs'
    'review-pack:print a commit review bundle for an agent'
    'reviews:list commit review rounds and approvals'
    'structural:analyze Go AST changes and moved blocks'
    'send:send a commit, pointer, or message to an agent session'
    'session:inspect or control a live gdiff session'
    'markup:preview experimental STML note markup'
    'skill:print a bundled gdiff skill or path'
    'extension:install and manage shared extensions'
    'ext:alias for extension'
    'update:update gdiff with its package manager'
    'feedback:preview feedback for gdiff'
    'completion:print a shell completion script'
    'daemon:manage the local gdiff session daemon'
  )

  if (( CURRENT == 2 )); then
    _describe -t commands 'gdiff command' commands
    return 0
  fi

  if [[ "$words[CURRENT-1]" == --mode ]]; then
    _values 'mode' auto split unified smart
    return 0
  fi
  case "$words[2]" in
    completion)
      _values 'shell' bash zsh ;;
    daemon)
      _values 'daemon command' serve status restart --yes --json ;;
    skill)
      if (( CURRENT == 3 )); then
        _values 'skill command' show path
      else
        _values 'skill' gdiff-review review
      fi ;;
    markup)
      _values 'markup command' render guide --width --color --theme --json ;;
    extension|ext)
      _values 'extension command' install list update remove --yes ;;
    gh)
      _values 'gh command' pr commit compare --repo --web --no-open ;;
    stash)
      _values 'stash command' show ;;
    session)
      if (( CURRENT == 3 )); then
        _values 'session command' list get context review navigate reload comment highlight open
      elif [[ "$words[3]" == "comment" && CURRENT -eq 4 ]]; then
        _values 'comment command' add apply list rm clear
      elif [[ "$words[3]" == "highlight" && CURRENT -eq 4 ]]; then
        _values 'highlight command' add clear
      else
        _values 'session option' --repo --file --hunk --old-line --new-line --comment --next-comment --prev-comment --summary --rationale --author --markup --reply-to --stdin --focus --type --include-user --all --yes --start --end --tone --include-patch --include-notes --session-path --source --no-open --json
      fi ;;
    diff)
      if [[ "$PREFIX" == -* ]]; then
        _values 'diff option' --mode --cursor-line --theme --agent-context --coverage --no-coverage --hide-mermaid --no-hide-mermaid --hide-go-imports --no-hide-go-imports --collapse-generated --no-collapse-generated --structural --no-structural --ignore-comments --no-ignore-comments --render-markdown --no-render-markdown --ignore-whitespace --no-ignore-whitespace --ignore-all-space --pager --experimental --line-numbers --no-line-numbers --tab-width --file-gap --hunk-gap --wheel-scroll-lines --scroll-off --wrap --no-wrap --hunk-headers --no-hunk-headers --sidebar --no-sidebar --agent-notes --no-agent-notes --transparent-bg --no-transparent-bg --vcs --web --no-open --files --commits --no-commits --staged --cached --exclude-untracked --no-exclude-untracked --benchmark --help
      else
        _files
      fi ;;
    show|patch)
      if [[ "$PREFIX" == -* ]]; then
        _values 'review option' --mode --cursor-line --theme --agent-context --coverage --no-coverage --hide-mermaid --no-hide-mermaid --hide-go-imports --no-hide-go-imports --collapse-generated --no-collapse-generated --structural --no-structural --ignore-comments --no-ignore-comments --render-markdown --no-render-markdown --ignore-whitespace --no-ignore-whitespace --ignore-all-space --pager --experimental --line-numbers --no-line-numbers --tab-width --file-gap --hunk-gap --wheel-scroll-lines --scroll-off --wrap --no-wrap --hunk-headers --no-hunk-headers --sidebar --no-sidebar --agent-notes --no-agent-notes --transparent-bg --no-transparent-bg --vcs --web --no-open --benchmark --help
      else
        _files
      fi ;;
    difftool|pager)
      if [[ "$PREFIX" == -* ]]; then
        _values 'pager option' --mode --cursor-line --theme --hide-mermaid --no-hide-mermaid --hide-go-imports --no-hide-go-imports --render-markdown --no-render-markdown --ignore-whitespace --no-ignore-whitespace --ignore-all-space --line-numbers --no-line-numbers --tab-width --wheel-scroll-lines --scroll-off --wrap --no-wrap --hunk-headers --no-hunk-headers --sidebar --no-sidebar --transparent-bg --no-transparent-bg --help
      else
        _files
      fi ;;
    resume)
      _values 'resume option' --help ;;
    review-pack)
      _values 'review-pack option' --record --coverage --no-coverage --json --help ;;
    reviews)
      _values 'reviews command' approve --json --help ;;
    structural)
      if [[ "$PREFIX" == -* ]]; then
        _values 'structural option' --difft --ignore-comments --json --help
      else
        _files
      fi ;;
    send)
      _values 'send option' --list --to --session --commit --pointer --repo --json --help ;;
    status)
      _values 'status option' --vcs --static --json --color --theme --help ;;
    log)
      _values 'log option' --all --first-parent -n --max-count --author --grep --since --until --color --format --oneline --theme --ascii --static --vcs --help ;;
    open)
      if [[ "$PREFIX" == -* ]]; then
        _values 'open option' --theme --line-numbers --no-line-numbers --sidebar --no-sidebar --wrap --no-wrap --tab-width --help
      else
        _files
      fi ;;
    update)
      _values 'update option' --method --check --help ;;
    feedback)
      _values 'feedback option' -m --message -F --file --email --dry-run --skip-confirm --json --help ;;
  esac
}
if (( $+functions[compdef] )); then
  compdef _gdiff gdiff
fi
`
