package services

import (
	"context"
	"errors"

	"github.com/tstapler/stapler-squad/internal/hookipc"
	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/server/services/approvals"
	"github.com/tstapler/stapler-squad/server/services/flagsvc"
	"github.com/tstapler/stapler-squad/server/services/guidance"
	"github.com/tstapler/stapler-squad/server/services/notifyactions"
	"github.com/tstapler/stapler-squad/server/services/qareply"
	"github.com/tstapler/stapler-squad/server/services/questionkit"
	"github.com/tstapler/stapler-squad/session"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/writelease"
)

// guidance_ack_wiring.go binds the acknowledgement detector to this service's
// live sessions and gives it a goroutine that Shutdown joins.

var errAckSessionGone = errors.New("session is not live")
var errAckLeaseBusy = errors.New("terminal write lease is busy")

// wireGuidanceAcks builds the detector over storage and starts its loop; nil
// storage leaves keystroke answers untracked.
func (s *SessionService) wireGuidanceAcks(storage *session.Storage) *guidance.GuidanceAckDetector {
	if storage == nil {
		return nil
	}
	s.stopGuidanceAcks()
	d := guidance.NewGuidanceAckDetector(storage, s.ackCapture, s.replyService().SessionEnded, nil)
	d.SetNotes(notifyactions.NewNotificationResolver(s.GetNotificationStore()))
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	s.ackCancel, s.ackDone, s.guidanceAcks = cancel, done, d
	go func() {
		defer close(done)
		d.Run(ctx)
	}()
	return d
}

func (s *SessionService) stopGuidanceAcks() {
	if s.ackCancel == nil {
		return
	}
	s.ackCancel()
	<-s.ackDone
	s.ackCancel, s.ackDone, s.guidanceAcks = nil, nil, nil
}

// GuidanceAcks is the detector, or nil before notification actions are wired.
func (s *SessionService) GuidanceAcks() *guidance.GuidanceAckDetector { return s.guidanceAcks }

func (s *SessionService) ackCapture(_ context.Context, sessionUUID string, underLease bool) (string, error) {
	inst := s.findInstance(sessionUUID)
	if inst == nil {
		return "", errAckSessionGone
	}
	if underLease {
		lease, ok := inst.TryTerminalWriteLease(writelease.LeaseWriterReply)
		if !ok {
			return "", errAckLeaseBusy
		}
		defer lease.Release()
	}
	return inst.CapturePaneContent()
}

// answerRouterDeps maps the wiring inputs onto the router's. A nil storage or
// detector stays a nil interface so the router sees "not wired".
func answerRouterDeps(w NotificationActionWiring, acks *guidance.GuidanceAckDetector) qareply.AnswerRouterDeps {
	d := qareply.AnswerRouterDeps{Mirror: w.Mirror}
	if w.Storage != nil {
		d.Rows = w.Storage
	}
	d.Acks = ackSink(acks)
	return d
}

// ackSink keeps a nil detector a nil interface, never a boxed nil pointer.
func ackSink(acks *guidance.GuidanceAckDetector) questionkit.DeliverySink {
	if acks == nil {
		return nil
	}
	return acks
}

// ObservePostToolUse routes a PostToolUse receipt to the detector. sessionID is
// the hook header value, a session title or UUID.
func (s *SessionService) ObservePostToolUse(ctx context.Context, sessionID, toolName string) {
	if toolName == questionkit.ScheduleWakeupTool {
		s.observeScheduleWakeup(ctx, sessionID)
	}
	if toolName != guidance.AskUserQuestionTool {
		return
	}
	inst := s.findInstance(sessionID)
	if inst == nil {
		return
	}
	if s.guidanceAcks != nil {
		s.guidanceAcks.Receipt(ctx, inst.GetStableID(), toolName)
	}
	// Whatever the receipt did not acknowledge was answered in the terminal.
	if m := s.guidanceMirror.Load(); m != nil {
		if err := m.ClearOpenForSession(ctx, inst.GetStableID(), domain.CancelReasonAnsweredInTerminal); err != nil {
			log.Warn("[GuidanceMirror] terminal answer not cleared", "session", inst.GetStableID(), "err", err)
		}
	}
}

// ObserveTurnBoundary clears a session's mirrored questions once its turn ended
// or a new prompt arrived: a dialog blocks both, so none is still on screen.
func (s *SessionService) ObserveTurnBoundary(ctx context.Context, sessionID string) {
	inst := s.findInstance(sessionID)
	m := s.guidanceMirror.Load()
	if inst == nil || m == nil {
		return
	}
	if err := m.ClearOpenForSession(ctx, inst.GetStableID(), domain.CancelReasonDialogGone); err != nil {
		log.Warn("[GuidanceMirror] turn boundary not cleared", "session", inst.GetStableID(), "err", err)
	}
}

// observeScheduleWakeup resolves the hook header (title or UUID) to the stable
// session id before counting, so the log line and the role lookup agree.
func (s *SessionService) observeScheduleWakeup(ctx context.Context, sessionID string) {
	roles := questionkit.ScheduleWakeupRoles{}
	if s.concStorage != nil {
		roles.Lookup = s.concStorage
	}
	if inst := s.findInstance(sessionID); inst != nil {
		sessionID = inst.GetStableID()
	}
	questionkit.ObserveScheduleWakeup(ctx, roles, sessionID)
}

// wireHookReply installs the pre-answered-question resolver. It stays inert
// while stage:hook_reply is closed (spikeS1HookReplyPassed).
func (s *SessionService) wireHookReply(storage *session.Storage, acks *guidance.GuidanceAckDetector) {
	if storage == nil {
		return
	}
	flags := notifyactions.NewConfigFlags(flagsvc.CompiledFlagEvidence, s.flagReader())
	s.hookReply.Store(qareply.NewHookReplyResolver(storage, flags, ackSink(acks)))
}

// HookReplier is the AskUserQuestion hook answerer for the hook IPC server. It
// reads the resolver at call time, so it may be installed before actions are wired.
func (s *SessionService) HookReplier() approvals.HookReplier { return lazyHookReplier{s} }

type lazyHookReplier struct{ s *SessionService }

func (l lazyHookReplier) Reply(ctx context.Context, sessionUUID string, toolInput map[string]interface{}) *hookipc.HookOutput {
	if r := l.s.hookReply.Load(); r != nil {
		return r.Reply(ctx, sessionUUID, toolInput)
	}
	return nil
}
