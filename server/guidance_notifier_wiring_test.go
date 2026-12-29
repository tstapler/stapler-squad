package server

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/envtest"
	"github.com/tstapler/stapler-squad/session/domain"
)

func TestWireDepsIntoServer_should_NotifyTheOwner_When_AQuestionIsCreated(t *testing.T) {
	envtest.NewIsolatedStateDir(t)
	deps, err := BuildDependencies()
	require.NoError(t, err)
	newShutdownOnCleanupServer(t, "localhost:0", deps)
	ch, _ := deps.EventBus.Subscribe(t.Context())

	row, err := deps.Storage.CreateGuidanceRequest(context.Background(), domain.CreateGuidanceRequestInput{
		Scope: domain.RequestScopeStandalone, QuestionText: "Wired?", QuestionType: domain.QuestionTypeYesNo,
	})
	require.NoError(t, err)

	// The hook publishes synchronously, so the event is already buffered.
	var announced []string
	for len(ch) > 0 {
		if ev := <-ch; ev.NotificationID == "guidance-"+row.ID {
			announced = append(announced, ev.NotificationID)
		}
	}
	assert.Len(t, announced, 1)
}
