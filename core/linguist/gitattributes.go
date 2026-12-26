package linguist

import (
	"bytes"
	"os"
	"path"
	"path/filepath"
	"strings"
)

const maxGitAttributesBytes = 256 << 10 // 256 KiB cap per attributes file

type triBool uint8

const (
	triUnset triBool = iota
	triTrue
	triFalse
)

// EvalResult holds resolved `.gitattributes` `linguist-*` settings for a file path.
type EvalResult struct {
	Generated     triBool
	Vendored      triBool
	Documentation triBool
	Language      string
}

type attrOp struct {
	kind  attrKind
	state triBool
	value string
}

type attrKind uint8

const (
	attrGenerated attrKind = iota
	attrVendored
	attrDocumentation
	attrLanguage
)

type attrRule struct {
	pattern  string
	dirOnly  bool
	hasSlash bool
	ops      []attrOp
}

// Attributes holds parsed `.gitattributes` `linguist-*` rules in evaluation order.
type Attributes struct {
	rules []attrRule
}

// LoadGitAttributes loads root `.gitattributes` and `.git/info/attributes` (when present)
// from repoDir using bounded regular-file reads. Returns nil if no `linguist-*` rules exist.
func LoadGitAttributes(repoDir string) *Attributes {
	if repoDir == "" {
		return nil
	}
	var combined Attributes
	if data := readBoundedRegular(repoDir, ".gitattributes"); len(data) > 0 {
		combined.appendParsed(data)
	}
	if gitInfoData := readGitInfoAttributes(repoDir); len(gitInfoData) > 0 {
		combined.appendParsed(gitInfoData)
	}
	if len(combined.rules) == 0 {
		return nil
	}
	return &combined
}

// ParseGitAttributes parses raw `.gitattributes` bytes for `linguist-*` directives.
func ParseGitAttributes(data []byte) *Attributes {
	var a Attributes
	a.appendParsed(data)
	if len(a.rules) == 0 {
		return nil
	}
	return &a
}

func readBoundedRegular(rootDir, rel string) []byte {
	root, err := os.OpenRoot(rootDir)
	if err != nil {
		return nil
	}
	defer func() { _ = root.Close() }()
	info, err := root.Lstat(rel)
	if err != nil || !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > maxGitAttributesBytes {
		return nil
	}
	data, err := root.ReadFile(rel)
	if err != nil {
		return nil
	}
	return data
}

func readGitInfoAttributes(repoDir string) []byte {
	dotGit := filepath.Join(repoDir, ".git")
	info, err := os.Lstat(dotGit)
	if err != nil {
		return nil
	}
	if info.IsDir() {
		return readBoundedRegular(dotGit, filepath.Join("info", "attributes"))
	}
	// Worktree `.git` pointer file (`gitdir: /path/to/.git/worktrees/name`).
	if info.Mode().IsRegular() && info.Size() > 0 && info.Size() < 4096 {
		raw := readBoundedRegular(repoDir, ".git")
		line := strings.TrimSpace(string(raw))
		if strings.HasPrefix(line, "gitdir:") {
			gd := strings.TrimSpace(strings.TrimPrefix(line, "gitdir:"))
			if !filepath.IsAbs(gd) {
				gd = filepath.Join(repoDir, gd)
			}
			return readBoundedRegular(gd, filepath.Join("info", "attributes"))
		}
	}
	return nil
}

func (a *Attributes) appendParsed(data []byte) {
	for _, rawLine := range bytes.Split(data, []byte{'\n'}) {
		line := strings.TrimSpace(string(bytes.TrimRight(rawLine, "\r")))
		if line == "" || line[0] == '#' || strings.HasPrefix(line, "[attr]") {
			continue
		}
		pat, rest := splitPatternAndAttrs(line)
		if pat == "" || rest == "" {
			continue
		}
		ops := parseLinguistOps(rest)
		if len(ops) == 0 {
			continue
		}
		dirOnly := strings.HasSuffix(pat, "/")
		pat = strings.TrimSuffix(pat, "/")
		anchored := strings.HasPrefix(pat, "/")
		pat = strings.TrimPrefix(pat, "/")
		if pat == "" {
			continue
		}
		a.rules = append(a.rules, attrRule{
			pattern:  pat,
			dirOnly:  dirOnly,
			hasSlash: anchored || strings.IndexByte(pat, '/') >= 0 || strings.Contains(pat, "**"),
			ops:      ops,
		})
	}
}

