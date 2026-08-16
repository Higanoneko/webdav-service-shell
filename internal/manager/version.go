package manager

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

var (
	// versionRe matches a semver-ish version: optional leading "v", numeric
	// core, optional pre-release and build metadata. Build metadata is
	// accepted but ignored for comparison.
	versionRe = regexp.MustCompile(`^v?(\d+)(?:\.(\d+))?(?:\.(\d+))?(?:-([0-9A-Za-z.-]+))?(?:\+[0-9A-Za-z.-]+)?$`)
	// extractRe finds the first version-like token inside arbitrary output
	// such as "WebDAV version: 5.14.2" or "WebDAV-Service-Shell v1.2.3".
	extractRe = regexp.MustCompile(`v?\d+(?:\.\d+){1,2}(?:-[0-9A-Za-z.-]+)?`)
)

// Version is a parsed semver-ish version.
type Version struct {
	Core [3]int
	Pre  []string
}

// ParseVersion parses a semver-ish version string.
func ParseVersion(s string) (Version, error) {
	m := versionRe.FindStringSubmatch(strings.TrimSpace(s))
	if m == nil {
		return Version{}, fmt.Errorf("invalid version %q", s)
	}
	var v Version
	for i := 0; i < 3; i++ {
		if m[i+1] == "" {
			continue
		}
		n, err := strconv.Atoi(m[i+1])
		if err != nil {
			return Version{}, fmt.Errorf("invalid version %q: %v", s, err)
		}
		v.Core[i] = n
	}
	if m[4] != "" {
		v.Pre = strings.Split(m[4], ".")
	}
	return v, nil
}

// Compare returns -1, 0 or 1 using semver precedence rules: numeric core
// first, then pre-release identifiers (absence sorts higher than presence,
// numeric identifiers sort lower than alphanumeric ones).
func (v Version) Compare(o Version) int {
	for i := 0; i < 3; i++ {
		if v.Core[i] != o.Core[i] {
			if v.Core[i] < o.Core[i] {
				return -1
			}
			return 1
		}
	}
	switch {
	case len(v.Pre) == 0 && len(o.Pre) == 0:
		return 0
	case len(v.Pre) == 0:
		return 1
	case len(o.Pre) == 0:
		return -1
	}
	for i := 0; i < len(v.Pre) && i < len(o.Pre); i++ {
		if c := comparePreID(v.Pre[i], o.Pre[i]); c != 0 {
			return c
		}
	}
	switch {
	case len(v.Pre) < len(o.Pre):
		return -1
	case len(v.Pre) > len(o.Pre):
		return 1
	default:
		return 0
	}
}

func comparePreID(a, b string) int {
	an, aerr := strconv.Atoi(a)
	bn, berr := strconv.Atoi(b)
	switch {
	case aerr == nil && berr == nil:
		switch {
		case an < bn:
			return -1
		case an > bn:
			return 1
		default:
			return 0
		}
	case aerr == nil:
		return -1
	case berr == nil:
		return 1
	default:
		return strings.Compare(a, b)
	}
}

// String renders the version as vMAJOR.MINOR.PATCH with any pre-release
// suffix; build metadata is dropped.
func (v Version) String() string {
	s := fmt.Sprintf("v%d.%d.%d", v.Core[0], v.Core[1], v.Core[2])
	if len(v.Pre) > 0 {
		s += "-" + strings.Join(v.Pre, ".")
	}
	return s
}

// CompareVersions parses and compares two version strings.
func CompareVersions(a, b string) (int, error) {
	av, err := ParseVersion(a)
	if err != nil {
		return 0, err
	}
	bv, err := ParseVersion(b)
	if err != nil {
		return 0, err
	}
	return av.Compare(bv), nil
}

// ExtractVersion finds the first version-like token in arbitrary command
// output.
func ExtractVersion(s string) (string, error) {
	m := extractRe.FindString(s)
	if m == "" {
		return "", fmt.Errorf("no version found in %q", s)
	}
	return m, nil
}
