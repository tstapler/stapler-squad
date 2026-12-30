package questionkit

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/server/services/secretscan"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/panereply"
)

// guidance_request_hook_mirror.go mirrors AskUserQuestion hooks into durable
// GuidanceRequest rows (ADR-003). The mirror is best effort: it never delays
// or changes the hook's reply, and PendingQuestionStore stays the in-memory
// verified-proof cache for the keystroke path.

// guidanceMirrorBound caps how long the hook path waits for the mirror write.
const guidanceMirrorBound = 250 * time.Millisecond

// SupersedeGrace separates questions asked together (parallel tool calls) from a
// later question, which proves the earlier dialog is no longer on screen.
const SupersedeGrace = 10 * time.Second

const supersedeBound = 5 * time.Second

// Failure reasons of guidance_mirror_failed_total.
const (
	MirrorFailTimeout    = "timeout"
	MirrorFailError      = "error"
	MirrorFailCapped     = "cap_exceeded"
	mirrorFailNoPayload  = "no_payload"
	mirrorFailBadPayload = "invalid_payload"
)

type GuidanceMirrorStore interface {
	CreateMirroredGuidanceRequest(ctx context.Context, req domain.GuidanceRequest, capLimit int) (*domain.GuidanceRequestData, error)
	CancelGuidanceRequest(ctx context.Context, id uuid.UUID, reason string) (bool, error)
	GetGuidanceRequest(ctx context.Context, id uuid.UUID) (*domain.GuidanceRequestData, error)
	ListAllPendingGuidanceRequests(ctx context.Context) ([]*domain.GuidanceRequestData, error)
	ListOpenGuidanceRequestsByAsker(ctx context.Context, askerSessionUUID string, sources ...domain.QuestionSource) ([]*domain.GuidanceRequestData, error)
	PurgeTerminalGuidanceQuestions(ctx context.Context, cutoff time.Time) (int, error)
}

// GuidanceHookMirror writes, clears and re-hydrates hook-source guidance rows.
type GuidanceHookMirror struct {
	store   GuidanceMirrorStore
	pending *PendingQuestionStore
	bound   time.Duration
	failed  func(reason string)
	cleared func(reason string)
	// capture takes one fresh pane capture; nil disables on-demand re-verification.
	capture func(ctx context.Context, sessionUUID string) (string, error)
	// retireCard moves a cleared question's card out of Needs you; nil leaves it.
	retireCard func(rowID string)
	// enabled is read on every Mirror call so a live flag flip applies without a restart.
	enabled func() bool
	grace   time.Duration
}

// SetBound overrides the write bound; tests lengthen it for a race-instrumented store or shorten it to prove the give-up.
func (m *GuidanceHookMirror) SetBound(d time.Duration) { m.bound = d }

// SetSupersedeGrace overrides SupersedeGrace; tests use it to skip the wait.
func (m *GuidanceHookMirror) SetSupersedeGrace(d time.Duration) { m.grace = d }

// ForgetPending drops key from the in-memory pending store the mirror rehydrates.
func (m *GuidanceHookMirror) ForgetPending(key QuestionKey) { m.pending.Forget(key) }

// SetCardRetirer installs what moves the card of a question cleared by a terminal
// answer or a vanished dialog out of Needs you (UX-AC26: it flips, then settles).
func (m *GuidanceHookMirror) SetCardRetirer(fn func(rowID string)) { m.retireCard = fn }

// SetPaneCapture installs the capture used to re-verify open rows at the cap.
func (m *GuidanceHookMirror) SetPaneCapture(fn func(ctx context.Context, sessionUUID string) (string, error)) {
	m.capture = fn
}

// NewGuidanceHookMirror builds the mirror. failed and cleared count
// guidance_mirror_failed_total and guidance_mirror_cleared_total; either may be nil.
// enabled reports the rollout flag and is read on every Mirror call.
func NewGuidanceHookMirror(store GuidanceMirrorStore, pending *PendingQuestionStore, failed, cleared func(reason string), enabled func() bool) *GuidanceHookMirror {
	return &GuidanceHookMirror{store: store, pending: pending, bound: guidanceMirrorBound, failed: failed, cleared: cleared, enabled: enabled, grace: SupersedeGrace}
}

// HookMirrorRequest is one AskUserQuestion to mirror.
type HookMirrorRequest struct {
	SessionUUID string
	// HookCallID is the hook's tool_use_id; empty falls back to the payload hash.
	HookCallID string
	Asked      AskedQuestion
	// Replyable is true when the sender proof verified and the shape is single-select
	// or the measured tabbed multi-question dialog (AskedQuestion.Tabbed).
	Replyable bool
}

