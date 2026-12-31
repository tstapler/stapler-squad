package mcp

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	mcpserver "github.com/mark3labs/mcp-go/server"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/config"
	"github.com/tstapler/stapler-squad/server/mcp/internal/mcptest"
	"github.com/tstapler/stapler-squad/server/mcp/mcpkit"
	"github.com/tstapler/stapler-squad/server/wakes"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/backlogdto"
)

// askRig is a toolRig with ask_owner on at stage:tool and, when effects, stage:effects.
func askRig(t *testing.T, effects bool) *toolRig {
	t.Helper()
	r := newToolRig(t)
	r.cfg.ApplyFeatureFlagScope(config.AskOwnerFlag, config.AskOwnerStageUI, true)
	r.cfg.ApplyFeatureFlagScope(config.AskOwnerFlag, config.AskOwnerStageTool, true)
	r.cfg.ApplyFeatureFlagScope(config.AskOwnerFlag, config.AskOwnerStageEffects, effects)
	return r
}

func (r *toolRig) askItem(sessionUUID string, data backlogdto.BacklogItemData) string {
	r.t.Helper()
	data.Title = "ask item"
	if data.Status == "" {
		data.Status = string(domain.BacklogStatusInProgress)
	}
	item, err := r.storage.CreateBacklogItem(context.Background(), data)
	require.NoError(r.t, err)
	r.linkSession(item.ID, sessionUUID)
	return item.ID
}

func (r *toolRig) askRow(m map[string]any) *domain.GuidanceRequestData {
	r.t.Helper()
	require.Equal(r.t, true, m["success"], "%v", m)
	row, err := r.storage.GetGuidanceRequest(context.Background(), uuid.MustParse(m["request_id"].(string)))
	require.NoError(r.t, err)
	return row
}

func textQuestion(id string) map[string]any {
	return map[string]any{"id": id, "kind": "text", "prompt": "Which region " + id + "?"}
}

func askOwnerArgs(itemID string, questions ...map[string]any) map[string]any {
	qs := make([]any, len(questions))
	for i, q := range questions {
		qs[i] = q
	}
	args := map[string]any{"title": "Decisions", "questions": qs}
	if itemID != "" {
		args["item_id"] = itemID
	}
	return args
}

func (r *toolRig) pendingAsks(scope domain.RequestScope, key string) []*domain.GuidanceRequestData {
	r.t.Helper()
	rows, _, _, err := r.storage.ListPendingGuidanceRequests(context.Background(), scope, key, 10)
	require.NoError(r.t, err)
	return rows
}

func errorText(m map[string]any) string {
	e, _ := m["error"].(map[string]any)
	s, _ := e["message"].(string)
	return s
}

func TestAskOwner_should_StoreOneSessionAsk_And_ArmAnswerWake(t *testing.T) {
	t.Parallel()
	r := askRig(t, false)
	sid := uuid.NewString()
	args := askOwnerArgs("", textQuestion("a"), textQuestion("b"))
	args["context"] = map[string]any{"markdown": "password is hunter2", "diff": "+hunter2", "links": []any{"https://example.com/?k=hunter2"}}

	m := r.call(as(sid), mcpkit.ToolAskOwner, args)
	row := r.askRow(m)

	assert.Equal(t, domain.RequestScopeSession, row.Scope)
	assert.Equal(t, sid, row.AskerSessionUUID)
	assert.Equal(t, "Decisions", row.QuestionText)
	assert.NotContains(t, row.ContextJSON, "hunter2")
	assert.Contains(t, row.ContextJSON, "[redacted]")
	assert.Equal(t, true, m["wake_on_answer"])
	calls := r.backend.scheduleCalls()
	require.Len(t, calls, 1)
	assert.Equal(t, domain.GuidanceAnsweredSpec{GuidanceRequestID: row.ID}, calls[0].Spec)

	again := r.call(as(sid), mcpkit.ToolAskOwner, askOwnerArgs("", textQuestion("c")))
	assert.Equal(t, row.ID, again["request_id"], "one open ask per session")
	assert.Equal(t, true, again["reused"])
}

