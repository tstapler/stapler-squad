package instance

import (
	"slices"
	"testing"

	"github.com/tstapler/stapler-squad/pkg/classifier"
	"github.com/tstapler/stapler-squad/session/instance/fields"
	"github.com/tstapler/stapler-squad/session/tagging"
)

// A tagging rule that outputs a reserved tag never marks the session as server-run, even
// if such a rule reached the engine.
func TestApplyMatches_should_DropReservedTags(t *testing.T) {
	t.Parallel()
	inst := NewWithData(fields.Data{Title: "s"})
	inst.tagState().ApplyMatches([]classifier.TagMatch{
		{Tag: tagging.TagBacklogWork, RuleID: "r1"},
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
