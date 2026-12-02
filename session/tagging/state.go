package tagging

import (
	"slices"

	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/pkg/classifier"
)

// State is a session's tag fields, as pointers so the owner's field values are
// mutated in place: Tags, the rule provenance of each tag, and the tags the user has
// suppressed. It holds no lock; the owner (Instance) calls every method with its own
// mutex held, exactly as it held it around the field writes these methods replaced.
type State struct {
	Tags       *[]string
	Provenance *map[string]string
	Suppressed *map[string]bool
}

// SuppressIfProvenanced records tag's removal into Suppressed and clears its Provenance
// entry, unless tag is UnclassifiedTag (never suppressible, ADR-002/Task 3.2.1a) or tag
// has no provenance (a plain user tag — nothing to suppress). Lazily initializes the
// suppressed map. Shared by RemoveTag and SetTags so the two mutation paths (and the Tag
// Editor Modal's actual save path, SetTags) cannot drift — see plan.md Story 3.2.1's
// Blocker 2 lineage.
func (s State) SuppressIfProvenanced(tag string) {
	if tag == UnclassifiedTag {
		if *s.Provenance != nil {
			delete(*s.Provenance, tag)
		}
		return
	}
	if *s.Provenance == nil {
		return
	}
	if _, hasProvenance := (*s.Provenance)[tag]; !hasProvenance {
		return
	}
	delete(*s.Provenance, tag)
	if *s.Suppressed == nil {
		*s.Suppressed = make(map[string]bool)
	}
	(*s.Suppressed)[tag] = true
}

// ClearSuppression removes tag's Suppressed entry, if any — called when a user explicitly
// re-adds a tag via AddTag/SetTags, making it fair game for a rule to claim provenance
// again on the next fixpoint pass.
func (s State) ClearSuppression(tag string) {
	if *s.Suppressed != nil {
		delete(*s.Suppressed, tag)
	}
}

// Replace sets the tag list to a new deduplicated set (manager.Set) and applies the same
// suppression/provenance bookkeeping as RemoveTag/AddTag by diffing old against new: a
// removed provenanced tag is suppressed, a re-added tag is no longer suppressed. On error
// nothing changes.
func (s State) Replace(manager *Manager, tags []string) error {
	oldTags := make(map[string]bool, len(*s.Tags))
	for _, t := range *s.Tags {
		oldTags[t] = true
	}
	newTags := make(map[string]bool, len(tags))
	for _, t := range tags {
		newTags[t] = true
	}

	if err := manager.Set(tags); err != nil {
		return err
	}

	for t := range oldTags {
		if !newTags[t] {
			s.SuppressIfProvenanced(t)
		}
	}
	for t := range newTags {
		if !oldTags[t] {
			s.ClearSuppression(t)
		}
	}
	return nil
}

// FilterSuppressed drops any candidate present in suppressed. Pure and receiver-less so
// both apply paths — the sync fixpoint (ApplyMatches) and the Phase 4 LLM poller
// (ApplyLLMResult) — call the exact same choke point and cannot drift apart
// (architecture-review.md Blocker 4).
func FilterSuppressed(candidates []string, suppressed map[string]bool) []string {
	if len(suppressed) == 0 {
		return candidates
	}
	kept := make([]string, 0, len(candidates))
	for _, tag := range candidates {
		if !suppressed[tag] {
			kept = append(kept, tag)
		}
	}
	return kept
}

// ApplyMatches merges matches into the tags and provenance, attributing each tag to the
// exact rule that matched it (never a post-hoc OutputTag lookup — see TagMatch's doc
// comment) and skipping anything the user has suppressed.
func (s State) ApplyMatches(matches []classifier.TagMatch) {
	if *s.Provenance == nil {
		*s.Provenance = make(map[string]string)
	}
	candidates := make([]string, 0, len(matches))
	ruleIDByTag := make(map[string]string, len(matches))
	for _, m := range matches {
		if IsReservedTag(m.Tag) {
			continue // a rule never marks a session as server-run
		}
		candidates = append(candidates, m.Tag)
		ruleIDByTag[m.Tag] = m.RuleID
	}
	for _, tag := range FilterSuppressed(candidates, *s.Suppressed) {
		if !slices.Contains(*s.Tags, tag) {
			*s.Tags = append(*s.Tags, tag)
		}
		(*s.Provenance)[tag] = ruleIDByTag[tag]
	}
}