// route is live_keystroke for a verified single-select. A view-only row stays
// unrouted: ValidateDelivery admits read_only only with a stale, saved_for_later
// or failed state, none of which describes an open, never-attempted question.
func (r HookMirrorRequest) route() domain.DeliveryRoute {
	if r.Replyable {
		return domain.DeliveryRouteLiveKeystroke
	}
	return ""
}

// Enabled reports whether the rollout flag currently allows mirroring.
func (m *GuidanceHookMirror) Enabled() bool { return m.enabled == nil || m.enabled() }

// Mirror writes the row within the bound and returns its id. Any failure is
// counted and logged and yields ok=false; the caller carries on without a row.
func (m *GuidanceHookMirror) Mirror(req HookMirrorRequest) (id string, ok bool) {
	// Flag off writes no durable row, so the hook path stays exactly the legacy one (ADR-008).
	if m.enabled != nil && !m.enabled() {
		return "", false
	}
	payload, err := redactedPayload(req.Asked.Payload)
	if err != nil {
		m.fail(mirrorFailBadPayload, req.SessionUUID, err)
		return "", false
	}
	if payload.IsZero() {
		m.fail(mirrorFailNoPayload, req.SessionUUID, nil)
		return "", false
	}
	gr, err := domain.NewGuidanceRequest(domain.GuidanceRequestParams{
		Scope: domain.RequestScopeSession, SessionUUID: req.SessionUUID, Source: domain.QuestionSourceHook,
		AskerSessionUUID: req.SessionUUID, Payload: payload, HookCallID: domain.HookCallID(req.HookCallID),
		DeliveryRoute: req.route(),
	})
	if err != nil {
		m.fail(mirrorFailBadPayload, req.SessionUUID, err)
		return "", false
	}
	ctx, cancel := context.WithTimeout(context.Background(), m.bound)
	defer cancel()
	type result struct {
		row *domain.GuidanceRequestData
		err error
	}
	done := make(chan result, 1) // buffered so a late write never blocks its goroutine
	go func() {
		row, cerr := m.store.CreateMirroredGuidanceRequest(ctx, gr, 0)
		if errors.Is(cerr, domain.ErrPendingCapExceeded) && m.supersedeOlder(ctx, req.SessionUUID, "")+m.reverifyOpen(ctx, req.SessionUUID) > 0 {
			row, cerr = m.store.CreateMirroredGuidanceRequest(ctx, gr, 0)
		}
		done <- result{row, cerr}
		if cerr == nil && row != nil {
			// After the reply, so tidying old rows never spends the hook path's bound.
			after, stop := context.WithTimeout(context.WithoutCancel(ctx), supersedeBound)
			defer stop()
			m.supersedeOlder(after, req.SessionUUID, row.ID)
		}
	}()
	select {
	case res := <-done:
		switch {
		case errors.Is(res.err, domain.ErrPendingCapExceeded):
			m.fail(MirrorFailCapped, req.SessionUUID, res.err)
		case res.err != nil:
			m.fail(MirrorFailError, req.SessionUUID, res.err)
		default:
			return res.row.ID, true
		}
	case <-ctx.Done():
		m.fail(MirrorFailTimeout, req.SessionUUID, ctx.Err())
	}
	return "", false
}

// supersedeOlder cancels the session's open rows asked well before now, keeping
// keepID (the row just written or re-fired) and any dialog the pane still shows,
// and returns how many it cleared.
func (m *GuidanceHookMirror) supersedeOlder(ctx context.Context, sessionUUID, keepID string) int {
	rows, err := m.store.ListOpenGuidanceRequestsByAsker(ctx, sessionUUID, domain.QuestionSourceHook)
	if err != nil {
		log.Warn("[GuidanceMirror] could not list superseded rows", "session", sessionUUID, "err", err)
		return 0
	}
	cleared := 0
	for _, row := range rows {
		if row.ID == keepID || time.Since(row.CreatedAt) < m.grace || m.onScreen(ctx, row) {
			continue
		}
		if err := m.Clear(ctx, row.ID, domain.CancelReasonDialogReplaced); err != nil {
			log.Warn("[GuidanceMirror] superseded row not cleared", "row", row.ID, "err", err)
			continue
		}
		cleared++
	}
	return cleared
}

// onScreen reports that a fresh capture shows row's own dialog.
func (m *GuidanceHookMirror) onScreen(ctx context.Context, row *domain.GuidanceRequestData) bool {
	if m.capture == nil {
		return false
	}
	capture, err := m.capture(ctx, row.AskerSessionUUID)
	return JudgeRow(row, capture, err) == VerdictMatch
}

func (m *GuidanceHookMirror) fail(reason, sessionUUID string, err error) {
	if m.failed != nil {
		m.failed(reason)
	}
	log.Warn("[GuidanceMirror] hook question not mirrored", "reason", reason, "session", sessionUUID, "err", err)
}

