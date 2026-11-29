package manifest

import (
	"strconv"
	"strings"
)

// parseVersion reads MAJOR.MINOR.PATCH and an optional -prerelease, as the schema allows them.
func parseVersion(text string) (numbers [3]int, prerelease string, ok bool) {
	core, prerelease, _ := strings.Cut(strings.TrimPrefix(text, "v"), "-")
	parts := strings.Split(core, ".")
	if len(parts) != 3 {
		return numbers, "", false
	}
	for i, part := range parts {
		n, err := strconv.Atoi(part)
		if err != nil || n < 0 {
			return numbers, "", false
		}
		numbers[i] = n
	}
	return numbers, prerelease, true
}

// Compare orders two versions as semver does: -1, 0 or 1. A prerelease comes before its release; prereleases compare
// as text. A version that doesn't parse sorts first.
func Compare(a, b string) int {
	an, ap, aok := parseVersion(a)
	bn, bp, bok := parseVersion(b)
	switch {
	case !aok && !bok:
		return strings.Compare(a, b)
	case !aok:
		return -1
	case !bok:
		return 1
	}
	for i := range an {
		if an[i] != bn[i] {
			if an[i] < bn[i] {
				return -1
			}
			return 1
		}
	}
	switch {
	case ap == bp:
		return 0
	case ap == "":
		return 1
	case bp == "":
		return -1
	}
	return strings.Compare(ap, bp)
}

// AtLeast reports whether version meets a ">=X.Y.Z" requirement.
func AtLeast(version, requirement string) bool {
	return Compare(version, strings.TrimPrefix(requirement, ">=")) >= 0
}
