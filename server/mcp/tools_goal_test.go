package mcp

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	mcpgo "github.com/mark3labs/mcp-go/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/pkg/events"
	"github.com/tstapler/stapler-squad/server/mcp/internal/mcptest"
	"github.com/tstapler/stapler-squad/server/mcp/mcpkit"
	"github.com/tstapler/stapler-squad/session"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/instance/fields"
	"github.com/tstapler/stapler-squad/session/sessiongoal"
	"github.com/tstapler/stapler-squad/session/workspacepeers"
)

// newTestGoalStorage creates a temporary Storage for goal tool tests.
func newTestGoalStorage(t *testing.T) *session.Storage {
	t.Helper()
	repo := session.NewTestEntRepository(t)

	storage, err := session.NewStorageWithRepository(repo)
	require.NoError(t, err)

	return storage
}

// makeGoalHandlers creates a goalHandlers with a test storage and eventBus.
func makeGoalHandlers(t *testing.T, store session.InstanceStore) (*goalHandlers, *events.EventBus) {
	t.Helper()
	storage := newTestGoalStorage(t)
	bus := events.NewEventBus(10)
	return &goalHandlers{
		storage:  storage,
		peers:    workspacepeers.New(storage),
		store:    store,
		eventBus: bus,
	}, bus
}

// makeTestInstance creates a minimal managed Instance for use in tests.
func makeTestInstance(title, uuid string) *instance.Instance {
	inst := instance.NewWithData(fields.Data{
		Title:   title,
		UUID:    uuid,
		Path:    "/tmp/test",
		Status:  domain.Paused,
		Program: "claude",
	})
	return inst
}

// ─── U-GO-19: TestSetSessionGoalMCP_validCallSetsGoalAndPublishesEvent ─────────

func TestSetSessionGoalMCP_validCallSetsGoalAndPublishesEvent(t *testing.T) {
	sessionUUID := "test-uuid-set-goal-19"
	inst := makeTestInstance("test-session", sessionUUID)
	store := &mcptest.StubStore{Instances: []*instance.Instance{inst}}

	storage := newTestGoalStorage(t)
	bus := events.NewEventBus(10)
	h := &goalHandlers{storage: storage, store: store, eventBus: bus}

	ctx := mcpkit.WithSessionUUID(context.Background(), sessionUUID)
	req := mcptest.MakeToolReq(map[string]interface{}{
		"goal":   "implement the feature",
		"status": "working",
	})

	// Subscribe to events before calling.
	eventsCh, _ := bus.Subscribe(ctx)

	result, err := h.setSessionGoal(ctx, req)
	require.NoError(t, err)
	require.NotNil(t, result)

	m := mcptest.ParseResult(t, result)
	assert.True(t, m["success"].(bool))

	// Verify goal was persisted.
	loaded, err := storage.GetSessionGoal(context.Background(), sessionUUID)
	require.NoError(t, err)
	assert.Equal(t, "implement the feature", loaded.Goal)
	assert.Equal(t, "working", loaded.Status)

	// Verify event was published.
	select {
	case ev := <-eventsCh:
		assert.NotNil(t, ev)
		assert.Contains(t, ev.UpdatedFields, "goal")
	case <-time.After(100 * time.Millisecond):
		t.Error("expected goal event to be published within 100ms")
	}
}

// ─── U-GO-20: TestSetSessionGoalMCP_validatesGoalStatusEnum ───────────────────

func TestSetSessionGoalMCP_validatesGoalStatusEnum(t *testing.T) {
	sessionUUID := "test-uuid-set-goal-20"
	inst := makeTestInstance("test-session", sessionUUID)
	store := &mcptest.StubStore{Instances: []*instance.Instance{inst}}
	h, _ := makeGoalHandlers(t, store)

	ctx := mcpkit.WithSessionUUID(context.Background(), sessionUUID)
	req := mcptest.MakeToolReq(map[string]interface{}{
		"goal":   "do something",
		"status": "invalid_status",
	})

	result, err := h.setSessionGoal(ctx, req)
	require.NoError(t, err)
	m := mcptest.ParseResult(t, result)
	assert.False(t, m["success"].(bool))
}

// ─── U-GO-21: TestSetSessionGoalMCP_usesSessionIDParamWhenProvided ────────────

func TestSetSessionGoalMCP_usesSessionIDParamWhenProvided(t *testing.T) {
	sessionUUID := "test-uuid-set-goal-21"
	inst := makeTestInstance("target-session", sessionUUID)
	store := &mcptest.StubStore{Instances: []*instance.Instance{inst}}
	storage := newTestGoalStorage(t)
	h := &goalHandlers{storage: storage, store: store, eventBus: events.NewEventBus(5)}

	// session_id is provided, so caller UUID from context should not be needed.
	ctx := context.Background() // no caller UUID
	req := mcptest.MakeToolReq(map[string]interface{}{
		"session_id": "target-session",
		"goal":       "goal via session_id param",
		"status":     "idle",
	})

	result, err := h.setSessionGoal(ctx, req)
	require.NoError(t, err)
	m := mcptest.ParseResult(t, result)
	assert.True(t, m["success"].(bool), "should succeed when session_id is provided")
}

