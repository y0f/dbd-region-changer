// Package release knows this build's version and finds newer ones.
package release

import (
	"cmp"
	"fmt"
	"regexp"
	"strconv"
)

// Version is a release's version. A final release has no Stage.
type Version struct {
	Major, Minor, Patch int
	Stage               string // "dev", "a", "b", "rc" or ""
	Num                 int    // of the stage
}

// Current is this build's version. The build scripts replace it with the git
// tag of a release.
var Current = Version{Major: 2}

// tag is set at link time, to the tag being built.
var tag string

func init() {
	if v, err := Parse(tag); err == nil {
		Current = v
	}
}

// versionRe matches release tags. The numbers are short enough to fit an int.
// The build scripts refuse a tag it does not match.
var versionRe = regexp.MustCompile(`^v?(\d{1,9})\.(\d{1,9})(?:\.(\d{1,9}))?(?:[.-]?(dev|a|b|rc)(\d{1,9})?)?$`)

// Parse reads a release tag: an optional "v", MAJOR.MINOR[.PATCH], and an
// optional stage, as in 1.2.0rc1. A missing number is 0.
func Parse(s string) (Version, error) {
	m := versionRe.FindStringSubmatch(s)
	if m == nil {
		return Version{}, fmt.Errorf("version %q is not MAJOR.MINOR[.PATCH][STAGE]", s)
	}
	num := func(s string) int {
		n, _ := strconv.Atoi(s) // digits or empty, as matched
		return n
	}
	return Version{num(m[1]), num(m[2]), num(m[3]), m[4], num(m[5])}, nil
}

// String formats v as a release tag.
func (v Version) String() string {
	s := fmt.Sprintf("%d.%d.%d", v.Major, v.Minor, v.Patch)
	if v.Stage != "" {
		s += v.Stage + strconv.Itoa(v.Num)
	}
	return s
}

// stages orders a version's stages; a final release comes last.
var stages = map[string]int{"dev": 0, "a": 1, "b": 2, "rc": 3, "": 4}

// Compare is negative if v is older than o, positive if newer.
func (v Version) Compare(o Version) int {
	return cmp.Or(
		cmp.Compare(v.Major, o.Major),
		cmp.Compare(v.Minor, o.Minor),
		cmp.Compare(v.Patch, o.Patch),
		cmp.Compare(stages[v.Stage], stages[o.Stage]),
		cmp.Compare(v.Num, o.Num),
	)
}
