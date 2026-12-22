package tui

import (
	"os/exec"
	"strings"
	"unicode"
)

// parseGitHubRepoBase converts a GitHub HTTPS or SSH remote URL into its canonical
// https://github.com/<owner>/<repo> base URL, or "" for non-GitHub remotes.
func parseGitHubRepoBase(remoteURL string) string {
	u := strings.TrimSpace(remoteURL)
	if u == "" {
		return ""
	}
	var path string
	switch {
	case strings.HasPrefix(u, "https://github.com/"):
		path = strings.TrimPrefix(u, "https://github.com/")
	case strings.HasPrefix(u, "http://github.com/"):
		path = strings.TrimPrefix(u, "http://github.com/")
	case strings.HasPrefix(u, "git@github.com:"):
		path = strings.TrimPrefix(u, "git@github.com:")
	case strings.HasPrefix(u, "ssh://git@github.com/"):
		path = strings.TrimPrefix(u, "ssh://git@github.com/")
	default:
		return ""
	}
	path = strings.TrimSuffix(strings.Trim(path, "/"), ".git")
	parts := strings.Split(path, "/")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return ""
	}
	return "https://github.com/" + parts[0] + "/" + parts[1]
}

func (a *App) githubRepoBase() string {
	if a.ghRepoBaseChecked {
		return a.ghRepoBase
	}
	a.ghRepoBaseChecked = true
	if a.opts.RepoDir == "" {
		return ""
	}
	cmd := exec.Command("git", "-C", a.opts.RepoDir, "remote", "get-url", "origin")
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	a.ghRepoBase = parseGitHubRepoBase(string(out))
	return a.ghRepoBase
}

// findIssueRefs locates GitHub issue/PR references (#1234) on clean boundaries,
// skipping hex colors (#ff7b72) and identifier-attached hashes (foo#1234).
func findIssueRefs(text, repoBase string) []lineLink {
	if repoBase == "" || !strings.ContainsRune(text, '#') {
		return nil
	}
	var out []lineLink
	n := len(text)
	for i := 0; i < n; i++ {
		if text[i] != '#' {
			continue
		}
		if i > 0 {
			prev := rune(text[i-1])
			if unicode.IsLetter(prev) || unicode.IsDigit(prev) || prev == '_' || prev == '/' || prev == '&' {
				continue
			}
		}
		j := i + 1
		for j < n && text[j] >= '0' && text[j] <= '9' {
			j++
		}
		if j == i+1 {
			continue
		}
		// Reject hex-like suffixes such as #123abc.
		if j < n {
			next := rune(text[j])
			if unicode.IsLetter(next) || unicode.IsDigit(next) || next == '_' {
				continue
			}
		}
		num := text[i+1 : j]
		kind := "issues"
		before := strings.ToLower(strings.TrimRight(text[:i], " \t"))
		if strings.HasSuffix(before, "pr") || strings.HasSuffix(before, "pull") || strings.HasSuffix(before, "pull request") {
			// Require word boundary before "pr" / "pull" so "expr #1" stays an issue link.
			match := func(kw string) bool {
				if !strings.HasSuffix(before, kw) {
					return false
				}
				start := len(before) - len(kw)
				return start == 0 || !unicode.IsLetter(rune(before[start-1])) && !unicode.IsDigit(rune(before[start-1])) && before[start-1] != '_'
			}
			if match("pr") || match("pull") || match("pull request") {
				kind = "pull"
			}
		}
		out = append(out, lineLink{
			startByte: i,
			endByte:   j,
			url:       repoBase + "/" + kind + "/" + num,
		})
		i = j - 1
	}
	return out
}

func (a *App) registerIssueLinks(x, y, maxX int, text string) {
	base := a.githubRepoBase()
	if base == "" {
		return
	}
	links := findIssueRefs(text, base)
	for _, ln := range links {
		sc := textDisplayWidth(text[:ln.startByte])
		ec := textDisplayWidth(text[:ln.endByte])
		if x+sc >= maxX {
			continue
		}
		end := x + ec
		if end > maxX {
			end = maxX
		}
		if end <= x+sc {
			continue
		}
		a.linkHits = append(a.linkHits, linkHit{
			y:      y,
			startX: x + sc,
			endX:   end,
			url:    ln.url,
		})
		// Tint and underline the #num token so it clearly looks clickable.
		for cx := x + sc; cx < end; cx++ {
			ch, comb, st, w := a.screen.GetContent(cx, y)
			if w == 0 || ch == 0 {
				continue
			}
			a.screen.SetContent(cx, y, ch, comb, st.Foreground(a.theme.Accent).Underline(true))
		}
	}
}
