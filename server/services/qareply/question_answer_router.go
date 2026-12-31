package qareply

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/tstapler/stapler-squad/server/middleware"
	"github.com/tstapler/stapler-squad/server/services/questionkit"

	"connectrpc.com/connect"
	"github.com/google/uuid"

	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/server/services/access"
	"github.com/tstapler/stapler-squad/server/services/flagsvc"
	"github.com/tstapler/stapler-squad/server/services/guidance"
	"github.com/tstapler/stapler-squad/server/services/notifyactions"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/tmux"
)

// question_answer_router.go is the AnswerRouter of ADR-005: it picks a delivery
// route for an ANSWER_QUESTION by session state and runs it. It is the
// QuestionReplier behind the dispatcher. Nothing here revives a session: the
// resume and read_only routes only store the answer, and the operator resumes
// through Open session (see .claude/rules/noarchivedrevival.md).

// detailHumanActive is the NOT_SENT detail when a person is typing in the pane.
const detailHumanActive = "human_active"

// detailAnswerInFlight is the NOT_SENT detail while another answer to the same
// question is being typed.
const detailAnswerInFlight = "answer_in_flight"

// answerPhase is how alive the session of a question is.
type answerPhase uint8

const (
	phaseUnknown  answerPhase = iota // not found: deleted or never existed
	phaseLive                        // running; its dialog can take a keystroke
	phaseStopped                     // suspended, stopped or crashed; not archived
	phaseArchived                    // deliberately retired
)

// routedSession is a session lookup result.
type routedSession struct {
	inst  *instance.Instance
	phase answerPhase
}

type answerSessionFinder func(sessionID string) routedSession

// AnswerFlags resolves the flag composition that gates an answer on route.
type AnswerFlags interface {
	Answer(route flagsvc.AnswerRoute) bool
}

// AnswerRouterDeps are the collaborators of the router. Nil members disable
// what needs them: no Rows means no durable routes and no delivery state.
type AnswerRouterDeps struct {
	Rows questionkit.AnswerRows
	// Mirror re-registers an expired hook question; nil uses Ports.InstalledMirror.
	Mirror *questionkit.GuidanceHookMirror
	Acks   questionkit.DeliverySink
}

// AnswerRouter implements QuestionReplier over the ADR-005 ladder.
type AnswerRouter struct {
	sessions  answerSessionFinder
	questions pendingQuestionPeeker
	reopen    func(questionkit.PendingQuestion)
	ensure    func(ctx context.Context, key questionkit.QuestionKey) bool
	hidden    replyFunc
	visible   func() *PaneReplyCore
	guard     *access.HumanActiveGuard
	flags     AnswerFlags
	rows      questionkit.AnswerRows
	// typing holds the question IDs with a keystroke attempt in progress.
	typing sync.Map
}

// classify reads how alive a session is from the live poller.
func (s *Service) classify(sessionID string) routedSession {
	inst := s.ports.FindInstance(sessionID)
	switch {
	case inst == nil:
		return routedSession{}
	case inst.IsArchived():
		return routedSession{inst: inst, phase: phaseArchived}
	case inst.Snapshot().Status.IsSuspended():
		return routedSession{inst: inst, phase: phaseStopped}
	}
	return routedSession{inst: inst, phase: phaseLive}
}

// SessionEnded reports a session whose dialog can no longer take a keystroke.
func (s *Service) SessionEnded(sessionID string) bool {
	return s.classify(sessionID).phase != phaseLive
}

// SessionArchived reports a deliberately retired session.
func (s *Service) SessionArchived(sessionID string) bool {
	return s.classify(sessionID).phase == phaseArchived
}

// inProcessPeer lets the router call the reply handler in process: a request
// built by connect.NewRequest has no peer address, which the handler's
// local-caller verdict would refuse. The dispatcher has already run that
// verdict on the real peer. A network request always carries an address.
func inProcessPeer(req connect.AnyRequest) string {
	if addr := req.Peer().Addr; addr != "" {
		return addr
	}
	return inProcessPeerAddr
}