// redactedPayload re-validates p with every text field scanned for secrets.
func redactedPayload(p domain.QuestionPayload) (domain.QuestionPayload, error) {
	if p.IsZero() {
		return p, nil
	}
	qs := p.Questions()
	for i := range qs {
		qs[i].Text, _ = secretscan.RedactSecrets(qs[i].Text)
		qs[i].Header, _ = secretscan.RedactSecrets(qs[i].Header)
		for j := range qs[i].Options {
			qs[i].Options[j].Label, _ = secretscan.RedactSecrets(qs[i].Options[j].Label)
			qs[i].Options[j].Description, _ = secretscan.RedactSecrets(qs[i].Options[j].Description)
		}
	}
	return domain.NewQuestionPayload(qs)
}

// DialogFromRow rebuilds the on-screen dialog of a replyable hook row: one
// single-select question that passes the same label rules as a live parse.
func DialogFromRow(row *domain.GuidanceRequestData) (panereply.QuestionDialog, bool) {
	if row.Source != domain.QuestionSourceHook || row.DeliveryRoute != domain.DeliveryRouteLiveKeystroke {
		return panereply.QuestionDialog{}, false
	}
	payload, err := domain.ParseQuestionPayload([]byte(row.QuestionsJSON))
	if err != nil {
		return panereply.QuestionDialog{}, false
	}
	qs := payload.Questions()
	if len(qs) != 1 || qs[0].MultiSelect || qs[0].Header == "" {
		return panereply.QuestionDialog{}, false
	}
	labels := make([]string, len(qs[0].Options))
	for i, o := range qs[0].Options {
		labels[i] = o.Label
	}
	if !replyableLabels(labels) {
		return panereply.QuestionDialog{}, false
	}
	return panereply.QuestionDialog{Question: qs[0].Text, Header: qs[0].Header, Labels: labels}, true
}

// TabbedFromRow returns the questions of a replyable hook row in the measured
// tabbed shape. It is the identity the router and the descriptor builder share:
// such a row is answered by the stepwise driver and re-verified with
// panereply.ParseTabbedFrame, never panereply.DialogMatch.
func TabbedFromRow(row *domain.GuidanceRequestData) ([]panereply.TabbedQuestion, bool) {
	if row.Source != domain.QuestionSourceHook || row.DeliveryRoute != domain.DeliveryRouteLiveKeystroke || row.QuestionsJSON == "" {
		return nil, false
	}
	payload, err := domain.ParseQuestionPayload([]byte(row.QuestionsJSON))
	if err != nil {
		return nil, false
	}
	qs := tabbedQuestions(payload)
	return qs, tabbedReplyable(payload)
}

// TabbedHeadersMatch reports whether a capture shows a recognised tabbed frame
// whose tab headers are the row's.
func TabbedHeadersMatch(qs []panereply.TabbedQuestion) func(capture string) bool {
	return func(capture string) bool {
		f, ok := panereply.ParseTabbedFrame(capture)
		if !ok || len(f.Tabs) != len(qs) {
			return false
		}
		for i, t := range f.Tabs {
			if t.Header != strings.Join(strings.Fields(qs[i].Header), " ") {
				return false
			}
		}
		return true
	}
}

// register puts a durable row back in the verified-proof cache. The row id is
// the question id, so a card rendered before a restart still addresses it.
func (m *GuidanceHookMirror) register(row *domain.GuidanceRequestData) bool {
	dialog, ok := DialogFromRow(row)
	if !ok || row.AskerSessionUUID == "" {
		return false
	}
	m.pending.Register(PendingQuestion{
		QuestionID: row.ID, SessionUUID: row.AskerSessionUUID, Dialog: dialog, Token: QuestionToken(dialog.Question),
	})
	return true
}

// Rehydrate re-registers every open replyable hook row after a restart and
// returns how many it registered. It writes nothing to a pane: the claim path
// re-verifies panereply.DialogMatch before any byte, so a dialog that changed
// while the service was down fails closed as STALE.
func (m *GuidanceHookMirror) Rehydrate(ctx context.Context) (int, error) {
	rows, err := m.store.ListAllPendingGuidanceRequests(ctx)
	if err != nil {
		return 0, fmt.Errorf("rehydrate pending questions: %w", err)
	}
	n := 0
	for _, row := range rows {
		if m.register(row) {
			n++
		}
	}
	return n, nil
}

