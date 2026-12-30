package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/config"
	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/gen/proto/go/session/v1/sessionv1connect"
	serverauth "github.com/tstapler/stapler-squad/server/auth"
	"github.com/tstapler/stapler-squad/server/events"
	"github.com/tstapler/stapler-squad/server/middleware"
	"github.com/tstapler/stapler-squad/server/services/access"
	"github.com/tstapler/stapler-squad/server/services/backlogsvc"
	"github.com/tstapler/stapler-squad/session"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/backlogdto"
)

const ownerTestLocalToken = "local-api-token"

type ownerEnv struct {
	storage  *session.Storage
	backlog  sessionv1connect.BacklogServiceClient
	guidance sessionv1connect.GuidanceRequestServiceClient
	cookie   string // a live sign-in session
}

// newOwnerEnv serves the two services through the real local request chain on loopback,
// with require_local_auth off.
func newOwnerEnv(t *testing.T) *ownerEnv {
	t.Helper()
	storage := newGuidanceWiringStorage(t)
	backlog := backlogsvc.NewBacklogService(storage, nil, &config.Config{}, nil, nil, nil)
	t.Cleanup(backlog.Shutdown)
	guidanceSvc := newGuidanceRequestService(&ServerDependencies{Storage: storage, EventBus: events.NewEventBus(8), BacklogService: backlog})
	sessions := serverauth.NewSessionManager("")
	t.Cleanup(sessions.Close)
	cookie, err := sessions.CreateAuthSession(serverauth.SessionMethodLocalCode)
	require.NoError(t, err)

	srv := &Server{mux: http.NewServeMux()}
	srv.SetOwnerSessionValidator(sessions.ValidateAuthSession)
	srv.mux.Handle(sessionv1connect.NewBacklogServiceHandler(backlog))
	srv.mux.Handle(sessionv1connect.NewGuidanceRequestServiceHandler(guidanceSvc))
	ts := httptest.NewServer(srv.stampRequest(access.ListenerLocal, false)(srv.mux))
	t.Cleanup(ts.Close)
	return &ownerEnv{
		storage: storage, cookie: cookie,
		backlog:  sessionv1connect.NewBacklogServiceClient(ts.Client(), ts.URL),
		guidance: sessionv1connect.NewGuidanceRequestServiceClient(ts.Client(), ts.URL),
	}
}

func (e *ownerEnv) item(t *testing.T) string {
	t.Helper()
	ac, err := domain.SerializeAcCriteria([]domain.AcCriterion{{Index: 0, Text: "c", Status: domain.AcStatusPending}})
	require.NoError(t, err)
	item, err := e.storage.CreateBacklogItem(t.Context(), backlogdto.BacklogItemData{
		Title: "owner item", Status: string(domain.BacklogStatusInProgress), AcceptanceCriteria: ac,
	})
	require.NoError(t, err)
	dir := t.TempDir()
	_, err = e.storage.UpdateBacklogItem(t.Context(), item.ID, backlogdto.BacklogItemUpdate{PlanArtifactsPath: &dir}, nil)
	require.NoError(t, err)
	return item.ID
}

func (e *ownerEnv) question(t *testing.T, itemID, text string) string {
	t.Helper()
	parsed := uuid.MustParse(itemID)
	row, err := e.storage.CreateGuidanceRequest(t.Context(), domain.CreateGuidanceRequestInput{
		Scope: domain.RequestScopeBacklogItem, ItemID: &parsed, QuestionText: text, QuestionType: domain.QuestionTypeShortAnswer,
	})
	require.NoError(t, err)
	return row.ID
}

// ownerCalls are the owner-only actions, each on a fresh item.
var ownerCalls = map[string]func(*testing.T, *ownerEnv, http.Header) error{
	"waive a criterion": func(t *testing.T, e *ownerEnv, h http.Header) error {
		req := connect.NewRequest(&sessionv1.WaiveAcceptanceCriterionRequest{ItemId: e.item(t), Reason: "r"})
		copyHeader(req.Header(), h)
		_, err := e.backlog.WaiveAcceptanceCriterion(context.Background(), req)
		return err
	},
	"approve a plan": func(t *testing.T, e *ownerEnv, h http.Header) error {
		req := connect.NewRequest(&sessionv1.ApprovePlanRequest{ItemId: e.item(t)})
		copyHeader(req.Header(), h)
		_, err := e.backlog.ApprovePlan(context.Background(), req)
		return err
	},
	"reject a plan": func(t *testing.T, e *ownerEnv, h http.Header) error {
		req := connect.NewRequest(&sessionv1.RejectPlanRequest{ItemId: e.item(t), Reason: "r"})
		copyHeader(req.Header(), h)
		_, err := e.backlog.RejectPlan(context.Background(), req)
		return err
	},
	"answer an owner-action request": func(t *testing.T, e *ownerEnv, h http.Header) error {
		id := e.question(t, e.item(t), domain.OwnerActionQuestionPrefix+domain.FormatOwnerActionWaiver(0)+" waive?")
		req := connect.NewRequest(&sessionv1.AnswerGuidanceRequestRequest{Id: id, Answer: domain.OwnerActionWaiveResponse})
		copyHeader(req.Header(), h)
		_, err := e.guidance.AnswerGuidanceRequest(context.Background(), req)
		return err
	},
}

func copyHeader(dst, src http.Header) {
	for k, v := range src {
		dst[k] = v
	}
}

func TestOwnerActions_should_BeRefused_When_CallerHasNoSignInSession(t *testing.T) {
	t.Parallel()
	e := newOwnerEnv(t)
	callers := map[string]http.Header{
		"no credential":           {},
		"local token as bearer":   {"Authorization": {"Bearer " + ownerTestLocalToken}},
		"session token as bearer": {"Authorization": {"Bearer " + e.cookie}},
		"local token as cookie":   {"Cookie": {serverauth.AuthCookieName + "=" + ownerTestLocalToken}},
		"unknown cookie":          {"Cookie": {serverauth.AuthCookieName + "=stale"}},
	}
	for action, call := range ownerCalls {
		for caller, header := range callers {
			t.Run(action+"/"+caller, func(t *testing.T) {
				t.Parallel()
				err := call(t, e, header)
				assert.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err), "%v", err)
				assert.True(t, middleware.IsOwnerSignInRequired(err), "the UI needs the sign-in marker: %v", err)
			})
		}
	}
}

func TestOwnerActions_should_Apply_When_BrowserIsSignedIn(t *testing.T) {
	t.Parallel()
	e := newOwnerEnv(t)
	for action, call := range ownerCalls {
		t.Run(action, func(t *testing.T) {
			t.Parallel()
			assert.NoError(t, call(t, e, http.Header{"Cookie": {serverauth.AuthCookieName + "=" + e.cookie}}))
		})
	}
}

// Agents and headless callers hold no sign-in session; everything that is not an owner decision
// must keep working for them.
func TestNonOwnerActions_should_StayOpen_When_CallerHasNoSignInSession(t *testing.T) {
	t.Parallel()
	e := newOwnerEnv(t)
	itemID := e.item(t)

	_, err := e.backlog.GetBacklogItem(t.Context(), connect.NewRequest(&sessionv1.GetBacklogItemRequest{ItemId: itemID}))
	require.NoError(t, err)

	answer, err := e.guidance.AnswerGuidanceRequest(t.Context(), connect.NewRequest(&sessionv1.AnswerGuidanceRequestRequest{
		Id: e.question(t, itemID, "Which fixture?"), Answer: "the small one",
	}))
	require.NoError(t, err)
	assert.True(t, answer.Msg.GetApplied())
}