// RetractStale removes any rule-owned tag whose owning rule no longer matches ctx —
// including a rule deleted via CRUD, treated identically to "condition no longer holds"
// (pre-mortem.md Failure #4, P2: not a separate branch). LLM-provenanced entries
// (RuleID == LlmSentinelRuleID) are skipped entirely: the sync engine has no authority over
// LLM-owned tags (pre-mortem.md Failure #1, P1) — only ApplyLLMResult ever retracts those.
// session names the session in the log line.
func (s State) RetractStale(rules []classifier.TaggingRule, ctx classifier.SessionTaggingContext, session string) {
	rulesByID := make(map[string]classifier.TaggingRule, len(rules))
	for _, rule := range rules {
		rulesByID[rule.ID] = rule
	}
	for tag, ruleID := range *s.Provenance {
		if ruleID == LlmSentinelRuleID {
			continue
		}
		rule, found := rulesByID[ruleID]
		if found && ruleConditionHolds(rule, ctx) {
			continue
		}
		log.Warn("retracting rule-owned tag", "session", session, "tag", tag, "rule_id", ruleID, "rule_found", found)
		*s.Tags = removeTagValue(*s.Tags, tag)
		delete(*s.Provenance, tag)
	}
}

// ruleConditionHolds reports whether rule's own condition matches ctx right now, independent
// of whether ctx.Tags already contains rule.OutputTag (unlike EvalOnce, which deliberately
// skips a rule once its tag is already present — the wrong behavior for a retraction check,
// which must ask "does this rule still apply" and not "would EvalOnce emit a new match").
// Mirrors pkg/classifier's unexported matchesTaggingRule (duplicated rather than exported
// solely for this one caller, per pitfalls.md #1 — one ~15-line function).
func ruleConditionHolds(rule classifier.TaggingRule, ctx classifier.SessionTaggingContext) bool {
	if !rule.Enabled {
		return false
	}
	if rule.NamePattern != nil && !rule.NamePattern.MatchString(ctx.Name) {
		return false
	}
	if rule.BranchPattern != nil && !rule.BranchPattern.MatchString(ctx.Branch) {
		return false
	}
	if rule.PathPattern != nil && !rule.PathPattern.MatchString(ctx.Path) {
		return false
	}
	if rule.ProgramPattern != nil && !rule.ProgramPattern.MatchString(ctx.Program) {
		return false
	}
	for _, required := range rule.RequiredTags {
		if !slices.Contains(ctx.Tags, required) {
			return false
		}
	}
	return true
}

// removeTagValue returns tags with every occurrence of value removed, preserving order.
func removeTagValue(tags []string, value string) []string {
	out := make([]string, 0, len(tags))
	for _, t := range tags {
		if t != value {
			out = append(out, t)
		}
	}
	return out
}

// DropUnclassified removes UnclassifiedTag the moment any other tag is present (Epic 3.4) —
// codifies architecture.md's coexistence rule so Unclassified never lingers alongside a
// genuine classification, whether the real tag came from the sync fixpoint or (Phase 4) the
// LLM poller. Unclassified is never suppressible (ux.md), so this never touches Suppressed.
func (s State) DropUnclassified() {
	if !slices.Contains(*s.Tags, UnclassifiedTag) {
		return
	}
	hasOtherTag := false
	for _, t := range *s.Tags {
		if t != UnclassifiedTag {
			hasOtherTag = true
			break
		}
	}
	if !hasOtherTag {
		return
	}
	*s.Tags = removeTagValue(*s.Tags, UnclassifiedTag)
	if *s.Provenance != nil {
		delete(*s.Provenance, UnclassifiedTag)
	}
}

// ApplyLLMResult applies tags produced by the Phase 4 LLM fallback poller, attributing each
// surviving tag to ruleID (LlmSentinelRuleID in production) and otherwise following the exact
// same suppression/coexistence rules as the sync fixpoint path — see Story 4.3.2.
//
// Also retracts any tag this same ruleID previously applied but that is absent from this
// round's result — mirroring RetractStale's removal pattern, since that function
// deliberately skips LLM-sentinel-owned tags (nothing else retracts them). Without this, a
// session's classification drifting across poll ticks (e.g. Frontend -> Backend) would
// accumulate tags forever instead of replacing the old one.
func (s State) ApplyLLMResult(tags []string, ruleID string) {
	if *s.Provenance == nil {
		*s.Provenance = make(map[string]string)
	}
	kept := FilterSuppressed(slices.DeleteFunc(slices.Clone(tags), IsReservedTag), *s.Suppressed)
	keptSet := make(map[string]bool, len(kept))
	for _, tag := range kept {
		keptSet[tag] = true
		if !slices.Contains(*s.Tags, tag) {
			*s.Tags = append(*s.Tags, tag)
		}
		(*s.Provenance)[tag] = ruleID
	}

	for tag, owner := range *s.Provenance {
		if owner != ruleID || keptSet[tag] {
			continue
		}
		*s.Tags = removeTagValue(*s.Tags, tag)
		delete(*s.Provenance, tag)
	}

	s.DropUnclassified()
}
