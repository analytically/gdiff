package git

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/analytically/gdiff/core/changeset"
)

// LoadFileBlame runs `git blame --porcelain` on relPath in repoDir (against working tree)
// and returns a 1-indexed line-number map of commit short hash, compact author, and age.
func LoadFileBlame(ctx context.Context, repoDir, relPath string) (map[int]changeset.BlameLine, error) {
	return LoadFileBlameAt(ctx, repoDir, "", relPath)
}

// BlameIndex selects the staged blob as the file contents for git blame.
const BlameIndex = ":"

// LoadFileBlameAt runs `git blame --porcelain` on relPath at optional revision rev
// (empty rev blames the working tree). Uses --literal-pathspecs so bracket/glob paths work.
func LoadFileBlameAt(ctx context.Context, repoDir, rev, relPath string) (map[int]changeset.BlameLine, error) {
	if repoDir == "" || relPath == "" {
		return nil, fmt.Errorf("missing repo or path")
	}
	if rev != "" && rev != BlameIndex {
		if err := validateGitRef(rev); err != nil {
			return nil, err
		}
	}
	clean := filepath.Clean(relPath)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) || filepath.IsAbs(clean) {
		return nil, fmt.Errorf("unsafe path %q", relPath)
	}
	args := []string{"blame", "--porcelain"}
	var input io.Reader
	if rev == BlameIndex {
		blob, err := readBlobBounded(ctx, repoDir, ":"+filepath.ToSlash(clean), 16<<20)
		if err != nil {
			return nil, err
		}
		input = bytes.NewReader(blob)
		args = append(args, "--contents", "-")
	} else if rev != "" {
		args = append(args, rev)
	}
	args = append(args, "--", clean)
	out, err := runGitWithPrefix(ctx, repoDir, true, input, args...)
	if err != nil {
		return nil, err
	}
	return parseBlamePorcelain(out, time.Now()), nil
}

func parseBlamePorcelain(data []byte, now time.Time) map[int]changeset.BlameLine {
	if len(data) == 0 {
		return nil
	}
	res := make(map[int]changeset.BlameLine, 64)
	type meta struct {
		hash   string
		author string
		ts     int64
	}
	commits := make(map[string]meta, 16)
	var curHash string
	var curLine int
	var curAuthor string
	var curTS int64

	for len(data) > 0 {
		var line []byte
		if idx := bytes.IndexByte(data, '\n'); idx >= 0 {
			line = data[:idx]
			data = data[idx+1:]
		} else {
			line = data
			data = nil
		}
		if len(line) == 0 {
			continue
		}
		if line[0] == '\t' {
			if curLine > 0 && curHash != "" {
				m := commits[curHash]
				if m.hash == "" {
					short := curHash
					if len(short) > 7 {
						short = short[:7]
					}
					m = meta{hash: short, author: compactBlameAuthor(curAuthor), ts: curTS}
					commits[curHash] = m
				}
				age := ""
				if strings.HasPrefix(curHash, "0000000") {
					m.author = "uncommitted"
					m.ts = 0
					age = "Now"
				} else if m.ts > 0 {
					age = CompactAge(now.Unix() - m.ts)
				}
				res[curLine] = changeset.BlameLine{
					Hash:   m.hash,
					Author: m.author,
					Age:    age,
					Time:   m.ts,
				}
			}
			curLine = 0
			continue
		}
		s := string(line)
		switch {
		case strings.HasPrefix(s, "author "):
			curAuthor = strings.TrimSpace(s[7:])
		case strings.HasPrefix(s, "author-time "):
			curTS, _ = strconv.ParseInt(strings.TrimSpace(s[12:]), 10, 64)
		default:
			if len(s) > 40 && s[40] == ' ' && isHex40(s[:40]) {
				curHash = s[:40]
				fields := strings.Fields(s[41:])
				if len(fields) >= 2 {
					curLine, _ = strconv.Atoi(fields[1])
				}
				if m, ok := commits[curHash]; ok {
					curAuthor = m.author
					curTS = m.ts
				} else {
					curAuthor = ""
					curTS = 0
				}
			}
		}
	}
	return res
}

func isHex40(s string) bool {
	if len(s) != 40 {
		return false
	}
	for i := 0; i < 40; i++ {
		c := s[i]
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') && (c < 'A' || c > 'F') {
			return false
		}
	}
	return true
}

func compactBlameAuthor(name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return "?"
	}
	if sp := strings.IndexByte(name, ' '); sp > 0 {
		name = name[:sp]
	}
	if utf8.RuneCountInString(name) > 10 {
		r := []rune(name)
		name = string(r[:10])
	}
	return name
}

// CompactAge formats an elapsed duration in seconds into a <=4-char blame/gutter age label
// ("Now" for <1m, "5m", "3h", "12d", "4mo", "2y").
func CompactAge(sec int64) string {
	if sec < 60 {
		return "Now"
	}
	min := sec / 60
	if min < 60 {
		return fmt.Sprintf("%dm", min)
	}
	hr := min / 60
	if hr < 24 {
		return fmt.Sprintf("%dh", hr)
	}
	day := hr / 24
	if day < 30 {
		return fmt.Sprintf("%dd", day)
	}
	mo := day / 30
	if mo < 12 {
		return fmt.Sprintf("%dmo", mo)
	}
	y := day / 365
	if y < 1 {
		y = 1
	}
	return fmt.Sprintf("%dy", y)
}
