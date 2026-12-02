package instance

import "testing"

// A reserved tag in a classifier's answer never reaches the session.
func TestApplyLLMTagResult_should_DropReservedTags(t *testing.T) {
	t.Parallel()
	inst := &Instance{Title: "test"}

	inst.ApplyLLMTagResult([]string{TagBacklogWork, "backlog:review", "Feature"}, LlmSentinelRuleID)

	if inst.HasTag(TagBacklogWork) || inst.HasTag("backlog:review") {
		t.Fatalf("reserved tag applied: %v", inst.GetTags())
	}
	if !inst.HasTag("Feature") {
		t.Fatalf("ordinary tag lost: %v", inst.GetTags())
	}
	if inst.RunsUnattended() {
		t.Fatal("a classifier answer made the session unattended")
	}
}