func TestAskOwner_should_ResolveServerTargets_When_EffectsAreOn(t *testing.T) {
	t.Parallel()
	r := askRig(t, true)
	sid := uuid.NewString()
	plan := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(plan, domain.PlanHashRequiredFile), []byte("# plan"), 0o600))
	itemID := r.askItem(sid, backlogdto.BacklogItemData{
		AcceptanceCriteria: `[{"index":0,"text":"macOS proof","status":"pending"}]`,
		PlanArtifactsPath:  plan,
		RepoPath:           plan,
	})

	row := r.askRow(r.call(as(sid), mcpkit.ToolAskOwner, askOwnerArgs(itemID,
		map[string]any{"id": "w", "kind": "waive_criterion", "prompt": "Waive?", "criterion": float64(0)},
		map[string]any{"id": "p", "kind": "plan_review", "prompt": "Approve?"},
		map[string]any{"id": "d", "kind": "item_disposition", "prompt": "Close?"},
	)))

	spec, err := domain.ParseStoredAskSpec(row.AskSpecJSON, row.ContextJSON)
	require.NoError(t, err)
	planHash, err := domain.PlanContentHash(os.DirFS(plan))
	require.NoError(t, err)
	want := []string{domain.CriterionTextHash("macOS proof"), planHash, domain.ItemStatusHash(string(domain.BacklogStatusInProgress))}
	require.Len(t, spec.Questions, 3)
	for i, q := range spec.Questions {
		require.NotNil(t, q.Target, q.ID)
		assert.Equal(t, want[i], q.Target.Hash, q.ID)
		assert.Equal(t, itemID, q.Target.ItemID, q.ID)
	}
}

func TestAskOwner_should_RejectAndStoreNothing(t *testing.T) {
	t.Parallel()
	r := askRig(t, true)
	sid := uuid.NewString()
	keptHash := domain.CriterionTextHash("kept")
	itemID := r.askItem(sid, backlogdto.BacklogItemData{AcceptanceCriteria: domain.AcCriteriaJSON(`[` +
		`{"index":0,"text":"done","status":"done"},{"index":1,"text":"waived","status":"waived"},` +
		`{"index":2,"text":"kept","status":"pending","owner_kept_text_hash":"` + keptHash + `"}]`)})
	foreign, err := r.storage.CreateBacklogItem(context.Background(), backlogdto.BacklogItemData{Title: "other", Status: string(domain.BacklogStatusReady)})
	require.NoError(t, err)
	waive := func(n float64) map[string]any {
		return map[string]any{"id": "w", "kind": "waive_criterion", "prompt": "Waive?", "criterion": n}
	}
	unknownTop := askOwnerArgs(itemID, textQuestion("a"))
	unknownTop["effect"] = "waive"
	withTarget := textQuestion("a")
	withTarget["target"] = map[string]any{"item_id": itemID, "hash": "x"}
	withLabel := textQuestion("a")
	withLabel["button_text"] = "Do it"

	cases := map[string]struct {
		args map[string]any
		code string
		text string
	}{
		"done criterion":    {askOwnerArgs(itemID, waive(0)), mcpkit.ErrInvalidArgument, "already done"},
		"waived criterion":  {askOwnerArgs(itemID, waive(1)), mcpkit.ErrInvalidArgument, "already waived"},
		"kept criterion":    {askOwnerArgs(itemID, waive(2)), mcpkit.ErrInvalidArgument, "chose to keep"},
		"missing criterion": {askOwnerArgs(itemID, waive(9)), mcpkit.ErrInvalidArgument, "not on this item"},
		"no plan":           {askOwnerArgs(itemID, map[string]any{"id": "p", "kind": "plan_review", "prompt": "Approve?"}), mcpkit.ErrInvalidArgument, "no plan"},
		"unknown field":     {unknownTop, mcpkit.ErrInvalidArgument, "unknown field"},
		"agent target":      {askOwnerArgs(itemID, withTarget), mcpkit.ErrInvalidArgument, "set by the server"},
		"agent button text": {askOwnerArgs(itemID, withLabel), mcpkit.ErrInvalidArgument, "unknown field"},
		"no questions":      {askOwnerArgs(itemID), mcpkit.ErrInvalidArgument, "questions"},
		"effect, no item":   {askOwnerArgs("", map[string]any{"id": "d", "kind": "item_disposition", "prompt": "Close?"}), mcpkit.ErrInvalidArgument, "needs item_id"},
		"unlinked item":     {askOwnerArgs(foreign.ID, textQuestion("a")), mcpkit.ErrPermissionDenied, ""},
	}
	for name, tc := range cases {
		m := r.call(as(sid), mcpkit.ToolAskOwner, tc.args)
		assert.Equal(t, tc.code, mcptest.ResultCode(m), "%s: %v", name, m)
		assert.Contains(t, errorText(m), tc.text, name)
	}
	assert.Empty(t, r.backend.scheduleCalls())
	assert.Empty(t, r.pendingAsks(domain.RequestScopeBacklogItem, itemID))
}

