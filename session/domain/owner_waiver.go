package domain

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// maxWaiverNumber bounds a typed directive so a range like "AC0-999999999" cannot expand.
const maxWaiverNumber = 200

var (
	// The whole answer must be the directive, so "do not waive AC1" can never match.
	waiverDirective = regexp.MustCompile(`(?i)^\s*(?:close\s*[:,]\s*)?(?:please\s+)?waive\s+(?:acceptance\s+)?(?:criteria|criterion|acs?)\s*((?:[#\d\s,&+-]|and|acs?)+?)\s*\.?\s*$`)
	waiverRange     = regexp.MustCompile(`(?i)(\d+)(?:\s*-\s*(?:acs?\s*)?#?(\d+))?`)
	waiverSeparator = regexp.MustCompile(`(?i)^(?:[\s,&+#]|and|acs?)*$`)
)

// ParseWaiverDirective reads an owner's typed answer such as "close: waive AC1-4" or
// "waive criteria 1, 3 and 4". Typed numbers are the 1-based ones the item shows; the
// result is 0-based indices, sorted and unique. ok is false unless every number parses.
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
		if errFrom != nil || errTo != nil || from < 1 || from > to || to > maxWaiverNumber {
			return nil, false
		}
		for i := from; i <= to; i++ {
			indices = append(indices, i-1)
		}
	}
	if len(indices) == 0 || !waiverSeparator.MatchString(waiverRange.ReplaceAllString(list, " ")) {
		return nil, false
	}
	slices.Sort(indices)
	return slices.Compact(indices), true
}

// CriterionNumber is how a 0-based criterion index is written for the owner, matching
// the numbering of the item's criteria list.
func CriterionNumber(index int) int { return index + 1 }

// ImpersonatesOwnerAction reports text that only the platform may write: the owner-action
// prefix or a waiver marker, either of which would turn an owner's answer into a waiver.
func ImpersonatesOwnerAction(text string) bool {
	t := strings.ToLower(strings.TrimSpace(text))
	return strings.HasPrefix(t, strings.ToLower(strings.TrimSpace(OwnerActionQuestionPrefix))) || strings.HasPrefix(t, "[waive ")
}

// MentionsWaiver reports whether an answer talks about waiving, so one that did not parse
// is reported to the owner rather than silently stored.
func MentionsWaiver(answer string) bool {
	return strings.Contains(strings.ToLower(answer), "waiv")
}