// NewAnswerRouter installs the in-process peer the router needs to call the
// reply handler (unless a peer reader is already set) and the delivery rows the
// reply core records to, and returns the QuestionReplier over this service. The
// router always refuses to type while a person is active in the pane. Call it
// before serving.
func (s *Service) NewAnswerRouter(d AnswerRouterDeps, flags AnswerFlags) *AnswerRouter {
	if s.peerAddr == nil {
		s.peerAddr = inProcessPeer
	}
	s.rows, s.acks = d.Rows, d.Acks
	return &AnswerRouter{
		sessions: s.classify, questions: s.store, hidden: s.Reply,
		visible: s.paneReplyCore, guard: access.NewHumanActiveGuard(access.DefaultHumanActivity(), tmux.ListClientActivity),
		flags: flags, rows: d.Rows,
		ensure: s.ensureRegistered(d.Mirror),
		reopen: func(q questionkit.PendingQuestion) {
			s.store.Forget(questionkit.QuestionKey{SessionUUID: q.SessionUUID, QuestionID: q.QuestionID})
			s.store.Register(q)
		},
	}
}

// ensureRegistered re-registers an expired hook question from its durable row,
// through the explicit mirror when given and otherwise the installed one.
func (s *Service) ensureRegistered(explicit *questionkit.GuidanceHookMirror) func(context.Context, questionkit.QuestionKey) bool {
	return func(ctx context.Context, key questionkit.QuestionKey) bool {
		m := explicit
		if m == nil {
			m = s.ports.InstalledMirror()
		}
		return m != nil && m.EnsureRegistered(ctx, key)
	}
}

// InlineActionEnabledForTest reports the inline-action flag the router was wired with.
func (r *AnswerRouter) InlineActionEnabledForTest(decisionPoint string) bool {
	return r.flags.(interface{ Inline(string) bool }).Inline(decisionPoint)
}

// RouteFor says where an answer to a question of sessionID would go.
func (r *AnswerRouter) RouteFor(sessionID string) (flagsvc.AnswerRoute, bool) {
	s := r.sessions(sessionID)
	switch s.phase {
	case phaseLive:
		if access.AccessFor(s.inst) == access.TerminalReadOnly {
			return flagsvc.RouteLiveKeystrokeHidden, true
		}
		return flagsvc.RouteLiveKeystrokeVisible, true
	case phaseStopped, phaseArchived:
		return flagsvc.RouteDurableRecord, true
	case phaseUnknown:
	}
	return 0, false
}

// deliveryRouteFor is the domain route of a session in phase: the one place
// phase maps to a route.
func deliveryRouteFor(p answerPhase) domain.DeliveryRoute {
	switch p {
	case phaseLive:
		return domain.DeliveryRouteLiveKeystroke
	case phaseStopped:
		return domain.DeliveryRouteResume
	case phaseArchived:
		return domain.DeliveryRouteReadOnly
	case phaseUnknown:
	}
	return ""
}

// ReplyToQuestion answers one question by the route its session allows.
func (r *AnswerRouter) ReplyToQuestion(ctx context.Context, in notifyactions.QuestionAnswer) (questionkit.ActionResult, error) {
	s := r.sessions(in.SessionID)
	route := deliveryRouteFor(s.phase)
	if route == "" {
		return questionkit.ActionResult{Outcome: sessionv1.ActionOutcome_ACTION_OUTCOME_STALE, StaleReason: "session_ended"}, nil
	}
	gate, _ := r.RouteFor(in.SessionID)
	if in.ExpectedRoute != nil && *in.ExpectedRoute != gate {
		// The tier and flag gate ran on another route; a live keystroke must not
		// slip past the Tier B remote gate because the session changed since.
		return questionkit.ActionResult{Outcome: sessionv1.ActionOutcome_ACTION_OUTCOME_STALE, StaleReason: "route_changed"}, nil
	}
	if !r.flags.Answer(gate) {
		return questionkit.Outcome(sessionv1.ActionOutcome_ACTION_OUTCOME_FLAG_OFF, flagsvc.FlagOffMessage), nil
	}
	switch route {
	case domain.DeliveryRouteLiveKeystroke:
		return r.liveKeystroke(ctx, s, in)
	case domain.DeliveryRouteResume, domain.DeliveryRouteReadOnly:
		return r.storeAnswer(ctx, route, in)
	case domain.DeliveryRouteHookReply:
		// A hook_reply answer is consumed by the hook that asks for it (hook_reply.go);
		// an operator ANSWER_QUESTION never selects it.
	}
	return questionkit.Outcome(sessionv1.ActionOutcome_ACTION_OUTCOME_INVALID, "this question cannot be answered here"), nil
}