func TestAskOwner_should_FollowFlagStages(t *testing.T) {
	t.Parallel()
	sid := uuid.NewString()

	off := newToolRig(t)
	assert.Equal(t, mcpkit.CodeFlagOff, mcptest.ResultCode(off.call(as(sid), mcpkit.ToolAskOwner, askOwnerArgs("", textQuestion("a")))), "default off")
	off.cfg.ApplyFeatureFlagScope(config.AskOwnerFlag, config.AskOwnerStageUI, true)
	assert.Equal(t, mcpkit.CodeFlagOff, mcptest.ResultCode(off.call(as(sid), mcpkit.ToolAskOwner, askOwnerArgs("", textQuestion("a")))), "ui only")

	r := askRig(t, false)
	itemID := r.askItem(sid, backlogdto.BacklogItemData{})
	disposition := map[string]any{"id": "d", "kind": "item_disposition", "prompt": "Close?"}
	m := r.call(as(sid), mcpkit.ToolAskOwner, askOwnerArgs(itemID, textQuestion("a"), disposition))
	assert.Equal(t, mcpkit.CodeFlagOff, mcptest.ResultCode(m), "effect kinds need stage:effects")
	assert.Empty(t, r.backend.scheduleCalls())
	r.askRow(r.call(as(sid), mcpkit.ToolAskOwner, askOwnerArgs(itemID, textQuestion("a"))))
}

func TestAskOwner_should_KeepTheStoredAsk_When_TheFlagIsRolledBack(t *testing.T) {
	t.Parallel()
	for _, stage := range []string{config.AskOwnerStageTool, config.AskOwnerStageUI} {
		t.Run(stage, func(t *testing.T) {
			t.Parallel()
			r := askRig(t, false)
			sid := uuid.NewString()
			row := r.askRow(r.call(as(sid), mcpkit.ToolAskOwner, askOwnerArgs("", textQuestion("a"))))

			r.cfg.ApplyFeatureFlagScope(config.AskOwnerFlag, stage, false)
			m := r.call(as(sid), mcpkit.ToolAskOwner, askOwnerArgs("", textQuestion("b")))

			assert.Equal(t, mcpkit.CodeFlagOff, mcptest.ResultCode(m), "no new writes")
			open := r.pendingAsks(domain.RequestScopeSession, sid)
			require.Len(t, open, 1)
			assert.Equal(t, row.ID, open[0].ID, "the existing row stays open")
		})
	}
}

func TestAskOwner_should_GateOnIdentityAndRole(t *testing.T) {
	t.Parallel()
	r := askRig(t, false)
	sid := uuid.NewString()
	args := askOwnerArgs("", textQuestion("a"))

	unverified := mcpkit.WithSessionUUID(context.Background(), sid)
	assert.Equal(t, mcpkit.CodeIdentityUnverified, mcptest.ResultCode(r.call(unverified, mcpkit.ToolAskOwner, args)))
	for _, role := range []mcpkit.CallerRole{mcpkit.RoleReview, mcpkit.RoleDiagnose} {
		r.roles[sid] = role
		assert.Equal(t, mcpkit.ErrPermissionDenied, mcptest.ResultCode(r.call(as(sid), mcpkit.ToolAskOwner, args)), role)
	}
	r.roles[sid] = mcpkit.RoleTriage
	r.askRow(r.call(as(sid), mcpkit.ToolAskOwner, args))
}

func TestAskOwner_should_WithdrawOnlyANewAsk_When_TheWakeCannotBeArmed(t *testing.T) {
	t.Parallel()
	r := askRig(t, false)
	sid := uuid.NewString()
	fail := func(int, wakes.ScheduleRequest) error { return errors.New("no more wakes") }

	r.backend.scheduleErr = fail
	m := r.call(as(sid), mcpkit.ToolAskOwner, askOwnerArgs("", textQuestion("a")))
	assert.Equal(t, false, m["success"], "%v", m)
	assert.Empty(t, r.pendingAsks(domain.RequestScopeSession, sid))

	r.backend.scheduleErr = nil
	first := r.askRow(r.call(as(sid), mcpkit.ToolAskOwner, askOwnerArgs("", textQuestion("b"))))
	r.backend.scheduleErr = fail
	again := r.call(as(sid), mcpkit.ToolAskOwner, askOwnerArgs("", textQuestion("b")))
	assert.Equal(t, first.ID, again["request_id"])
	assert.Equal(t, "no more wakes", again["wake_unavailable"])
	row, err := r.storage.GetGuidanceRequest(context.Background(), uuid.MustParse(first.ID))
	require.NoError(t, err)
	assert.Nil(t, row.CancelledAt)
}

