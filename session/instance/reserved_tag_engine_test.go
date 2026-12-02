package instance

import (
	"slices"
	"testing"

	"github.com/tstapler/stapler-squad/pkg/classifier"
)

// A tagging rule that outputs a reserved tag never marks the session as server-run, even
// if such a rule reached the engine.
func TestApplyTagMatchesLocked_should_DropReservedTags(t *testing.T) {
	t.Parallel()
	inst := &Instance{Title: "s"}
	applyTagMatchesLocked(inst, []classifier.TagMatch{
		{Tag: TagBacklogWork, RuleID: "r1"},
		{Tag: "backlog:triage", RuleID: "r2"},
		{Tag: "Hotfix", RuleID: "r3"},
	})
	if !slices.Equal(inst.Tags, []string{"Hotfix"}) {
		t.Fatalf("tags = %v, want only Hotfix", inst.Tags)
	}
	if inst.RunsUnattended() {
		t.Fatal("a rule-applied tag made the session unattended")
	}
}