func splitPatternAndAttrs(line string) (pattern, attrs string) {
	if line[0] == '"' {
		var b strings.Builder
		i := 1
		for i < len(line) {
			if line[i] == '\\' && i+1 < len(line) {
				b.WriteByte(line[i+1])
				i += 2
				continue
			}
			if line[i] == '"' {
				i++
				break
			}
			b.WriteByte(line[i])
			i++
		}
		return b.String(), strings.TrimSpace(line[i:])
	}
	i := 0
	for i < len(line) {
		if (line[i] == ' ' || line[i] == '\t') && (i == 0 || line[i-1] != '\\') {
			break
		}
		i++
	}
	pat := strings.ReplaceAll(line[:i], `\ `, " ")
	return pat, strings.TrimSpace(line[i:])
}

func splitAttrTokens(s string) []string {
	var out []string
	var cur strings.Builder
	inQuote := byte(0)
	for i := 0; i < len(s); i++ {
		c := s[i]
		if inQuote != 0 {
			if c == '\\' && i+1 < len(s) {
				cur.WriteByte(s[i+1])
				i++
				continue
			}
			if c == inQuote {
				inQuote = 0
				continue
			}
			cur.WriteByte(c)
			continue
		}
		if c == '"' || c == '\'' {
			inQuote = c
			continue
		}
		if c == '\\' && i+1 < len(s) && (s[i+1] == ' ' || s[i+1] == '\t') {
			cur.WriteByte(s[i+1])
			i++
			continue
		}
		if c == ' ' || c == '\t' {
			if cur.Len() > 0 {
				out = append(out, cur.String())
				cur.Reset()
			}
			continue
		}
		cur.WriteByte(c)
	}
	if cur.Len() > 0 {
		out = append(out, cur.String())
	}
	return out
}

func parseLinguistOps(rest string) []attrOp {
	var ops []attrOp
	for _, tok := range splitAttrTokens(rest) {
		if tok == "" {
			continue
		}
		mode := triTrue
		name := tok
		switch tok[0] {
		case '-':
			mode = triFalse
			name = tok[1:]
		case '!':
			mode = triUnset
			name = tok[1:]
		}
		val := ""
		hasEq := false
		if eq := strings.IndexByte(name, '='); eq >= 0 {
			val = strings.Trim(name[eq+1:], `"'`)
			name = name[:eq]
			hasEq = true
		}
		switch strings.ToLower(name) {
		case "linguist-generated":
			st := mode
			if hasEq {
				st = parseAttrBool(val)
			}
			ops = append(ops, attrOp{kind: attrGenerated, state: st})
		case "linguist-vendored":
			st := mode
			if hasEq {
				st = parseAttrBool(val)
			}
			ops = append(ops, attrOp{kind: attrVendored, state: st})
		case "linguist-documentation":
			st := mode
			if hasEq {
				st = parseAttrBool(val)
			}
			ops = append(ops, attrOp{kind: attrDocumentation, state: st})
		case "linguist-language":
			if mode != triTrue || (hasEq && (val == "" || strings.EqualFold(val, "false"))) {
				ops = append(ops, attrOp{kind: attrLanguage, state: triUnset})
			} else if hasEq && val != "" {
				ops = append(ops, attrOp{kind: attrLanguage, state: triTrue, value: val})
			}
		}
	}
	return ops
}

func parseAttrBool(val string) triBool {
	switch strings.ToLower(strings.TrimSpace(val)) {
	case "false", "0", "no", "off":
		return triFalse
	default:
		return triTrue
	}
}

