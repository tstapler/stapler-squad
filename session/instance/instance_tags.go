package instance

import "github.com/tstapler/stapler-squad/session/tagging"

// instance_tags.go contains tag management delegation methods for Instance.
// All methods delegate to tagging.Manager under i.mu.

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

// AddTag adds a tag to the instance. Delegates to tagging.Manager.Add.
// Returns tagging.ErrTagTooLong if the tag exceeds tagging.MaxTagLength, or tagging.ErrDuplicateTag if it already exists.
func (i *Instance) AddTag(tag string) error {
	i.mu().Lock()
	defer i.mu().Unlock()
	i.ensureTagManager()
	err := i.tagManager.Add(tag)
	if err == nil {
		i.tagState().ClearSuppression(tag)
		i.snapshot().Store(BuildSnapshot(i))
	}
	return err
}

// RemoveTag removes a tag from the instance. Delegates to tagging.Manager.Remove.
func (i *Instance) RemoveTag(tag string) {
	i.mu().Lock()
	defer i.mu().Unlock()
	i.ensureTagManager()
	i.tagState().SuppressIfProvenanced(tag)
	i.tagManager.Remove(tag)
	i.snapshot().Store(BuildSnapshot(i))
}

// HasTag returns true if the instance has the specified tag. Delegates to tagging.Manager.Has.
func (i *Instance) HasTag(tag string) bool {
	i.mu().RLock()
	defer i.mu().RUnlock()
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

// GetTags returns a copy of the instance's tags. Delegates to tagging.Manager.All.
func (i *Instance) GetTags() []string {
	i.mu().RLock()
	defer i.mu().RUnlock()
	if !i.tagManager.Bound() {
		// Fallback for struct-literal created instances (read-only path)
		result := make([]string, len(i.Tags))
		copy(result, i.Tags)
		return result
	}
	return i.tagManager.All()
}

// SetTags replaces all tags with a new deduplicated set. Delegates to tagging.Manager.Set.
// Returns tagging.ErrTagTooLong on the first tag that exceeds tagging.MaxTagLength.
// This is the Tag Editor's save path; it applies the same suppression bookkeeping as
// RemoveTag/AddTag under one lock acquisition.
func (i *Instance) SetTags(tags []string) error {
	i.mu().Lock()
	defer i.mu().Unlock()
	i.ensureTagManager()

	if err := i.tagState().Replace(&i.tagManager, tags); err != nil {
		return err
	}

	i.snapshot().Store(BuildSnapshot(i))
	return nil
}

// ApplyLLMTagResult applies the LLM tag poller's result under i.mu (see
// tagging.State.ApplyLLMResult); the poller is not an actor setter, so it locks directly.
func (i *Instance) ApplyLLMTagResult(tags []string, ruleID string) {
	i.mu().Lock()
	defer i.mu().Unlock()

	i.tagState().ApplyLLMResult(tags, ruleID)

	i.snapshot().Store(BuildSnapshot(i))
}

// IsOneShot returns true for sessions that should NOT be auto-retried.
// Triage, review and diagnose sessions run exactly once; retrying them could corrupt
// backlog state by re-triggering lifecycle transitions, and a revived diagnose
// session re-runs its prompt (and re-bills it) every health tick.
func IsOneShot(inst *Instance) bool {
	return inst.HasTag("backlog:triage") || inst.HasTag("backlog:review") || inst.HasTag("backlog:diagnose")
}
