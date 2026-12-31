package mcp

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/server/mcp/internal/mcptest"
	"github.com/tstapler/stapler-squad/server/mcp/mcpkit"
	"github.com/tstapler/stapler-squad/server/wakes"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/backlogdto"
)

// NewCore must hand the real storage to the peer-help and owner-action tools
// through newIdentityGatedModules. Not parallel: it sets a process-global wake
// deps provider and the config directory.
func TestNewCore_should_ReachTheStorageFromRequestOwnerAction_When_StorageIsWired(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "config.json"), []byte(`{"feature_flags":{"agent_wake_triggers":true}}`), 0o600))
	t.Setenv("STAPLER_SQUAD_TEST_DIR", dir)
	deps := &WakeToolDeps{Backend: newFakeWakeBackend(), Owners: fakeOwnerLookup{facts: map[string]wakes.OwnerFacts{}}}
	SetWakeToolDeps(func() *WakeToolDeps { return deps })
	t.Cleanup(func() { SetWakeToolDeps(nil) })

	storage := mcptest.NewTestBacklogStorage(t)
	item, err := storage.CreateBacklogItem(context.Background(), backlogdto.BacklogItemData{Title: "unlinked", Status: string(domain.BacklogStatusReady)})
	require.NoError(t, err)
	s := NewCore(&mcptest.StubStore{}, nil, nil, storage, nil, nil, nil, nil, nil)
	tool := s.GetTool(mcpkit.ToolRequestOwnerAction)
	require.NotNil(t, tool)

	res, err := tool.Handler(as(uuid.NewString()), mcptest.MakeToolReq(ownerActionArgs(item.ID)))
	require.NoError(t, err)

	assert.Equal(t, mcpkit.ErrPermissionDenied, mcptest.ResultCode(mcptest.ParseResult(t, res)), "an existing item this session is not linked to proves the storage reached the handler")
}

// NewCore must give create_guidance_request the answer-wake armer. Not parallel:
// same process globals as above.
func TestNewCore_should_ArmAnAnswerWake_FromCreateGuidanceRequest(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "config.json"), []byte(`{"feature_flags":{"agent_wake_triggers":true}}`), 0o600))
	t.Setenv("STAPLER_SQUAD_TEST_DIR", dir)
	backend := newFakeWakeBackend()
	SetWakeToolDeps(func() *WakeToolDeps { return &WakeToolDeps{Backend: backend} })
	t.Cleanup(func() { SetWakeToolDeps(nil) })

	s := NewCore(&mcptest.StubStore{}, nil, nil, mcptest.NewTestBacklogStorage(t), nil, nil, nil, nil, nil)
	tool := s.GetTool("create_guidance_request")
	require.NotNil(t, tool)
	sid := uuid.NewString()

	res, err := tool.Handler(as(sid), mcptest.MakeToolReq(map[string]any{"scope": "standalone", "question_text": "Wired?", "question_type": "yes-no"}))
	require.NoError(t, err)

	m := mcptest.ParseResult(t, res)
	assert.Equal(t, true, m["wake_on_answer"], "%v", m)
	require.Len(t, backend.scheduleCalls(), 1)
	assert.Equal(t, sid, backend.scheduleCalls()[0].Owner)
}