func TestAskOwner_should_RefuseSettledOrUnreadableSubjects(t *testing.T) {
	t.Parallel()
	r := askRig(t, true)
	sid := uuid.NewString()
	plan := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(plan, domain.PlanHashRequiredFile), []byte("# plan"), 0o600))
	review := map[string]any{"id": "p", "kind": "plan_review", "prompt": "Approve?"}

	cases := map[string]struct {
		item backlogdto.BacklogItemData
		text string
	}{
		"done item":     {backlogdto.BacklogItemData{Status: string(domain.BacklogStatusDone)}, "already done"},
		"approved plan": {backlogdto.BacklogItemData{PlanApproved: true, PlanArtifactsPath: plan, RepoPath: plan}, "already approved"},
		"outside roots": {backlogdto.BacklogItemData{PlanArtifactsPath: plan}, "outside the allowed directories"},
		"no plan.md":    {backlogdto.BacklogItemData{PlanArtifactsPath: plan + "/none", RepoPath: plan}, "cannot be hashed"},
	}
	for name, tc := range cases {
		m := r.call(as(sid), mcpkit.ToolAskOwner, askOwnerArgs(r.askItem(sid, tc.item), review))
		assert.Contains(t, errorText(m), tc.text, "%s: %v", name, m)
	}
}

func TestAskOwner_should_RefuseAQuestionAlreadyAnsweredOnTheItem(t *testing.T) {
	t.Parallel()
	r := askRig(t, false)
	sid := uuid.NewString()
	itemID := r.askItem(sid, backlogdto.BacklogItemData{})
	row := r.askRow(r.call(as(sid), mcpkit.ToolAskOwner, askOwnerArgs(itemID, textQuestion("a"))))
	applied, err := r.storage.AnswerAsk(context.Background(), uuid.MustParse(row.ID),
		[]domain.AskAnswer{{QuestionID: "a", Text: "eu"}},
		[]domain.AskEffectResult{{QuestionID: "a", Status: domain.AskEffectNone}}, "answered")
	require.NoError(t, err)
	require.True(t, applied)

	m := r.call(as(sid), mcpkit.ToolAskOwner, askOwnerArgs(itemID, textQuestion("a")))

	assert.Equal(t, mcpkit.ErrInvalidArgument, mcptest.ResultCode(m), "%v", m)
	assert.Contains(t, errorText(m), "already answered")
}

func TestAskOwner_should_NotArmAWake_ForAOneShotCaller(t *testing.T) {
	t.Parallel()
	r := askRig(t, false)
	sid := uuid.NewString()
	r.owners.facts[sid] = wakes.OwnerFacts{Exists: true, OneShot: true}

	m := r.call(as(sid), mcpkit.ToolAskOwner, askOwnerArgs("", textQuestion("a")))

	r.askRow(m)
	assert.Nil(t, m["wake_on_answer"], "%v", m)
	assert.Contains(t, m["wake_unavailable"], "one-shot")
	assert.Empty(t, r.backend.scheduleCalls())
}

func TestAskOwner_should_KeepTheAsk_When_AnotherSessionTookItOverDuringArming(t *testing.T) {
	t.Parallel()
	r := askRig(t, false)
	sid, other := uuid.NewString(), uuid.NewString()
	spec, err := domain.NewAskSpec(domain.AskSpec{Title: "t", Questions: []domain.AskQuestion{{ID: "b", Kind: domain.AskKindText, Prompt: "B?"}}})
	require.NoError(t, err)
	r.backend.scheduleErr = func(int, wakes.ScheduleRequest) error {
		_, _, takeErr := r.storage.CreateAsk(context.Background(), domain.CreateAskInput{
			Spec: spec, SessionUUID: sid, AskerSessionUUID: other, AskerPolicy: domain.AskerTakesOver,
		})
		require.NoError(t, takeErr)
		return errors.New("not yours")
	}

	row := r.askRow(r.call(as(sid), mcpkit.ToolAskOwner, askOwnerArgs("", textQuestion("a"))))

	assert.Equal(t, other, row.AskerSessionUUID)
	assert.Nil(t, row.CancelledAt)
}

