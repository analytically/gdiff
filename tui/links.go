package tui

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/analytically/gdiff/agent/session"
	"github.com/analytically/gdiff/core/changeset"
	"github.com/analytically/gdiff/vcs/git"
	"github.com/rivo/uniseg"
)

const (
	fileClickAreaSidebar byte = 1
	fileClickAreaFileBar byte = 2
	maxPDFOpenBytes           = 128 << 20 // 128 MiB
)

type fileBarHit struct {
	y       int
	startX  int
	endX    int
	fileIdx int
}

type linkHit struct {
	y      int
	startX int // inclusive screen column
	endX   int // exclusive screen column
	url    string
}

type lineLink struct {
	startByte int // clickable range start (includes [label] for markdown links)
	endByte   int // clickable range end
	url       string
}

func isSafeBrowserURL(raw string) bool {
	var rest string
	if strings.HasPrefix(raw, "https://") {
		rest = raw[8:]
	} else if strings.HasPrefix(raw, "http://") {
		rest = raw[7:]
	} else {
		return false
	}
	if rest == "" {
		return false
	}
	// Zero-alloc fast path for plain ASCII http(s)://host/path URLs.
	// Falls back to url.Parse whenever authority syntax or percent-escapes appear.
	hostEnd := -1
	for i := 0; i < len(rest); i++ {
		b := rest[i]
		if b <= ' ' || b == 0x7f || b >= utf8.RuneSelf || b == '\\' || b == '%' {
			hostEnd = -2
			break
		}
		if hostEnd < 0 {
			if b == '/' || b == '?' || b == '#' {
				hostEnd = i
				continue
			}
			if b == '@' || b == '[' || b == ']' || b == ':' {
				hostEnd = -2
				break
			}
		}
	}
	if hostEnd == -1 {
		return true
	}
	if hostEnd > 0 {
		return true
	}
	if hostEnd == 0 {
		return false
	}
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return false
	}
	return u.Host != ""
}

func trimURLTrailing(raw string) string {
	for len(raw) > 0 {
		last := raw[len(raw)-1]
		if last == '.' || last == ',' || last == ';' || last == ':' || last == '!' || last == '?' || last == '\'' || last == '"' || last == '`' || last == '>' {
			raw = raw[:len(raw)-1]
			continue
		}
		if last == ')' && strings.Count(raw, ")") > strings.Count(raw, "(") {
			raw = raw[:len(raw)-1]
			continue
		}
		if last == ']' && strings.Count(raw, "]") > strings.Count(raw, "[") {
			raw = raw[:len(raw)-1]
			continue
		}
		break
	}
	return raw
}

func extractLineLinks(text string) []lineLink {
	if !strings.Contains(text, "http://") && !strings.Contains(text, "https://") {
		return nil
	}
	var links []lineLink
	n := len(text)
	for i := 0; i < n; {
		// Markdown link: [label](https://...)
		if text[i] == '[' {
			closeB := strings.IndexByte(text[i+1:], ']')
			if closeB >= 1 {
				mid := i + 1 + closeB
				if mid+1 < n && text[mid+1] == '(' {
					closeP := strings.IndexByte(text[mid+2:], ')')
					if closeP >= 0 {
						raw := text[mid+2 : mid+2+closeP]
						if (strings.HasPrefix(raw, "http://") || strings.HasPrefix(raw, "https://")) && !strings.ContainsAny(raw, " \t\r\n") {
							rawURL := trimURLTrailing(raw)
							if isSafeBrowserURL(rawURL) {
								links = append(links, lineLink{startByte: i, endByte: mid + 2 + closeP + 1, url: rawURL})
								i = mid + 2 + closeP + 1
								continue
							}
						}
					}
				}
			}
		}
		// Bare URL: http://... or https://...
		if strings.HasPrefix(text[i:], "https://") || strings.HasPrefix(text[i:], "http://") {
			j := i
			for j < n {
				b := text[j]
				if b <= ' ' || b == '<' || b == '>' || b == '"' || b == '\'' || b == '`' {
					break
				}
				j++
			}
			rawURL := trimURLTrailing(text[i:j])
			if isSafeBrowserURL(rawURL) {
				links = append(links, lineLink{startByte: i, endByte: i + len(rawURL), url: rawURL})
			}
			i = j
			continue
		}
		i++
	}
	return links
}