// Eval evaluates all matching rules in order (last rule wins) for relPath.
func (a *Attributes) Eval(relPath string) EvalResult {
	var res EvalResult
	if a == nil || len(a.rules) == 0 {
		return res
	}
	p := normalizeRelPath(relPath)
	if p == "" {
		return res
	}
	base := baseName(p)
	for i := range a.rules {
		r := &a.rules[i]
		if !matchGitAttrRule(r, p, base) {
			continue
		}
		for _, op := range r.ops {
			switch op.kind {
			case attrGenerated:
				res.Generated = op.state
			case attrVendored:
				res.Vendored = op.state
			case attrDocumentation:
				res.Documentation = op.state
			case attrLanguage:
				if op.state == triTrue {
					res.Language = op.value
				} else {
					res.Language = ""
				}
			}
		}
	}
	return res
}

func matchGitAttrRule(r *attrRule, relPath, base string) bool {
	if r.dirOnly {
		// Directory-trailing pattern (e.g. `vendor/` or `api/gen/`) matches any file inside that directory.
		if !r.hasSlash {
			for _, seg := range strings.Split(path.Dir(relPath), "/") {
				if seg != "." && matchSegmentGlob(r.pattern, seg) {
					return true
				}
			}
			return false
		}
		dir := path.Dir(relPath)
		for dir != "." && dir != "" && dir != "/" {
			if matchPathGlob(r.pattern, dir) {
				return true
			}
			dir = path.Dir(dir)
		}
		return false
	}
	if !r.hasSlash {
		return matchSegmentGlob(r.pattern, base)
	}
	return matchPathGlob(r.pattern, relPath)
}

func matchSegmentGlob(pattern, name string) bool {
	ok, err := path.Match(pattern, name)
	return err == nil && ok
}

// matchPathGlob matches slash-separated paths supporting `*`, `?`, `[...]`, and `**`
// (including inline `**` prefixes/suffixes like `**.pb.go` or `api/**.gen.go`).
func matchPathGlob(pattern, target string) bool {
	if !strings.Contains(pattern, "**") {
		ok, err := path.Match(pattern, target)
		return err == nil && ok
	}
	rawSegs := strings.Split(pattern, "/")
	pSegs := make([]string, 0, len(rawSegs)+2)
	for _, seg := range rawSegs {
		switch {
		case seg == "**" || !strings.Contains(seg, "**"):
			pSegs = append(pSegs, seg)
		case strings.HasPrefix(seg, "**"):
			pSegs = append(pSegs, "**", "*"+strings.TrimPrefix(seg, "**"))
		case strings.HasSuffix(seg, "**"):
			pSegs = append(pSegs, strings.TrimSuffix(seg, "**")+"*", "**")
		default:
			idx := strings.Index(seg, "**")
			pSegs = append(pSegs, seg[:idx]+"*", "**", "*"+seg[idx+2:])
		}
	}
	tSegs := strings.Split(target, "/")
	return matchPathSegments(pSegs, tSegs)
}

// matchPathSegments performs O(|P| * |T|) dynamic-programming glob matching
// with `**` multi-segment wildcards (guaranteed zero exponential backtracking).
func matchPathSegments(pSegs, tSegs []string) bool {
	m := len(tSegs)
	var stackPrev, stackCurr [64]bool
	var prev, curr []bool
	if m+1 <= len(stackPrev) {
		prev = stackPrev[:m+1]
		curr = stackCurr[:m+1]
	} else {
		prev = make([]bool, m+1)
		curr = make([]bool, m+1)
	}
	prev[0] = true
	for _, p := range pSegs {
		for j := range curr {
			curr[j] = false
		}
		if p == "**" {
			run := false
			for j := 0; j <= m; j++ {
				if prev[j] {
					run = true
				}
				curr[j] = run
			}
		} else {
			for j := 0; j < m; j++ {
				if prev[j] && matchSegmentGlob(p, tSegs[j]) {
					curr[j+1] = true
				}
			}
		}
		prev, curr = curr, prev
	}
	return prev[m]
}
