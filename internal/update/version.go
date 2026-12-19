// Package update implements model-buddy's pure-stdlib self-updater: release
// lookup, cached update checks, checksum-verified downloads and safe atomic
// binary replacement.
package update

import (
	"strconv"
	"strings"
)

// Version is a strict MAJOR.MINOR.PATCH semantic version (no pre-release or
// build metadata).
type Version struct {
	Major, Minor, Patch int
}

// String renders the version without a leading "v".
func (v Version) String() string {
	return strconv.Itoa(v.Major) + "." + strconv.Itoa(v.Minor) + "." + strconv.Itoa(v.Patch)
}

// Compare returns -1, 0 or 1 when v is less than, equal to or greater than o.
func (v Version) Compare(o Version) int {
	switch {
	case v.Major != o.Major:
		return cmpInt(v.Major, o.Major)
	case v.Minor != o.Minor:
		return cmpInt(v.Minor, o.Minor)
	default:
		return cmpInt(v.Patch, o.Patch)
	}
}

func cmpInt(a, b int) int {
	if a < b {
		return -1
	}
	if a > b {
		return 1
	}
	return 0
}

// ParseVersion parses a strict MAJOR.MINOR.PATCH string with an optional
// leading "v". Non-numeric parts, leading zeros, signs, pre-release suffixes
// and "dev" builds are rejected (ok == false).
func ParseVersion(s string) (Version, bool) {
	s = strings.TrimSpace(s)
	s = strings.TrimPrefix(s, "v")
	parts := strings.Split(s, ".")
	if len(parts) != 3 {
		return Version{}, false
	}
	var nums [3]int
	for i, p := range parts {
		if p == "" || (len(p) > 1 && p[0] == '0') || len(p) > 9 {
			return Version{}, false
		}
		for _, r := range p {
			if r < '0' || r > '9' {
				return Version{}, false
			}
		}
		n, err := strconv.Atoi(p)
		if err != nil {
			return Version{}, false
		}
		nums[i] = n
	}
	return Version{nums[0], nums[1], nums[2]}, true
}

// NormalizeVersion strips whitespace and a leading "v". It returns "" when s
// is not strict semver.
func NormalizeVersion(s string) string {
	v, ok := ParseVersion(s)
	if !ok {
		return ""
	}
	return v.String()
}

// NewerVersion reports whether candidate is a valid release newer than
// current. A non-semver current (for example "dev") is treated as older than
// every valid release; an invalid candidate is never newer.
func NewerVersion(candidate, current string) bool {
	c, ok := ParseVersion(candidate)
	if !ok {
		return false
	}
	cur, ok := ParseVersion(current)
	if !ok {
		return true
	}
	return c.Compare(cur) > 0
}

// VersionBefore reports whether a is strictly older than b. It returns false
// when either side is not strict semver.
func VersionBefore(a, b string) bool {
	va, ok := ParseVersion(a)
	if !ok {
		return false
	}
	vb, ok := ParseVersion(b)
	if !ok {
		return false
	}
	return va.Compare(vb) < 0
}
