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

func isWordBoundaryBefore(text string, i int) bool {
	if i == 0 {
		return true
	}
	prev := rune(text[i-1])
	return !unicode.IsLetter(prev) && !unicode.IsDigit(prev) && prev != '_' && prev != '/' && prev != '&' && prev != '.'
}

func isWordBoundaryAfter(text string, j int) bool {
	if j >= len(text) {
		return true
	}
	next := rune(text[j])
	return !unicode.IsLetter(next) && !unicode.IsDigit(next) && next != '_'
}

func isGHNameChar(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9') || b == '-' || b == '_' || b == '.'
}

func isLowerHex(b byte) bool {
	return (b >= '0' && b <= '9') || (b >= 'a' && b <= 'f')
}

func refIssueOrPullKind(prefix string) string {
	before := strings.ToLower(strings.TrimRight(prefix, " \t"))
	match := func(kw string) bool {
		if !strings.HasSuffix(before, kw) {
			return false
		}
		start := len(before) - len(kw)
		return start == 0 || (!unicode.IsLetter(rune(before[start-1])) && !unicode.IsDigit(rune(before[start-1])) && before[start-1] != '_')
	}
	if match("pr") || match("pull") || match("pull request") {
		return "pull"
	}
	return "issues"
}

// findIssueRefs detects GitHub-standard autolinked references and URLs in text:
//   - Raw http:// / https:// URLs
//   - Cross-repo issue/PR refs: owner/repo#123
//   - Cross-repo commit refs:   owner/repo@<7-40 hex sha>
//   - Same-repo GH-123 refs
//   - Same-repo #123 refs (linking /pull/123 when preceded by PR / pull / pull request)
//   - Same-repo bare commit SHAs (7-40 lowercase hex chars containing a digit)
//   - @username mentions (excluding email addresses)
func findIssueRefs(text, repoBase string) []lineLink {
	if text == "" {
		return nil
	}
	var out []lineLink
	n := len(text)
	for i := 0; i < n; {
		// 1. Raw HTTP/HTTPS URLs.
		if (strings.HasPrefix(text[i:], "https://") || strings.HasPrefix(text[i:], "http://")) &&
			(i == 0 || !unicode.IsLetter(rune(text[i-1]))) {
			j := i
			for j < n && !unicode.IsSpace(rune(text[j])) && text[j] != '>' && text[j] != '"' && text[j] != '\'' {
				j++
			}
			for j > i && strings.ContainsRune(".,;:!?)", rune(text[j-1])) {
				j--
			}
			if j > i+8 {
				out = append(out, lineLink{startByte: i, endByte: j, url: text[i:j]})
				i = j
				continue
			}
		}

		// 2. Cross-repo owner/repo#123 and owner/repo@sha.
		if isWordBoundaryBefore(text, i) && ((text[i] >= 'a' && text[i] <= 'z') || (text[i] >= 'A' && text[i] <= 'Z') || (text[i] >= '0' && text[i] <= '9')) {
			j := i
			for j < n && isGHNameChar(text[j]) {
				j++
			}
			if j < n && text[j] == '/' && j > i {
				k := j + 1
				for k < n && isGHNameChar(text[k]) {
					k++
				}
				if k > j+1 && k < n {
					owner := text[i:j]
					repo := text[j+1 : k]
					if text[k] == '#' {
						m := k + 1
						for m < n && text[m] >= '0' && text[m] <= '9' {
							m++
						}
						if m > k+1 && isWordBoundaryAfter(text, m) {
							kind := refIssueOrPullKind(text[:i])
							out = append(out, lineLink{
								startByte: i,
								endByte:   m,
								url:       "https://github.com/" + owner + "/" + repo + "/" + kind + "/" + text[k+1:m],
							})
							i = m
							continue
						}
					} else if text[k] == '@' {
						m := k + 1
						hasDigit := false
						for m < n && isLowerHex(text[m]) {
							if text[m] >= '0' && text[m] <= '9' {
								hasDigit = true
							}
							m++
						}
						shaLen := m - (k + 1)
						if hasDigit && shaLen >= 7 && shaLen <= 40 && isWordBoundaryAfter(text, m) {
							out = append(out, lineLink{
								startByte: i,
								endByte:   m,
								url:       "https://github.com/" + owner + "/" + repo + "/commit/" + text[k+1:m],
							})
							i = m
							continue
						}
					}
				}
			}
		}

		// 3. Same-repo GH-123.
		if repoBase != "" && isWordBoundaryBefore(text, i) && strings.HasPrefix(text[i:], "GH-") {
			j := i + 3
			for j < n && text[j] >= '0' && text[j] <= '9' {
				j++
			}
			if j > i+3 && isWordBoundaryAfter(text, j) {
				out = append(out, lineLink{
					startByte: i,
					endByte:   j,
					url:       repoBase + "/issues/" + text[i+3:j],
				})
				i = j
				continue
			}
		}

		// 4. Same-repo #123 (skip #ff7b72 hex colors and foo#123).
		if repoBase != "" && text[i] == '#' && isWordBoundaryBefore(text, i) {
			j := i + 1
			for j < n && text[j] >= '0' && text[j] <= '9' {
				j++
			}
			if j > i+1 && isWordBoundaryAfter(text, j) {
				kind := refIssueOrPullKind(text[:i])
				out = append(out, lineLink{
					startByte: i,
					endByte:   j,
					url:       repoBase + "/" + kind + "/" + text[i+1:j],
				})
				i = j
				continue
			}
		}

		// 5. Same-repo bare commit SHA (7-40 lowercase hex chars with at least one digit).
		if repoBase != "" && isLowerHex(text[i]) && isWordBoundaryBefore(text, i) {
			j := i
			hasDigit := false
			hasAlpha := false
			for j < n && isLowerHex(text[j]) {
				if text[j] >= '0' && text[j] <= '9' {
					hasDigit = true
				} else {
					hasAlpha = true
				}
				j++
			}
			shaLen := j - i
			if hasDigit && hasAlpha && shaLen >= 7 && shaLen <= 40 && isWordBoundaryAfter(text, j) {
				out = append(out, lineLink{
					startByte: i,
					endByte:   j,
					url:       repoBase + "/commit/" + text[i:j],
				})
				i = j
				continue
			}
		}

		// 6. @username mentions (skip email addresses like a@b.com).
		if text[i] == '@' && isWordBoundaryBefore(text, i) {
			j := i + 1
			for j < n && ((text[j] >= 'a' && text[j] <= 'z') || (text[j] >= 'A' && text[j] <= 'Z') || (text[j] >= '0' && text[j] <= '9') || text[j] == '-') {
				j++
			}
			if j > i+1 && text[i+1] != '-' && text[j-1] != '-' && isWordBoundaryAfter(text, j) && (j >= n || text[j] != '.') {
				out = append(out, lineLink{
					startByte: i,
					endByte:   j,
					url:       "https://github.com/" + text[i+1:j],
				})
				i = j
				continue
			}
		}

		i++
	}
	return out
}

func (a *App) registerIssueLinks(x, y, maxX int, text string) {
	base := a.githubRepoBase()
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
		// Tint and underline each autolinked token so it clearly looks clickable.
		for cx := x + sc; cx < end; cx++ {
			ch, comb, st, w := a.screen.GetContent(cx, y)
			if w == 0 || ch == 0 {
				continue
			}
			a.screen.SetContent(cx, y, ch, comb, st.Foreground(a.theme.Accent).Underline(true))
		}
	}
}