// ─── U-GO-22: TestSetSessionGoalMCP_fallsBackToCallerUUIDWhenNoSessionIDParam ─

func TestSetSessionGoalMCP_fallsBackToCallerUUIDWhenNoSessionIDParam(t *testing.T) {
	sessionUUID := "test-uuid-set-goal-22"
	inst := makeTestInstance("test-session-22", sessionUUID)
	store := &mcptest.StubStore{Instances: []*instance.Instance{inst}}
	storage := newTestGoalStorage(t)
	h := &goalHandlers{storage: storage, store: store, eventBus: events.NewEventBus(5)}

	// No session_id param, but caller UUID is in context.
	ctx := mcpkit.WithSessionUUID(context.Background(), sessionUUID)
	req := mcptest.MakeToolReq(map[string]interface{}{
		"goal":   "fallback goal",
		"status": "idle",
	})

	result, err := h.setSessionGoal(ctx, req)
	require.NoError(t, err)
	m := mcptest.ParseResult(t, result)
	assert.True(t, m["success"].(bool))

	// Goal should be stored under the caller UUID.
	loaded, err := storage.GetSessionGoal(context.Background(), sessionUUID)
	require.NoError(t, err)
	assert.Equal(t, "fallback goal", loaded.Goal)
}

// ─── U-GO-23: TestSetSessionGoalMCP_returnsErrorWhenBothSourcesAbsent ─────────

func TestSetSessionGoalMCP_returnsErrorWhenBothSourcesAbsent(t *testing.T) {
	store := &mcptest.StubStore{}
	h, _ := makeGoalHandlers(t, store)

	// Neither session_id param nor caller UUID.
	ctx := context.Background()
	req := mcptest.MakeToolReq(map[string]interface{}{
		"goal": "a goal",
	})

	result, err := h.setSessionGoal(ctx, req)
	require.NoError(t, err)
	m := mcptest.ParseResult(t, result)
	assert.False(t, m["success"].(bool))
}

// ─── U-GO-24: TestGetSessionGoalMCP_returnsGoalForNamedSession ────────────────

func TestGetSessionGoalMCP_returnsGoalForNamedSession(t *testing.T) {
	sessionUUID := "test-uuid-get-goal-24"
	inst := makeTestInstance("named-session-24", sessionUUID)
	store := &mcptest.StubStore{Instances: []*instance.Instance{inst}}
	storage := newTestGoalStorage(t)
	h := &goalHandlers{storage: storage, store: store, eventBus: events.NewEventBus(5)}

	// Pre-set a goal.
	_, err := storage.SetSessionGoal(context.Background(), sessionUUID, "get goal test", sessiongoal.GoalStatusWorking, nil, "", "")
	require.NoError(t, err)

	req := mcptest.MakeToolReq(map[string]interface{}{
		"session_id": "named-session-24",
	})
	result, err := h.getSessionGoal(context.Background(), req)
	require.NoError(t, err)
	require.NotNil(t, result)
	require.NotEmpty(t, result.Content)

	tc, ok := result.Content[0].(mcpgo.TextContent)
	require.True(t, ok, "expected TextContent in result")

	var goalData sessiongoal.SessionGoalData
	require.NoError(t, json.Unmarshal([]byte(tc.Text), &goalData), "result should be valid SessionGoalData JSON")
	assert.Equal(t, "get goal test", goalData.Goal)
	assert.Equal(t, sessiongoal.GoalStatusWorking, goalData.Status)
	assert.Equal(t, sessionUUID, goalData.SessionUUID)
}

// ─── U-GO-25: TestGetSessionGoalMCP_returnsErrNotFoundWhenAbsent ──────────────

func TestGetSessionGoalMCP_returnsErrNotFoundWhenAbsent(t *testing.T) {
	sessionUUID := "test-uuid-get-goal-25"
	inst := makeTestInstance("session-no-goal", sessionUUID)
	store := &mcptest.StubStore{Instances: []*instance.Instance{inst}}
	h, _ := makeGoalHandlers(t, store)

	req := mcptest.MakeToolReq(map[string]interface{}{
		"session_id": "session-no-goal",
	})
	result, err := h.getSessionGoal(context.Background(), req)
	require.NoError(t, err)
	m := mcptest.ParseResult(t, result)
	assert.False(t, m["success"].(bool))
}

// ─── U-GO-26: TestUpdateSessionTaskMCP_updatesStatusAndPublishesEvent ─────────

