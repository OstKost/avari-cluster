package updater

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

var (
	versionRE     = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+([.-][A-Za-z0-9]+)*$`)
	versionCoreRE = regexp.MustCompile(`^([0-9]+)\.([0-9]+)\.([0-9]+)(.*)$`)
)

// ValidVersion matches the version format accepted by the release scripts.
func ValidVersion(v string) bool {
	return versionRE.MatchString(v)
}

type parsedVersion struct {
	core   [3]int
	pre    []string
	hasPre bool
}

func parseVersion(v string) (parsedVersion, error) {
	var p parsedVersion
	if !ValidVersion(v) {
		return p, fmt.Errorf("invalid version %q", v)
	}
	m := versionCoreRE.FindStringSubmatch(v)
	if m == nil {
		return p, fmt.Errorf("invalid version %q", v)
	}
	for i := 0; i < 3; i++ {
		n, err := strconv.Atoi(m[i+1])
		if err != nil {
			return p, fmt.Errorf("invalid version %q: %w", v, err)
		}
		p.core[i] = n
	}
	if rest := m[4]; rest != "" {
		p.hasPre = true
		p.pre = strings.Split(rest[1:], ".")
	}
	return p, nil
}

// CompareVersions returns -1, 0 or 1 comparing semantic versions. A release
// version is newer than its prerelease, and numeric prerelease identifiers are
// ordered numerically.
func CompareVersions(a, b string) (int, error) {
	pa, err := parseVersion(a)
	if err != nil {
		return 0, err
	}
	pb, err := parseVersion(b)
	if err != nil {
		return 0, err
	}
	for i := 0; i < 3; i++ {
		if pa.core[i] < pb.core[i] {
			return -1, nil
		}
		if pa.core[i] > pb.core[i] {
			return 1, nil
		}
	}
	if pa.hasPre != pb.hasPre {
		if pa.hasPre {
			return -1, nil
		}
		return 1, nil
	}
	if !pa.hasPre {
		return 0, nil
	}
	for i := 0; i < len(pa.pre) && i < len(pb.pre); i++ {
		x, y := pa.pre[i], pb.pre[i]
		xn, xerr := strconv.Atoi(x)
		yn, yerr := strconv.Atoi(y)
		xnum, ynum := xerr == nil && x != "", yerr == nil && y != ""
		switch {
		case xnum && ynum:
			if xn < yn {
				return -1, nil
			}
			if xn > yn {
				return 1, nil
			}
		case xnum && !ynum:
			return -1, nil
		case !xnum && ynum:
			return 1, nil
		default:
			if x < y {
				return -1, nil
			}
			if x > y {
				return 1, nil
			}
		}
	}
	switch {
	case len(pa.pre) < len(pb.pre):
		return -1, nil
	case len(pa.pre) > len(pb.pre):
		return 1, nil
	default:
		return 0, nil
	}
}
