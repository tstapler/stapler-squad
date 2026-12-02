package approvals

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/tstapler/stapler-squad/pkg/classifier"
	"github.com/tstapler/stapler-squad/session/instance"
)

// Workflow runs and backlog work sessions reach the approval handler like any other
// session: the rules decide, and the hook path is independent of the dialog tick.
func TestHandlePermissionRequest_should_ApplyTheRules_When_TheSessionIsAWorkflowRunOrBacklogWork(t *testing.T) {
	t.Parallel()
	for name, inst := range map[string]*instance.Instance{
		"workflow run":         {Title: "s", UUID: testSessionUUID, WorkflowID: "wf-1"},
		"backlog work session": {Title: "s", UUID: testSessionUUID, Tags: []string{instance.TagBacklogWork}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			finder := &fakeApprovalLiveInstanceFinder{inst: inst}
			for want, decision := range map[string]classifier.ClassificationDecision{
				"allow": classifier.AutoAllow,
				"deny":  classifier.AutoDeny,
			} {
				h, store := newTestHandler(5 * time.Second)
				h.SetClassifier(&countingClassifier{decision: decision})
				h.SetLiveInstanceFinder(finder)

				rr := postPermissionRequestWithCommand(t, h, "s", "Bash", "ls")

				assert.Equal(t, want, decisionBehavior(t, rr), decision)
				assert.Empty(t, store.ListAll(), "a rule decision never waits for a human")
			}
		})
	}
}
