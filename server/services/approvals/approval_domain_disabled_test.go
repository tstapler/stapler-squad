package approvals

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/tstapler/stapler-squad/pkg/classifier"
)

// server.go deliberately leaves the domain checker unwired; these pin that a nil
// checker changes nothing about the rule verdict on either hook path.
func TestHandlePermissionRequest_should_FollowTheRule_When_NoDomainCheckerIsWired(t *testing.T) {
	t.Parallel()
	h, store := newTestHandler(5 * time.Second)
	h.SetClassifier(&countingClassifier{decision: classifier.AutoAllow})
	h.SetLiveInstanceFinder(interactiveFinder())

	rr := postPermissionRequestWithCommand(t, h, "s", "Bash", newDomainCmd)

	assert.Equal(t, "allow", decisionBehavior(t, rr))
	assert.Empty(t, store.ListAll())
}

func TestPreToolUse_should_FollowTheRule_When_NoDomainCheckerIsWired(t *testing.T) {
	t.Parallel()
	got := preToolUseAs(t, interactiveFinder(), classifier.AutoAllow, nil, newDomainCmd)

	assert.Equal(t, "allow", got)
}
