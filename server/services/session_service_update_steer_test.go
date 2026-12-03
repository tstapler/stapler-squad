package services

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/server/services/access"
	"github.com/tstapler/stapler-squad/server/services/auditkit"
	"github.com/tstapler/stapler-squad/server/services/fsops/memfs"
	"github.com/tstapler/stapler-squad/server/services/internal/svctest"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/backlogdto"
	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/proccontract"
	"github.com/tstapler/stapler-squad/session/writelease"
)

// steerRecordingPM captures SendKeys traffic and reports one pane change after
// each write so writelease.SubmitDriverContent's settle/confirm polls succeed.
type steerRecordingPM struct {
	proccontract.ProcessManager
	mu      sync.Mutex
	sent    []string
	pending bool
}

func (r *steerRecordingPM) GetSessionIdentifier() string         { return "" }
func (r *steerRecordingPM) GetPanePID() (int32, error)           { return 0, errors.New("no pane") }
func (r *steerRecordingPM) HasSession() bool                     { return true }
func (r *steerRecordingPM) IsAlive() bool                        { return true }
func (r *steerRecordingPM) HasMeaningfulContent(string) bool     { return false }
func (r *steerRecordingPM) FilterBanners(c string) (string, int) { return c, 0 }
func (r *steerRecordingPM) SendKeys(keys string) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.sent = append(r.sent, keys)
	r.pending = true
	return len(keys), nil
}

func (r *steerRecordingPM) HasUpdated() (bool, bool, string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.pending {
		r.pending = false
		return true, false, "updated"
	}
	return false, false, ""
}

func (r *steerRecordingPM) writes() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.sent...)
}

// TestUpdateSessionSteer_ShouldSucceedOnMain_WhenHiddenLinkedReviewSession is the
// Task 5.2d characterization (T-RO-22): UpdateSession accepts a steer to a
// hidden review session linked to a backlog item (on main without any request
// record; since PR 5u through the typed, audited path, which needs the request
// record the real server chain stamps). The read-only guard must keep this
// path working for exactly this shape (O7). It also pins the
// durable "live review link" predicate the typed steer path will implement:
// the session's newest item_session row is a review row with no EndedAt, and
// the instance is live.
//
// The instance is backed by a recording ProcessManager, so the test needs no PTY.
func TestUpdateSessionSteer_ShouldSucceedOnMain_WhenHiddenLinkedReviewSession(t *testing.T) {
	fix := setupForkTestFixture(t)
	ctx := context.Background()
	sink := auditkit.NewAuditSink(func() (string, error) { return "/cfg", nil }, auditkit.WithAuditFS(memfs.New()))
	t.Cleanup(sink.Close)
	fix.svc.featureFlagSvc.SetAudit(sink, nil)

	const sessionUUID = "hidden-review-steer-uuid"
	pm := &steerRecordingPM{}
	inst := instance.NewStartedInstanceForTest(t, "hidden-review-session", pm)
	inst.UUID = sessionUUID
	inst.Path = t.TempDir()
	inst.Status = domain.Active
	inst.Program = "claude"
	inst.Hidden = true
	inst.CreatedAt = time.Now()
	inst.UpdatedAt = time.Now()
	svctest.AddInstanceToPoller(fix.poller, inst)

	item, err := fix.storage.CreateBacklogItem(ctx, backlogdto.BacklogItemData{
		Title:  "Awaiting review",
		Status: string(domain.BacklogStatusReview),
	})
	require.NoError(t, err)
	_, err = fix.storage.CreateItemSession(ctx, backlogdto.ItemSessionData{
		ItemID:      item.ID,
		SessionUUID: sessionUUID,
		SessionRole: instance.SessionRoleReview,
	})
	require.NoError(t, err)

	// Live review link predicate: newest row is an un-ended review row, instance live.
	link, err := fix.storage.GetItemSessionBySessionUUID(ctx, sessionUUID)
	require.NoError(t, err)
	assert.Equal(t, instance.SessionRoleReview, link.Role)
	assert.Nil(t, link.EndedAt, "the review row must be un-ended")
	assert.True(t, inst.Started(), "the instance must be live")
	assert.True(t, inst.Snapshot().Hidden, "the session is hidden")

	msg := "re-check the acceptance criteria"
	// The hidden-steer path evaluates the rebinding verdict from the stamped
	// request record, as the production chain provides it.
	cfg := VerdictServiceConfig("localhost:8543", nil)
	reqCtx := StampedContext(t, &cfg, access.ListenerLocal, false, "localhost:8543", nil)
	resp, err := fix.svc.UpdateSession(reqCtx, connect.NewRequest(&sessionv1.UpdateSessionRequest{
		Id:           inst.Title,
		SteerMessage: &msg,
	}))
	require.NoError(t, err)
	require.NotNil(t, resp.Msg.Session)
	assert.Equal(t, []string{msg, writelease.EnterKeySequence}, pm.writes())
}

// CapturePaneContent reports no capture so submit confirmation falls back to HasUpdated.
func (r *steerRecordingPM) CapturePaneContent() (string, error) {
	return "", errors.New("capture unsupported by fake")
}