func TestAskOwner_should_AnnounceOnlyANewStandingAsk(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		scheduleErr error
		oneShot     bool
		want        int
	}{
		"armed":    {want: 1},
		"refused":  {scheduleErr: wakes.ErrUnavailable, want: 0},
		"one-shot": {oneShot: true, want: 1},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := askRig(t, false)
			sid := uuid.NewString()
			r.owners.facts[sid] = wakes.OwnerFacts{Exists: true, OneShot: tc.oneShot}
			var announced []string
			r.storage.SetGuidanceCreatedHook(func(_ context.Context, d *domain.GuidanceRequestData) { announced = append(announced, d.ID) })
			r.backend.scheduleErr = func(call int, _ wakes.ScheduleRequest) error {
				if call == 1 {
					assert.Empty(t, announced, "announced before the wake was armed")
				}
				return tc.scheduleErr
			}

			r.call(as(sid), mcpkit.ToolAskOwner, askOwnerArgs("", textQuestion("a")))
			assert.Len(t, announced, tc.want)
			if tc.want == 1 {
				r.call(as(sid), mcpkit.ToolAskOwner, askOwnerArgs("", textQuestion("a")))
				assert.Len(t, announced, 1, "a reused ask is not announced again")
			}
		})
	}
}

func TestAskOwner_should_RefuseWhatItCannotDoSafely(t *testing.T) {
	t.Parallel()
	sid := uuid.NewString()
	withContext := askOwnerArgs("", textQuestion("a"))
	withContext["context"] = map[string]any{"markdown": "m"}

	noRedactor := askRig(t, false)
	noRedactor.server = mcpserver.NewMCPServer("test", "0.0.0")
	registerAskOwnerTool(noRedactor.server, &askOwnerHandlers{
		peerHelpHandlers: &peerHelpHandlers{
			gate:  &mcpkit.CallerIdentityGate{Metrics: noRedactor.metrics, RoleOf: func(context.Context, string) mcpkit.CallerRole { return mcpkit.RoleWork }},
			flags: wakeFlags{cfg: func() *config.Config { return noRedactor.cfg }},
			deps:  func() *WakeToolDeps { return noRedactor.deps }, storage: noRedactor.storage,
		},
		asks: noRedactor.storage,
	})
	assert.Equal(t, mcpkit.CodeUnavailable, mcptest.ResultCode(noRedactor.call(as(sid), mcpkit.ToolAskOwner, withContext)))
	assert.Empty(t, noRedactor.pendingAsks(domain.RequestScopeSession, sid))

	noTrigger := askRig(t, false)
	noTrigger.cfg.FeatureFlags[config.WakeTriggersFlag] = false
	assert.Equal(t, mcpkit.CodeFlagOff, mcptest.ResultCode(noTrigger.call(as(sid), mcpkit.ToolAskOwner, withContext)))

	noDispatcher := askRig(t, false)
	noDispatcher.deps = nil
	assert.Equal(t, mcpkit.CodeUnavailable, mcptest.ResultCode(noDispatcher.call(as(sid), mcpkit.ToolAskOwner, withContext)))
}

// gatedOwners fails the first lookup once released; later lookups succeed.
type gatedOwners struct {
	calls            atomic.Int32
	entered, release chan struct{}
}

func (g *gatedOwners) Owner(context.Context, string) (wakes.OwnerFacts, error) {
	if g.calls.Add(1) == 1 {
		close(g.entered)
		<-g.release
		return wakes.OwnerFacts{}, errors.New("transient")
	}
	return wakes.OwnerFacts{Exists: true}, nil
}

func TestAskOwner_should_NotWithdrawARetrysAsk_When_TheFirstCallFails(t *testing.T) {
	t.Parallel()
	r := askRig(t, false)
	sid := uuid.NewString()
	owners := &gatedOwners{entered: make(chan struct{}), release: make(chan struct{})}
	r.deps.Owners = owners
	call := func() chan map[string]any {
		done := make(chan map[string]any, 1)
		tool := r.server.GetTool(mcpkit.ToolAskOwner)
		go func() {
			res, err := tool.Handler(as(sid), mcptest.MakeToolReq(askOwnerArgs("", textQuestion("a"))))
			assert.NoError(t, err)
			done <- mcptest.ParseResult(t, res)
		}()
		return done
	}
	release := sync.OnceFunc(func() { close(owners.release) })
	t.Cleanup(release)

	first := call()
	<-owners.entered
	retry := call()
	select {
	case m := <-retry:
		t.Fatalf("the retry ran inside the first call's create-to-withdraw window: %v", m)
	case <-time.After(200 * time.Millisecond):
	}
	release()
	<-first

	row := r.askRow(<-retry)
	assert.Nil(t, row.CancelledAt)
}
