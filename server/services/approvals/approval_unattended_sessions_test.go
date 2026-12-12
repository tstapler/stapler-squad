package approvals

import (
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/tstapler/stapler-squad/pkg/classifier"
	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/instance/fields"
	"github.com/tstapler/stapler-squad/session/tagging"
)

// The approval hook treats a workflow run or backlog work session as it does any TUI
// session (a prompt a person can answer), and a one-shot session as headless. The two
// outcomes differ, so this fails if the session type stops being read.
func TestHandlePermissionRequest_should_ReadTheSessionType_When_ADomainCannotBeChecked(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		inst      *instance.Instance
		wantAsked bool
	}{
		"workflow run":         {instance.NewWithData(fields.Data{Title: "s", UUID: testSessionUUID, WorkflowID: "wf-1"}), true},
		"backlog work session": {instance.NewWithData(fields.Data{Title: "s", UUID: testSessionUUID, Tags: []string{tagging.TagBacklogWork}}), true},
		"one-shot session":     {instance.NewWithData(fields.Data{Title: "s", UUID: testSessionUUID, OneShot: true}), false},
		"review session":       {instance.NewWithData(fields.Data{Title: "s", UUID: testSessionUUID, Tags: []string{tagging.TagBacklogReview}}), false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			// Fake clock: the handler timeout must not race the resolver goroutine on real time.
			synctest.Test(t, func(t *testing.T) {
				h, store := newTestHandler(5 * time.Second)
				h.SetClassifier(&countingClassifier{decision: classifier.AutoAllow})
				h.SetDomainChecker(failingDomainChecker())
				h.SetLiveInstanceFinder(&fakeApprovalLiveInstanceFinder{inst: tc.inst})
				var queued <-chan struct{}
				if tc.wantAsked {
					queued = resolveWhenQueued(t, store)
				}

				rr := postPermissionRequestWithCommand(t, h, "s", "Bash", newDomainCmd)

				if tc.wantAsked {
					<-queued
					assert.Equal(t, "test cleanup", decisionMessage(t, rr))
					return
				}
				assert.Equal(t, "allow", decisionBehavior(t, rr))
				assert.Empty(t, store.ListAll())
			})
		})
	}
}