func (a *App) recordLineLinks(x, y, maxW, skipCols int, text string) []lineLink {
	return a.recordLineLinksRange(x, y, maxW, skipCols, text, 0, len(text))
}

func (a *App) recordLineLinksRange(x, y, maxW, skipCols int, text string, startByte, endByte int) []lineLink {
	links := extractLineLinks(text)
	return a.recordPrecomputedLinksRange(x, y, maxW, skipCols, text, startByte, endByte, links)
}

func (a *App) recordPrecomputedLinksRange(x, y, maxW, skipCols int, text string, startByte, endByte int, links []lineLink) []lineLink {
	if len(links) == 0 || maxW <= 0 {
		return nil
	}
	tabW := a.effectiveTabWidth()
	byteToCol := func(from, target int) int {
		col := 0
		for i := from; i < target && i < len(text); {
			r, size := utf8.DecodeRuneInString(text[i:])
			if r == '\t' {
				col += tabW - (col % tabW)
			} else {
				rw := uniseg.StringWidth(text[i : i+size])
				if rw < 1 {
					rw = 1
				}
				col += rw
			}
			i += size
		}
		return col
	}

	for _, ln := range links {
		s := ln.startByte
		e := ln.endByte
		if e <= startByte || s >= endByte {
			continue
		}
		if s < startByte {
			s = startByte
		}
		if e > endByte {
			e = endByte
		}
		sc := byteToCol(startByte, s) - skipCols
		ec := byteToCol(startByte, e) - skipCols
		if ec <= 0 || sc >= maxW {
			continue
		}
		if sc < 0 {
			sc = 0
		}
		if ec > maxW {
			ec = maxW
		}
		a.linkHits = append(a.linkHits, linkHit{
			y:      y,
			startX: x + sc,
			endX:   x + ec,
			url:    ln.url,
		})
	}
	return links
}

func (a *App) openLink(rawURL string) {
	if strings.HasPrefix(rawURL, "commit:") {
		hash := strings.TrimSpace(strings.TrimPrefix(rawURL, "commit:"))
		if hash == "" {
			return
		}
		for i, c := range a.commits {
			if c.Hash == hash || (len(hash) >= 7 && strings.HasPrefix(c.Hash, hash)) {
				if a.showCommitsSidebar && a.sidebarFilter != "" {
					visible := false
					for _, fi := range a.filteredCommitIndices() {
						if fi == i {
							visible = true
							break
						}
					}
					if !visible {
						a.clearSidebarFilter(false)
					}
				}
				a.commitsCursor = i
				a.selectCommit(i)
				a.statusMsg = "jumped to parent " + c.Short
				return
			}
		}
		short := hash
		if len(short) > 7 {
			short = short[:7]
		}
		_ = copyToClipboard(hash)
		a.statusMsg = "parent " + short + " not in loaded list (copied)"
		return
	}
	if !isSafeBrowserURL(rawURL) {
		a.statusMsg = "blocked unsafe URL scheme"
		return
	}
	if err := session.OpenBrowser(rawURL); err != nil {
		a.statusMsg = "open link error: " + err.Error()
		return
	}
	display := rawURL
	if len(display) > 64 {
		display = display[:61] + "..."
	}
	a.statusMsg = "opened " + display
}

func isPDFPath(p string) bool {
	return strings.EqualFold(filepath.Ext(p), ".pdf")
}

// registerFileClick records a Button1 click on a file row in area (sidebar or diff file bar)
// and reports true when it completes a double-click within doubleClickMaxGap.
func (a *App) registerFileClick(area byte, fileIdx int, now time.Time) bool {
	if a.fileClickBtnDown {
		return false
	}
	a.fileClickBtnDown = true
	if !a.lastFileClickTime.IsZero() &&
		a.lastFileClickArea == area &&
		a.lastFileClickIdx == fileIdx &&
		now.Sub(a.lastFileClickTime) <= doubleClickMaxGap {
		a.lastFileClickTime = time.Time{}
		return true
	}
	a.lastFileClickTime = now
	a.lastFileClickArea = area
	a.lastFileClickIdx = fileIdx
	return false
}

