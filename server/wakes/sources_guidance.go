package wakes

import (
	"context"
	"fmt"

	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/session/domain"
)

// maxAnswerDetailRunes bounds the answer text echoed into a wake.
const maxAnswerDetailRunes = 1000

// registerGuidanceSource installs the guidance_answered predicate. There is no
// bus matcher: services.AnswerListener calls OnGuidanceAnswered instead.
func (d *Dispatcher) registerGuidanceSource() {
	d.RegisterPredicate(domain.WakeTriggerGuidanceAnswered, func(ctx context.Context, spec domain.WakeSpec) (bool, error) {
		s, ok := spec.(domain.GuidanceAnsweredSpec)
		if !ok || d.cfg.Guidance == nil {
			return false, nil
		}
		f, err := d.cfg.Guidance.Guidance(ctx, s.GuidanceRequestID)
		if err != nil {
			return false, fmt.Errorf("guidance predicate %s: %w", s.GuidanceRequestID, err)
		}
		silent := domain.CancelReason(f.CancelReason).Silent()
		return f.Exists && !f.EffectsPending && (f.Answered || (f.Cancelled && !silent)), nil
	})
}

// OnGuidanceAnswered is the services.AnswerListener body: it fires the pending
// guidance_answered triggers on id. A restart before delivery is covered by
// reconcile re-checking the row's answered state.
func (d *Dispatcher) OnGuidanceAnswered(ctx context.Context, id string) {
	select {
	case <-d.ready:
	default:
		return // startup reconcile will find the answered row
	}
	d.fireCell(ctx, EventMatch{Type: domain.WakeTriggerGuidanceAnswered, Key: id, Check: true}, "")
}

// guidanceDetail says who answered, so the asker can tell a peer's answer from
// the operator's (ADR-007 rule 4).
func (d *Dispatcher) guidanceDetail(ctx context.Context, id string) string {
	if d.cfg.Guidance == nil {
		return ""
	}
	f, err := d.cfg.Guidance.Guidance(ctx, id)
	if err != nil || !f.Exists || (!f.Answered && !f.Cancelled) {
		if err != nil {
			log.Warn("wake dispatcher: guidance detail unavailable", "guidance_request_id", id, errKey, err)
		}
		return ""
	}
	if f.Cancelled && !f.Answered {
		return fmt.Sprintf("help request %s was cancelled (%s); no answer will come", id, cancelReasonText(f.CancelReason))
	}
	if f.Batched {
		return fmt.Sprintf("your questions (guidance request %s) were answered by the operator; "+
			"call get_guidance_request with that id to read each answer, comment and effect result", id)
	}
	answer := truncateRunes(f.Answer, maxAnswerDetailRunes)
	if f.AnswererKind == string(domain.AnswererKindSession) {
		return fmt.Sprintf("help request %s answered by session %s: %s", id, f.AnswererSessionUUID, answer)
	}
	if f.AnswererSessionUUID != "" {
		return fmt.Sprintf("help request %s answered by the operator on behalf of session %s (from=operator on-behalf-of=%s): %s",
			id, f.AnswererSessionUUID, f.AnswererSessionUUID, answer)
	}
	return fmt.Sprintf("guidance request %s answered by the operator: %s", id, answer)
}

// withGuidanceAnswer returns row with the answer's provenance appended when
// row waits on a guidance request; every other row is returned unchanged.
func (d *Dispatcher) withGuidanceAnswer(ctx context.Context, row *domain.WakeTriggerData) *domain.WakeTriggerData {
	spec, ok := row.Spec.(domain.GuidanceAnsweredSpec)
	if !ok {
		return row
	}
	detail := d.guidanceDetail(ctx, spec.GuidanceRequestID)
	if detail == "" {
		return row
	}
	out := *row
	withEventDetail(&out, detail)
	return &out
}

func truncateRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "..."
}

func cancelReasonText(reason string) string {
	if reason == "" || reason == OperatorCancelReason {
		return "by the operator"
	}
	return reason
}