// startTyping admits one routed attempt per question, so a confirmed retry cannot
// reopen a row another attempt is working on. A repeated reply_id never gets here
// twice (the dispatcher makes it wait for the first). done is nil when ok is false.
func (r *AnswerRouter) startTyping(questionID string) (done func(), ok bool) {
	if _, busy := r.typing.LoadOrStore(questionID, struct{}{}); busy {
		return nil, false
	}
	return func() { r.typing.Delete(questionID) }, true
}

// busyResult is what a second attempt reports. Once the first holds the claim the
// question is no longer offered, which reads as the dialog being gone.
func (r *AnswerRouter) busyResult(key questionkit.QuestionKey, confirm bool) questionkit.ActionResult {
	if _, ok := r.questions.Peek(key); ok || confirm {
		return questionkit.Outcome(sessionv1.ActionOutcome_ACTION_OUTCOME_NOT_SENT, detailAnswerInFlight)
	}
	return questionkit.ActionResult{Outcome: sessionv1.ActionOutcome_ACTION_OUTCOME_STALE, StaleReason: "dialog_gone"}
}

// liveKeystroke writes one digit into the on-screen dialog.
func (r *AnswerRouter) liveKeystroke(ctx context.Context, s routedSession, in notifyactions.QuestionAnswer) (questionkit.ActionResult, error) {
	if qs, ok := r.sequenceQuestions(ctx, in.QuestionID); ok {
		return r.liveSequence(ctx, s, in, qs)
	}
	key := questionkit.QuestionKey{SessionUUID: in.SessionID, QuestionID: in.QuestionID}
	done, free := r.startTyping(in.QuestionID)
	if !free {
		return r.busyResult(key, in.Confirm), nil
	}
	defer done()
	if in.Confirm {
		if res, stop := r.reopenForRetry(ctx, key); stop {
			return res, nil
		}
	}
	q, ok := r.questions.Peek(key)
	if !ok && r.ensure != nil && r.ensure(ctx, key) {
		q, ok = r.questions.Peek(key)
	}
	if !ok {
		return questionkit.ActionResult{Outcome: sessionv1.ActionOutcome_ACTION_OUTCOME_STALE, StaleReason: "dialog_gone"}, nil
	}
	digit := optionDigit(q.Dialog.Labels, in.OptionLabel)
	if digit == "" {
		return questionkit.Outcome(sessionv1.ActionOutcome_ACTION_OUTCOME_INVALID, "that option is not available for this question"), nil
	}
	visible := access.AccessFor(s.inst) == access.TerminalReadWrite
	if visible && r.guard != nil && r.guard.Active(ctx, s.inst) {
		return questionkit.Outcome(sessionv1.ActionOutcome_ACTION_OUTCOME_NOT_SENT, detailHumanActive), nil
	}
	// Delivery state is recorded by the core, and only for the claim holder.
	if visible {
		return r.writeVisible(ctx, s.inst, in, digit[0])
	}
	return r.writeHidden(ctx, in, digit)
}

// writeHidden goes through the existing hidden-session reply handler, which keeps
// its own flag, idempotency and audit.
func (r *AnswerRouter) writeHidden(ctx context.Context, in notifyactions.QuestionAnswer, digit string) (questionkit.ActionResult, error) {
	resp, err := r.hidden(ctx, connect.NewRequest(&sessionv1.ReplyToPendingQuestionRequest{
		SessionId: in.SessionID, QuestionId: in.QuestionID, ReplyText: digit, ReplyId: in.ReplyID,
	}))
	if err != nil {
		if connect.CodeOf(err) == connect.CodeInvalidArgument || connect.CodeOf(err) == connect.CodePermissionDenied {
			return questionkit.Outcome(sessionv1.ActionOutcome_ACTION_OUTCOME_INVALID, err.Error()), nil
		}
		return questionkit.ActionResult{}, err
	}
	return mapReplyOutcome(resp.Msg), nil
}