func sanitizePDFRefDir(s string) string {
	var b strings.Builder
	for i := 0; i < len(s) && b.Len() < 16; i++ {
		c := s[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '_' {
			b.WriteByte(c)
		}
	}
	if b.Len() == 0 {
		return "rev"
	}
	return b.String()
}

func (a *App) launchDefaultViewer(absPath string) error {
	if absPath == "" || !filepath.IsAbs(absPath) || strings.HasPrefix(absPath, "-") {
		return fmt.Errorf("refusing non-absolute viewer path")
	}
	for i := 0; i < len(absPath); i++ {
		if absPath[i] < 0x20 || absPath[i] == 0x7f {
			return fmt.Errorf("invalid control byte in viewer path")
		}
	}
	if a.openViewerFn != nil {
		return a.openViewerFn(absPath)
	}
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", absPath)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", absPath)
	default:
		cmd = exec.Command("xdg-open", absPath)
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}

func (a *App) openPDFSlot(ctx context.Context, fileIdx int) {
	if fileIdx < 0 || fileIdx >= len(a.slots) {
		return
	}
	e := a.slots[fileIdx].entry
	rel := e.Path
	if e.Status == changeset.StatusDeleted && e.OldPath != "" {
		rel = e.OldPath
	}
	if !isPDFPath(rel) {
		return
	}
	if ctx == nil {
		ctx = a.runCtx
	}
	if ctx == nil {
		ctx = context.Background()
	}

	var absTarget string
	switch {
	case a.opts.Source == changeset.SourceWorkingTree && !a.opts.Staged && e.Status != changeset.StatusDeleted && a.opts.RepoDir != "":
		clean := filepath.Clean(rel)
		if filepath.IsAbs(clean) || clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
			a.statusMsg = "open pdf error: unsafe path"
			return
		}
		root, err := os.OpenRoot(a.opts.RepoDir)
		if err != nil {
			a.statusMsg = "open pdf error: " + err.Error()
			return
		}
		info, lerr := root.Lstat(clean)
		_ = root.Close()
		if lerr != nil || !info.Mode().IsRegular() {
			a.statusMsg = "open pdf error: file is not a regular file"
			return
		}
		p, err := filepath.Abs(filepath.Join(a.opts.RepoDir, clean))
		if err != nil {
			a.statusMsg = "open pdf error: " + err.Error()
			return
		}
		absTarget = p

	case a.opts.Source == changeset.SourceFiles:
		src := a.opts.To
		if e.Status == changeset.StatusDeleted {
			src = a.opts.From
		}
		info, err := os.Stat(src)
		if err != nil || !info.Mode().IsRegular() {
			a.statusMsg = "open pdf error: unavailable file"
			return
		}
		p, err := filepath.Abs(src)
		if err != nil {
			a.statusMsg = "open pdf error: " + err.Error()
			return
		}
		absTarget = p

	default:
		var data []byte
		var err error
		if e.Status == changeset.StatusDeleted {
			data, err = git.ReadOldSideFile(ctx, a.opts, rel, maxPDFOpenBytes)
		} else {
			data, err = git.ReadNewSideFile(ctx, a.opts, e.Path, maxPDFOpenBytes)
		}
		if err != nil {
			a.statusMsg = "open pdf error: " + err.Error()
			return
		}
		if a.pdfTempDir == "" {
			td, terr := os.MkdirTemp("", "gdiff-pdf-*")
			if terr != nil {
				a.statusMsg = "open pdf error: " + terr.Error()
				return
			}
			a.pdfTempDir = td
		}
		refTag := sanitizePDFRefDir(a.commitShort)
		if refTag == "rev" && a.opts.Target != "" {
			refTag = sanitizePDFRefDir(a.opts.Target)
		}
		subDir := filepath.Join(a.pdfTempDir, refTag)
		if err := os.MkdirAll(subDir, 0o700); err != nil {
			a.statusMsg = "open pdf error: " + err.Error()
			return
		}
		base := filepath.Base(cleanPDFBaseName(rel))
		outPath := filepath.Join(subDir, base)
		if err := os.WriteFile(outPath, data, 0o600); err != nil {
			a.statusMsg = "open pdf error: " + err.Error()
			return
		}
		absTarget = outPath
	}

	if err := a.launchDefaultViewer(absTarget); err != nil {
		a.statusMsg = "open pdf error: " + err.Error()
		return
	}
	a.statusMsg = "opened " + filepath.Base(absTarget)
}

func cleanPDFBaseName(rel string) string {
	b := filepath.Base(filepath.Clean(rel))
	if b == "." || b == "/" || b == "" {
		return "document.pdf"
	}
	if !isPDFPath(b) {
		return b + ".pdf"
	}
	return b
}
