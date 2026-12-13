package movetranscript

import (
	"fmt"
	"regexp"
	"strconv"
)

var cliVersionPattern = regexp.MustCompile(`(\d+)\.(\d+)\.(\d+)`)

// CLIVersion is a parsed Claude CLI version.
type CLIVersion struct {
	Major, Minor, Patch int
}

// ParseCLIVersion extracts the first x.y.z from text such as "2.1.345 (Claude Code)".
func ParseCLIVersion(text string) (CLIVersion, error) {
	m := cliVersionPattern.FindStringSubmatch(text)
	if m == nil {
		return CLIVersion{}, fmt.Errorf("movetranscript: no version in %q", text)
	}
	var v CLIVersion
	for i, dst := range []*int{&v.Major, &v.Minor, &v.Patch} {
		n, err := strconv.Atoi(m[i+1])
		if err != nil {
			return CLIVersion{}, fmt.Errorf("movetranscript: version part: %w", err)
		}
		*dst = n
	}
	return v, nil
}

// Compare returns -1, 0 or 1.
func (v CLIVersion) Compare(o CLIVersion) int {
	for _, d := range [][2]int{{v.Major, o.Major}, {v.Minor, o.Minor}, {v.Patch, o.Patch}} {
		if d[0] != d[1] {
			if d[0] < d[1] {
				return -1
			}
			return 1
		}
	}
	return 0
}

// String formats as x.y.z.
func (v CLIVersion) String() string { return fmt.Sprintf("%d.%d.%d", v.Major, v.Minor, v.Patch) }

// CheckResult is a preflight check outcome.
type CheckResult string

// Check results.
const (
	CheckPass CheckResult = "pass"
	CheckWarn CheckResult = "warn"
	CheckFail CheckResult = "fail"
)

// VersionCheck is the cli_version preflight check.
type VersionCheck struct {
	Result CheckResult
	// FallbackOlder is set when the target CLI is older than the one that wrote the
	// transcript: the move defaults to the summary fallback unless the owner overrides.
	FallbackOlder bool
}

// CheckCLIVersion compares the manifest's CLI version with the target's. An
// unparseable version on either side is a warning, never a pass.
func CheckCLIVersion(manifestCLI, targetCLI string) VersionCheck {
	src, errSrc := ParseCLIVersion(manifestCLI)
	dst, errDst := ParseCLIVersion(targetCLI)
	if errSrc != nil || errDst != nil {
		return VersionCheck{Result: CheckWarn}
	}
	if dst.Compare(src) < 0 {
		return VersionCheck{Result: CheckWarn, FallbackOlder: true}
	}
	return VersionCheck{Result: CheckPass}
}