// EnsureRegistered re-registers one open hook row whose cache entry expired
// (the cache TTL is shorter than a row may stay answerable). It reports
// whether the key is now registered.
func (m *GuidanceHookMirror) EnsureRegistered(ctx context.Context, key QuestionKey) bool {
	if _, ok := m.pending.Peek(key); ok {
		return true
	}
	id, err := uuid.Parse(key.QuestionID)
	if err != nil {
		return false
	}
	row, err := m.store.GetGuidanceRequest(ctx, id)
	if err != nil || row.Status() != domain.GuidanceRequestStatusPending || row.AskerSessionUUID != key.SessionUUID {
		return false
	}
	return m.register(row)
}

// Clear cancels one mirrored row because its dialog was resolved elsewhere and
// drops its cache entry, so terminal-answered questions never hold a cap slot.
func (m *GuidanceHookMirror) Clear(ctx context.Context, rowID string, reason domain.CancelReason) error {
	id, err := uuid.Parse(rowID)
	if err != nil {
		return fmt.Errorf("clear mirror: %w", err)
	}
	row, err := m.store.GetGuidanceRequest(ctx, id)
	if err != nil {
		return fmt.Errorf("clear mirror %s: %w", rowID, err)
	}
	applied, err := m.store.CancelGuidanceRequest(ctx, id, reason.String())
	if err != nil {
		return err
	}
	m.pending.Forget(QuestionKey{SessionUUID: row.AskerSessionUUID, QuestionID: rowID})
	if applied && m.cleared != nil {
		m.cleared(reason.String())
	}
	if applied && m.retireCard != nil && reason != domain.CancelReasonSessionEnded {
		m.retireCard(rowID)
	}
	return nil
}

// ClearByHookCall clears the open hook row of one tool call (a PostToolUse receipt).
func (m *GuidanceHookMirror) ClearByHookCall(ctx context.Context, sessionUUID, hookCallID string, reason domain.CancelReason) error {
	if hookCallID == "" {
		return nil
	}
	rows, err := m.store.ListOpenGuidanceRequestsByAsker(ctx, sessionUUID, domain.QuestionSourceHook)
	if err != nil {
		return err
	}
	for _, row := range rows {
		if string(row.HookCallID) == hookCallID {
			if cerr := m.Clear(ctx, row.ID, reason); cerr != nil {
				return cerr
			}
		}
	}
	return nil
}

// ClearGoneForSession clears the session's open rows whose dialog the pane shows
// gone or replaced. A turn-boundary hook can name the wrong session (shared
// directory, nested claude), so the pane decides.
func (m *GuidanceHookMirror) ClearGoneForSession(ctx context.Context, sessionUUID string) {
	m.reverifyOpen(ctx, sessionUUID)
}

// reverifyOpen takes one capture per open hook row of the session and clears the
// rows whose dialog is gone or replaced, so rows the sampler stopped watching
// cannot starve the cap (Task 3.3g). It is one pass, not a poll, and returns
// how many rows it cleared.
func (m *GuidanceHookMirror) reverifyOpen(ctx context.Context, sessionUUID string) int {
	if m.capture == nil {
		return 0
	}
	rows, err := m.store.ListOpenGuidanceRequestsByAsker(ctx, sessionUUID, domain.QuestionSourceHook)
	if err != nil {
		log.Warn("[GuidanceMirror] cap re-verification could not list rows", "session", sessionUUID, "err", err)
		return 0
	}
	cleared := 0
	for _, row := range rows {
		capture, cerr := m.capture(ctx, sessionUUID)
		reason, terminal := JudgeRow(row, capture, cerr).cancelReason()
		if !terminal {
			continue
		}
		if err := m.Clear(ctx, row.ID, reason); err != nil {
			log.Warn("[GuidanceMirror] cap re-verification clear failed", "row", row.ID, "err", err)
			continue
		}
		cleared++
	}
	return cleared
}

// ClearOpenForSession clears every open hook row of a session: a PostToolUse
// receipt for AskUserQuestion means its current dialog was answered in the
// terminal, and any older open row's dialog is necessarily gone too. Rows
// already answered through the pane are not open, so they are untouched.
func (m *GuidanceHookMirror) ClearOpenForSession(ctx context.Context, sessionUUID string, reason domain.CancelReason) error {
	rows, err := m.store.ListOpenGuidanceRequestsByAsker(ctx, sessionUUID, domain.QuestionSourceHook)
	if err != nil {
		return err
	}
	for _, row := range rows {
		if cerr := m.Clear(ctx, row.ID, reason); cerr != nil {
			return cerr
		}
	}
	return nil
}

// PurgeTerminalQuestions blanks questions_json of rows that ended over 30 days ago.
func (m *GuidanceHookMirror) PurgeTerminalQuestions(ctx context.Context, now time.Time) (int, error) {
	return m.store.PurgeTerminalGuidanceQuestions(ctx, now.Add(-domain.GuidanceQuestionsRetention))
}
