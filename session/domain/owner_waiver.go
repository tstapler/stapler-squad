package domain

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// maxWaiverIndex bounds a typed directive so a range like "AC0-999999999" cannot expand.
const maxWaiverIndex = 199

var (
	// The whole answer must be the directive, so "do not waive AC1" can never match.
	waiverDirective = regexp.MustCompile(`(?i)^\s*(?:close\s*[:,]\s*)?(?:please\s+)?waive\s+(?:acceptance\s+)?(?:criteria|criterion|acs?)\s*((?:[#\d\s,&+-]|and|acs?)+?)\s*\.?\s*$`)
	waiverRange     = regexp.MustCompile(`(?i)(\d+)(?:\s*-\s*(?:acs?\s*)?#?(\d+))?`)
	waiverSeparator = regexp.MustCompile(`(?i)^(?:[\s,&+#]|and|acs?)*$`)
)

// ParseWaiverDirective reads an owner's typed answer such as "close: waive AC1-4" or
// "waive criteria 0, 2 and 3". Indices are the 0-based criterion indices shown on the
// item, returned sorted and unique. ok is false unless every named criterion parses.
func ParseWaiverDirective(answer string) (indices []int, ok bool) {
	m := waiverDirective.FindStringSubmatch(answer)
	if m == nil {
		return nil, false
	}
	list := m[1]
	for _, r := range waiverRange.FindAllStringSubmatch(list, -1) {
		lo, hi := r[1], r[2]
		if hi == "" {
			hi = lo
		}
		from, errFrom := strconv.Atoi(lo)
		to, errTo := strconv.Atoi(hi)
		if errFrom != nil || errTo != nil || from > to || to > maxWaiverIndex {
			return nil, false
		}
		for i := from; i <= to; i++ {
			indices = append(indices, i)
		}
	}
	if len(indices) == 0 || !waiverSeparator.MatchString(waiverRange.ReplaceAllString(list, " ")) {
		return nil, false
	}
	slices.Sort(indices)
	return slices.Compact(indices), true
}

// MentionsWaiver reports whether an answer talks about waiving, so one that did not parse
// is reported to the owner rather than silently stored.
func MentionsWaiver(answer string) bool {
	return strings.Contains(strings.ToLower(answer), "waiv")
}