// writeVisible runs the shared PaneReplyCore against a visible session. The
// dispatcher already ran the local-caller verdict on the real peer; the core's
// audit line records the in-process peer as the hidden path does.
func (r *AnswerRouter) writeVisible(ctx context.Context, inst *instance.Instance, in notifyactions.QuestionAnswer, digit byte) (questionkit.ActionResult, error) {
	refusal, err := access.EvaluateLocalWrite(ctx, inProcessPeerAddr, access.LocalWriteLocalCaller)
	if err != nil {
		return questionkit.Outcome(sessionv1.ActionOutcome_ACTION_OUTCOME_INVALID, err.Error()), nil
	}
	res, _ := r.visible().Run(ctx, AnswerTargetVisible, replyInput{
		sessionID: in.SessionID, sessionUUID: inst.GetStableID(), questionID: in.QuestionID, replyID: in.ReplyID, digit: digit,
	}, inst, access.SteerRequestFacts{Refusal: refusal})
	if res.Err != nil {
		return questionkit.ActionResult{}, res.Err
	}
	return mapReplyOutcomeValue(res.Outcome, res.RetryAfter), nil
}

// storeAnswer records the answer on the durable row and pushes nothing.
func (r *AnswerRouter) storeAnswer(ctx context.Context, route domain.DeliveryRoute, in notifyactions.QuestionAnswer) (questionkit.ActionResult, error) {
	if r.rows == nil {
		return questionkit.NotWired(), nil
	}
	id, err := uuid.Parse(in.QuestionID)
	if err != nil {
		return questionkit.Outcome(sessionv1.ActionOutcome_ACTION_OUTCOME_INVALID, "question_id is not a stored question"), nil
	}
	row, err := r.rows.GetGuidanceRequest(ctx, id)
	switch {
	case errors.Is(err, domain.ErrNotFound):
		return questionkit.ActionResult{Outcome: sessionv1.ActionOutcome_ACTION_OUTCOME_STALE, StaleReason: "session_ended"}, nil
	case err != nil:
		return questionkit.ActionResult{}, fmt.Errorf("read question %s: %w", in.QuestionID, err)
	}
	if res, done := settledAnswer(row); done {
		return res, nil
	}
	if strings.HasPrefix(row.QuestionText, domain.OwnerActionQuestionPrefix) {
		if err := middleware.RequireOwner(ctx); err != nil {
			return questionkit.ActionResult{}, err
		}
	}
	if !answerFitsQuestion(row, in.OptionLabel) {
		return questionkit.Outcome(sessionv1.ActionOutcome_ACTION_OUTCOME_INVALID, "that option is not available for this question"), nil
	}
	stored, err := r.rows.AnswerGuidanceRequest(ctx, id, in.OptionLabel)
	if err != nil {
		return questionkit.ActionResult{}, fmt.Errorf("store answer %s: %w", in.QuestionID, err)
	}
	if !stored {
		return r.alreadyResolved(ctx, id), nil
	}
	if _, err := r.rows.SetGuidanceDelivery(ctx, id, route, domain.DeliveryStateSavedForLater, 0); err != nil {
		log.Warn("[AnswerRouter] answer stored but delivery state not recorded", "question", in.QuestionID, "err", err)
	}
	return questionkit.Applied(), nil
}

// answerFitsQuestion reports whether answer is one the question offers, as the
// live path and hook_reply.go already require. A row with no recorded options
// takes free text.
func answerFitsQuestion(row *domain.GuidanceRequestData, answer string) bool {
	if row.QuestionsJSON != "" {
		payload, err := domain.ParseQuestionPayload([]byte(row.QuestionsJSON))
		if err != nil {
			return false
		}
		qs := payload.Questions()
		if len(qs) == 1 && !qs[0].MultiSelect {
			return optionOffered(qs[0], answer)
		}
		picks, err := DecodeSequencePicks(answer)
		if err != nil || len(picks) != len(qs) {
			return false
		}
		for i, labels := range picks {
			for _, l := range labels {
				if !optionOffered(qs[i], l) {
					return false
				}
			}
		}
		return true
	}
	if opts := guidance.DecodeGuidanceOptions(row.Options); len(opts) > 0 {
		return slices.Contains(opts, answer)
	}
	return true
}

func optionOffered(q domain.Question, label string) bool {
	return slices.ContainsFunc(q.Options, func(o domain.Option) bool { return o.Label == label })
}

