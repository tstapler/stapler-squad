package instance

import "github.com/tstapler/stapler-squad/session/tagging"

// instance_tags.go contains tag management delegation methods for Instance.
// All methods delegate to TagManager with stateMutex protection.

// ensureTagManager lazily initializes the tagManager if it was not set up
// (e.g., when Instance is created via struct literal in tests).
// Must be called with stateMutex held.
func (i *Instance) ensureTagManager() {
	if !i.tagManager.Bound() {
		i.tagManager = tagging.NewManager(&i.Tags)
	}
}

// tagState is the instance's tag fields for the tagging package. The caller holds i.mu.
func (i *Instance) tagState() tagging.State {
	return tagging.State{Tags: &i.Tags, Provenance: &i.RuleTagProvenance, Suppressed: &i.SuppressedRuleTags}
}

// AddTag adds a tag to the instance. Delegates to TagManager.Add.
// Returns ErrTagTooLong if the tag exceeds MaxTagLength, or ErrDuplicateTag if it already exists.
func (i *Instance) AddTag(tag string) error {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.ensureTagManager()
	err := i.tagManager.Add(tag)
	if err == nil {
		i.tagState().ClearSuppression(tag)
		i.snapshot.Store(BuildSnapshot(i))
	}
	return err
}

// RemoveTag removes a tag from the instance. Delegates to TagManager.Remove.
func (i *Instance) RemoveTag(tag string) {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.ensureTagManager()
	i.tagState().SuppressIfProvenanced(tag)
	i.tagManager.Remove(tag)
	i.snapshot.Store(BuildSnapshot(i))
}

// HasTag returns true if the instance has the specified tag. Delegates to TagManager.Has.
func (i *Instance) HasTag(tag string) bool {
	i.mu.RLock()
	defer i.mu.RUnlock()
	if !i.tagManager.Bound() {
		// Fallback for struct-literal created instances (read-only path, no init needed)
		for _, t := range i.Tags {
			if t == tag {
				return true
			}
		}
		return false
	}
	return i.tagManager.Has(tag)
}

// GetTags returns a copy of the instance's tags. Delegates to TagManager.All.
func (i *Instance) GetTags() []string {
	i.mu.RLock()
	defer i.mu.RUnlock()
	if !i.tagManager.Bound() {
		// Fallback for struct-literal created instances (read-only path)
		result := make([]string, len(i.Tags))
		copy(result, i.Tags)
		return result
	}
	return i.tagManager.All()
}

// SetTags replaces all tags with a new deduplicated set. Delegates to TagManager.Set.
// Returns ErrTagTooLong on the first tag that exceeds MaxTagLength.
//
// This is the Tag Editor Modal's actual save path (TagEditor.tsx's handleSave -> UpdateSession
// RPC -> instance.SetTags) — see plan.md Story 3.2.1's Blocker 2 lineage. Diffs old vs. new
// tags and applies the exact same suppression/provenance bookkeeping as RemoveTag/AddTag,
// via the shared suppressIfProvenanced/clearSuppression helpers, all under this one lock
// acquisition (no separate lock, no calling the public RemoveTag/AddTag methods themselves).
func (i *Instance) SetTags(tags []string) error {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.ensureTagManager()

	if err := i.tagState().Replace(&i.tagManager, tags); err != nil {
		return err
	}

	i.snapshot.Store(BuildSnapshot(i))
	return nil
}

// ApplyLLMTagResult applies tags produced by the Phase 4 LLM fallback poller
// (headless.GenerateSessionTags), attributing each surviving tag to ruleID (llmSentinelRuleID
// in production) and otherwise following the exact same suppression/coexistence rules as the
// sync fixpoint path (reclassifyTagsLocked, instance_actor_setters.go) — see Story 4.3.2. The
// poller is an external caller rather than an actor setter, so this takes i.mu itself, the
// same direct-lock pattern AddTag/RemoveTag/SetTags already use.
//
// Also retracts any tag this same ruleID previously applied but that is absent from this
// round's result — mirroring retractStaleTagsLocked's removal pattern, since that function
// deliberately skips LLM-sentinel-owned tags (nothing else retracts them). Without this, a
// session's classification drifting across poll ticks (e.g. Frontend -> Backend) would
// accumulate tags forever instead of replacing the old one.
func (i *Instance) ApplyLLMTagResult(tags []string, ruleID string) {
	i.mu.Lock()
	defer i.mu.Unlock()

	i.tagState().ApplyLLMResult(tags, ruleID)

	i.snapshot.Store(BuildSnapshot(i))
}

// IsOneShot returns true for sessions that should NOT be auto-retried.
// Triage, review and diagnose sessions run exactly once; retrying them could corrupt
// backlog state by re-triggering lifecycle transitions, and a revived diagnose
// session re-runs its prompt (and re-bills it) every health tick.
func IsOneShot(inst *Instance) bool {
	return inst.HasTag("backlog:triage") || inst.HasTag("backlog:review") || inst.HasTag("backlog:diagnose")
}