func TestUpdateSessionTaskMCP_updatesStatusAndPublishesEvent(t *testing.T) {
	sessionUUID := "test-uuid-update-task-26"
	inst := makeTestInstance("session-update-task", sessionUUID)
	store := &mcptest.StubStore{Instances: []*instance.Instance{inst}}
	storage := newTestGoalStorage(t)
	bus := events.NewEventBus(10)
	h := &goalHandlers{storage: storage, store: store, eventBus: bus}

	// Pre-set a goal with tasks.
	tasks := []sessiongoal.TaskNode{
		{ID: "task-a", Title: "Task A", Status: sessiongoal.TaskStatusPending},
	}
	_, err := storage.SetSessionGoal(context.Background(), sessionUUID, "task update goal", sessiongoal.GoalStatusWorking, tasks, "", "")
	require.NoError(t, err)

	ctx := mcpkit.WithSessionUUID(context.Background(), sessionUUID)
	eventsCh, _ := bus.Subscribe(ctx)

	req := mcptest.MakeToolReq(map[string]interface{}{
		"task_id": "task-a",
		"status":  "done",
	})

	result, err := h.updateSessionTask(ctx, req)
	require.NoError(t, err)
	m := mcptest.ParseResult(t, result)
	assert.True(t, m["success"].(bool))

	// Verify updated in DB.
	loaded, err := storage.GetSessionGoal(context.Background(), sessionUUID)
	require.NoError(t, err)
	assert.Equal(t, sessiongoal.TaskStatusDone, loaded.Tasks[0].Status)

	// Verify event published.
	select {
	case ev := <-eventsCh:
		assert.NotNil(t, ev)
		assert.Contains(t, ev.UpdatedFields, "goal")
	case <-time.After(100 * time.Millisecond):
		t.Error("expected goal event to be published within 100ms")
	}
}

// ─── U-GO-27: TestUpdateSessionTaskMCP_callerUUIDMismatchReturnsError ─────────

func TestUpdateSessionTaskMCP_callerUUIDMismatchReturnsError(t *testing.T) {
	sessionUUID := "test-uuid-mismatch-27"
	differentUUID := "test-uuid-different-27"
	inst := makeTestInstance("session-mismatch", sessionUUID)
	store := &mcptest.StubStore{Instances: []*instance.Instance{inst}}
	storage := newTestGoalStorage(t)
	h := &goalHandlers{storage: storage, store: store, eventBus: events.NewEventBus(5)}

	// Goal belongs to sessionUUID.
	_, err := storage.SetSessionGoal(context.Background(), sessionUUID, "mismatch goal", sessiongoal.GoalStatusIdle, nil, "", "")
	require.NoError(t, err)

	// Call with differentUUID as caller.
	ctx := mcpkit.WithSessionUUID(context.Background(), differentUUID)
	req := mcptest.MakeToolReq(map[string]interface{}{
		"task_id": "any-task",
		"status":  "done",
	})

	result, err := h.updateSessionTask(ctx, req)
	require.NoError(t, err)
	m := mcptest.ParseResult(t, result)
	// Should fail because differentUUID has no goal (ErrNotFound → error result).
	assert.False(t, m["success"].(bool))
}

// ─── U-GO-28: TestUpdateSessionTaskMCP_missingTaskIDReturnsError ──────────────

func TestUpdateSessionTaskMCP_missingTaskIDReturnsError(t *testing.T) {
	sessionUUID := "test-uuid-missing-task-28"
	inst := makeTestInstance("session-missing-task", sessionUUID)
	store := &mcptest.StubStore{Instances: []*instance.Instance{inst}}
	storage := newTestGoalStorage(t)
	h := &goalHandlers{storage: storage, store: store, eventBus: events.NewEventBus(5)}

	_, err := storage.SetSessionGoal(context.Background(), sessionUUID, "a goal", sessiongoal.GoalStatusIdle, nil, "", "")
	require.NoError(t, err)

	ctx := mcpkit.WithSessionUUID(context.Background(), sessionUUID)
	req := mcptest.MakeToolReq(map[string]interface{}{
		"task_id": "nonexistent-task-id",
		"status":  "done",
	})

	result, err := h.updateSessionTask(ctx, req)
	require.NoError(t, err)
	m := mcptest.ParseResult(t, result)
	assert.False(t, m["success"].(bool))
}

// ─── U-GO-29: TestUpdateSessionTaskMCP_invalidStatusReturnsError ──────────────

func TestUpdateSessionTaskMCP_invalidStatusReturnsError(t *testing.T) {
	sessionUUID := "test-uuid-invalid-status-29"
	inst := makeTestInstance("session-invalid-status", sessionUUID)
	store := &mcptest.StubStore{Instances: []*instance.Instance{inst}}
	h, _ := makeGoalHandlers(t, store)

	ctx := mcpkit.WithSessionUUID(context.Background(), sessionUUID)
	req := mcptest.MakeToolReq(map[string]interface{}{
		"task_id": "any",
		"status":  "not_a_valid_status",
	})

	result, err := h.updateSessionTask(ctx, req)
	require.NoError(t, err)
	m := mcptest.ParseResult(t, result)
	assert.False(t, m["success"].(bool))
}
