package services

import (
	"context"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/server/services/internal/svctest"
	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/tagging"
)

// A client cannot opt an interactive session into the server's unattended handling.
func TestCreateSession_should_RejectReservedMarkers_When_TheRequestComesFromAClient(t *testing.T) {
	t.Parallel()
	storage := svctest.CreateTestStorage(t)
	svc := newCreateTestService(t, storage)

	for name, req := range map[string]*sessionv1.CreateSessionRequest{
		"workflow id":  {Title: "a", Path: t.TempDir(), WorkflowId: "wf-1"},
		"work tag":     {Title: "b", Path: t.TempDir(), Tags: []string{tagging.TagBacklogWork}},
		"review tag":   {Title: "c", Path: t.TempDir(), Tags: []string{"ok", tagging.TagBacklogReview}},
		"triage tag":   {Title: "d", Path: t.TempDir(), Tags: []string{"backlog:triage"}},
		"diagnose tag": {Title: "e", Path: t.TempDir(), Tags: []string{"backlog:diagnose"}},
		"revision tag": {Title: "f", Path: t.TempDir(), Tags: []string{tagging.TagBacklogRevision}},
	} {
		_, err := svc.CreateSession(context.Background(), connect.NewRequest(req))
		require.Error(t, err, name)
		assertConnectCode(t, err, connect.CodeInvalidArgument)
	}
}

func TestRejectReservedCreation_should_AllowTheServer_When_TheContextIsServerOrigin(t *testing.T) {
	t.Parallel()
	assert.NoError(t, instance.RejectReservedCreation(instance.WithServerOrigin(context.Background()), []string{tagging.TagBacklogWork}, "wf-1"))
	assert.Error(t, instance.RejectReservedCreation(context.Background(), []string{tagging.TagBacklogWork}, ""))
	assert.Error(t, instance.RejectReservedCreation(context.Background(), nil, "wf-1"))
	assert.NoError(t, instance.RejectReservedCreation(context.Background(), []string{"source:mcp", "pr:x"}, ""))
}

func TestApplyTagsUpdate_should_RefuseReservedTagChanges_When_AClientSetsTags(t *testing.T) {
	t.Parallel()
	inst := instance.NewScrollGateInstanceForTest(t, "pi", false, 0)
	require.NoError(t, inst.SetTags([]string{tagging.TagBacklogWork, "mine"}))

	changed, err := applyTagsUpdate(&sessionv1.UpdateSessionRequest{Tags: []string{"other", tagging.TagBacklogWork}}, inst)
	require.NoError(t, err)
	assert.True(t, changed)
	assert.ElementsMatch(t, []string{"other", tagging.TagBacklogWork}, inst.GetTags(), "a replace that keeps the server's tag is fine")

	for _, tags := range [][]string{{"other"}, {""}} {
		_, err = applyTagsUpdate(&sessionv1.UpdateSessionRequest{Tags: tags}, inst)
		require.Error(t, err, "dropping the server's tag is refused with a clear error")
		assertConnectCode(t, err, connect.CodeInvalidArgument)
		assert.Contains(t, err.Error(), "cannot be removed")
		assert.Contains(t, inst.GetTags(), tagging.TagBacklogWork)
	}

	plain := instance.NewScrollGateInstanceForTest(t, "pi", false, 0)
	_, err = applyTagsUpdate(&sessionv1.UpdateSessionRequest{Tags: []string{"backlog:triage"}}, plain)
	require.Error(t, err)
	assertConnectCode(t, err, connect.CodeInvalidArgument)
	assert.NotContains(t, plain.GetTags(), "backlog:triage")
	assert.False(t, plain.RunsUnattended())
}
