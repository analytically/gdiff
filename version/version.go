// Package version defines release version metadata and semver comparison helpers.
package version

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// Version is the current gdiff CLI version.
const Version = "0.26.0"

// UnknownVersion is reported when no release version is embedded.
const UnknownVersion = "0.0.0-unknown"

// SessionDaemonVersion is the built-in session daemon protocol version.
const SessionDaemonVersion = 23

var (
	stableSemverRe     = regexp.MustCompile(`^\d+\.\d+\.\d+$`)
	prereleaseSemverRe = regexp.MustCompile(`^\d+\.\d+\.\d+-[0-9A-Za-z-]+(?:\.[0-9A-Za-z-]+)*$`)
)

// IsStable returns true if v is a normalized stable semver (e.g. 0.26.0).
func IsStable(v string) bool { return stableSemverRe.MatchString(v) }

// IsPrerelease returns true if v is a prerelease semver (e.g. 0.26.0-beta.1).
func IsPrerelease(v string) bool { return prereleaseSemverRe.MatchString(v) }

// IsComparable returns true if v can participate in semver comparisons.
func IsComparable(v string) bool {
	if v == UnknownVersion {
		return false
	}
	return IsStable(v) || IsPrerelease(v)
}

// IsNewer returns true if candidate is strictly newer than current.
func IsNewer(current, candidate string) bool {
	if !IsComparable(current) || !IsComparable(candidate) {
		return false
	}
	return compareSemver(current, candidate) < 0
}

// ReleaseNotesURL returns the GitHub release notes URL for a comparable version.
func ReleaseNotesURL(v string) string {
	if !IsComparable(v) {
		return ""
	}
	return fmt.Sprintf("https://github.com/analytically/gdiff/releases/tag/v%s", v)
}

func compareSemver(a, b string) int {
	aCore, aPre, aHasPre := strings.Cut(a, "-")
	bCore, bPre, bHasPre := strings.Cut(b, "-")
	ap := strings.Split(aCore, ".")
	bp := strings.Split(bCore, ".")
	for i := 0; i < 3; i++ {
		ai, _ := strconv.Atoi(ap[i])
		bi, _ := strconv.Atoi(bp[i])
		if ai != bi {
			if ai < bi {
				return -1
			}
			return 1
		}
	}
	if !aHasPre && !bHasPre {
		return 0
	}
	if !aHasPre {
		return 1
	}
	if !bHasPre {
		return -1
	}
	aps := strings.Split(aPre, ".")
	bps := strings.Split(bPre, ".")
	for i := 0; i < len(aps) && i < len(bps); i++ {
		if aps[i] == bps[i] {
			continue
		}
		aNum, aIsNum := parseUnsignedDigits(aps[i])
		bNum, bIsNum := parseUnsignedDigits(bps[i])
		if aIsNum && bIsNum {
			if aNum < bNum {
				return -1
			}
			return 1
		}
		if aIsNum {
			return -1
		}
		if bIsNum {
			return 1
		}
		if aps[i] < bps[i] {
			return -1
		}
		return 1
	}
	if len(aps) < len(bps) {
		return -1
	}
	if len(aps) > len(bps) {
		return 1
	}
	return 0
}

func parseUnsignedDigits(s string) (int, bool) {
	if s == "" {
		return 0, false
	}
	for i := range len(s) {
		if s[i] < '0' || s[i] > '9' {
			return 0, false
		}
	}
	n, err := strconv.Atoi(s)
	return n, err == nil
}