// settledAnswer reports a row that can no longer take an answer: cancelled (a
// session that ended takes a hook or peer row with it) or already answered.
func settledAnswer(row *domain.GuidanceRequestData) (questionkit.ActionResult, bool) {
	switch row.Status() {
	case domain.GuidanceRequestStatusCancelled:
		if row.CancelReason == domain.CancelReasonSessionEnded {
			return questionkit.ActionResult{Outcome: sessionv1.ActionOutcome_ACTION_OUTCOME_STALE, StaleReason: "session_ended"}, true
		}
		return questionkit.ActionResult{Outcome: sessionv1.ActionOutcome_ACTION_OUTCOME_ALREADY_RESOLVED}, true
	case domain.GuidanceRequestStatusAnswered:
		return questionkit.Outcome(sessionv1.ActionOutcome_ACTION_OUTCOME_ALREADY_RESOLVED, row.Answer), true
	case domain.GuidanceRequestStatusPending:
	}
	return questionkit.ActionResult{}, false
}

// alreadyResolved reports the value that won a lost race.
func (r *AnswerRouter) alreadyResolved(ctx context.Context, id uuid.UUID) questionkit.ActionResult {
	row, err := r.rows.GetGuidanceRequest(ctx, id)
	if err != nil {
		return questionkit.Outcome(sessionv1.ActionOutcome_ACTION_OUTCOME_ALREADY_RESOLVED, "")
	}
	res, _ := settledAnswer(row)
	if res.Outcome == 0 {
		res = questionkit.Outcome(sessionv1.ActionOutcome_ACTION_OUTCOME_ALREADY_RESOLVED, "")
	}
	return res
}

// inProcessPeerAddr stands in for the dispatcher's caller, which it has already verified.
const inProcessPeerAddr = "127.0.0.1:0"

// pendingQuestionPeeker reads one registered question.
type pendingQuestionPeeker interface {
	Peek(questionkit.QuestionKey) (questionkit.PendingQuestion, bool)
}

// replyFunc is the existing hidden-session reply handler.
type replyFunc func(context.Context, *connect.Request[sessionv1.ReplyToPendingQuestionRequest]) (*connect.Response[sessionv1.ReplyToPendingQuestionResponse], error)

// optionDigit is the 1-based option number of label as one ASCII digit.
func optionDigit(labels []string, label string) string {
	for i, l := range labels {
		if l == label && i < 9 {
			return strconv.Itoa(i + 1)
		}
	}
	return ""
}

func mapReplyOutcome(r *sessionv1.ReplyToPendingQuestionResponse) questionkit.ActionResult {
	return mapReplyOutcomeValue(r.GetOutcome(), r.GetRetryAfterSeconds())
}

func mapReplyOutcomeValue(o sessionv1.ReplyOutcome, retryAfter int32) questionkit.ActionResult {
	switch o {
	case sessionv1.ReplyOutcome_REPLY_OUTCOME_SENT:
		return questionkit.Applied()
	case sessionv1.ReplyOutcome_REPLY_OUTCOME_SEND_INDETERMINATE:
		return questionkit.Outcome(sessionv1.ActionOutcome_ACTION_OUTCOME_SEND_INDETERMINATE, "")
	case sessionv1.ReplyOutcome_REPLY_OUTCOME_NO_PENDING:
		return questionkit.ActionResult{Outcome: sessionv1.ActionOutcome_ACTION_OUTCOME_STALE, StaleReason: "dialog_gone"}
	case sessionv1.ReplyOutcome_REPLY_OUTCOME_STALE_PROMPT:
		return questionkit.ActionResult{Outcome: sessionv1.ActionOutcome_ACTION_OUTCOME_STALE, StaleReason: "dialog_replaced"}
	case sessionv1.ReplyOutcome_REPLY_OUTCOME_RATE_LIMITED:
		return questionkit.ActionResult{Outcome: sessionv1.ActionOutcome_ACTION_OUTCOME_RATE_LIMITED, RetryAfter: retryAfter}
	case sessionv1.ReplyOutcome_REPLY_OUTCOME_DISABLED:
		return questionkit.Outcome(sessionv1.ActionOutcome_ACTION_OUTCOME_FLAG_OFF, flagsvc.FlagOffMessage)
	case sessionv1.ReplyOutcome_REPLY_OUTCOME_NOT_SENT,
		sessionv1.ReplyOutcome_REPLY_OUTCOME_NOT_HIDDEN,
		sessionv1.ReplyOutcome_REPLY_OUTCOME_NOT_WAITING,
		sessionv1.ReplyOutcome_REPLY_OUTCOME_UNSPECIFIED:
		return questionkit.Outcome(sessionv1.ActionOutcome_ACTION_OUTCOME_NOT_SENT, "")
	}
	return questionkit.Outcome(sessionv1.ActionOutcome_ACTION_OUTCOME_NOT_SENT, "")
}
