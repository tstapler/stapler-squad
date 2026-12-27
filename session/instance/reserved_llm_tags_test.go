package instance

import (
	"testing"

	"github.com/tstapler/stapler-squad/session/instance/fields"
	"github.com/tstapler/stapler-squad/session/tagging"
)

// A reserved tag in a classifier's answer never reaches the session.
func TestApplyLLMTagResult_should_DropReservedTags(t *testing.T) {
	t.Parallel()
	inst := NewWithData(fields.Data{Title: "test"})

	inst.ApplyLLMTagResult([]string{tagging.TagBacklogWork, "backlog:review", "Feature"}, tagging.LlmSentinelRuleID)

	if inst.HasTag(tagging.TagBacklogWork) || inst.HasTag("backlog:review") {
		t.Fatalf("reserved tag applied: %v", inst.GetTags())
	}
	if !inst.HasTag("Feature") {
		t.Fatalf("ordinary tag lost: %v", inst.GetTags())
	}
	if inst.RunsUnattended() {
		t.Fatal("a classifier answer made the session unattended")
	}
}
