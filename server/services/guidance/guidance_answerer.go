package guidance

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/server/middleware"
	"github.com/tstapler/stapler-squad/session/domain"
)

// Answerer is who answers a guidance request. The zero value is not valid; use
// HumanAnswerer or SessionAnswerer.
type Answerer struct {
	kind        domain.AnswererKind
	sessionUUID string
}

// HumanAnswerer is the operator, who may answer any request (including a
// stalled peer request, on the peer's behalf).
func HumanAnswerer() Answerer { return Answerer{kind: domain.AnswererKindHuman} }

// SessionAnswerer is a session whose identity was verified by the caller.
func SessionAnswerer(sessionUUID string) Answerer {
	return Answerer{kind: domain.AnswererKindSession, sessionUUID: sessionUUID}
}

// authorize says whether who may answer data. A session may answer only a peer
// request that names it; it can never answer one addressed to the human or to
// another session (ADR-007 rule 3).
func (who Answerer) authorize(data *domain.GuidanceRequestData) error {
	switch who.kind {
	case domain.AnswererKindHuman:
		return nil
	case domain.AnswererKindSession:
		if who.sessionUUID != "" && data.Source == domain.QuestionSourcePeer &&
			data.AnswererKind == domain.AnswererKindSession && data.AnswererSessionUUID == who.sessionUUID {
			return nil
		}
	}
	return domain.ErrAnswererForbidden
}

// AnswerAsSession is AnswerAs for a session whose identity the caller verified;
// it is the surface server/mcp's HelpAnswerer port names, so that package need
// not import Answerer.
func (s *GuidanceRequestService) AnswerAsSession(ctx context.Context, id, answer, sessionUUID string) (*domain.GuidanceRequestData, bool, error) {
	return s.AnswerAs(ctx, id, answer, SessionAnswerer(sessionUUID))
}

// AnswerAs records answer on request id if who is permitted to give it. applied
// is false when the request was already answered or cancelled; the returned
// data then reflects the current persisted state. On an applied answer it
// notifies, resumes triage and calls the answer listener, as for a human answer.
func (s *GuidanceRequestService) AnswerAs(ctx context.Context, id, answer string, who Answerer) (data *domain.GuidanceRequestData, applied bool, err error) {
	data, applied, _, err = s.answer(ctx, id, answer, who, false)
	return data, applied, err
}

// answer is AnswerAs plus notApplied, which says why a stored answer changed nothing.
func (s *GuidanceRequestService) answer(ctx context.Context, id, answer string, who Answerer, freeForm bool) (data *domain.GuidanceRequestData, applied bool, notApplied string, err error) {
	parsed, err := uuid.Parse(id)
	if err != nil {
		return nil, false, "", fmt.Errorf("invalid guidance request id: %w", err)
	}
	data, err = s.storage.GetGuidanceRequest(ctx, parsed)
	if err != nil {
		return nil, false, "", err
	}
	if err := who.authorize(data); err != nil {
		return data, false, "", err
	}
	if data.AskVersion > 0 {
		return data, false, "", errBatchedAsk
	}
	if err := s.denyAgentOwnerAction(ctx, data, answer); err != nil {
		return data, false, "", err
	}
	if who.kind == domain.AnswererKindHuman && isOwnerAction(data) {
		if err := middleware.RequireOwner(ctx); err != nil {
			return data, false, "", err
		}
	}
	if freeForm && answer == domain.OwnerActionWaiveResponse && isWaiverRequest(data) {
		return data, false, "", errTypedWaiveResponse
	}
	applied, err = s.recordAnswer(ctx, parsed, answer, who, data)
	if err != nil {
		return nil, false, "", err
	}
	data, err = s.storage.GetGuidanceRequest(ctx, parsed)
	if err != nil {
		return nil, false, "", err
	}
	if applied {
		s.saveForLaterIfSessionEnded(ctx, data)
		if who.kind == domain.AnswererKindHuman {
			notApplied = s.applyOwnerAnswer(ctx, data, freeForm)
		}
		s.notifyAnswered(data)
		s.resumeTriageIfHalted(data)
		s.notifyAnswerListener(ctx, data.ID)
	}
	return data, applied, notApplied, nil
}

// saveForLaterIfSessionEnded marks an answer to an agent-created session question
// as saved for later when its session is stopped (resume route) or archived (read_only
// route): the agent reads it with get_guidance_request once the operator resumes the
// session. Nothing is delivered or revived here (ADR-005 rung 3). Hook and peer rows
// die with their session and are never saved.
func (s *GuidanceRequestService) saveForLaterIfSessionEnded(ctx context.Context, data *domain.GuidanceRequestData) {
	p := s.probes.Load()
	if p == nil || data.Source != domain.QuestionSourceAgentMCP || data.Scope != domain.RequestScopeSession {
		return
	}
	sessionUUID := askerSessionOf(data)
	route := domain.DeliveryRouteResume
	switch {
	case p.archived(sessionUUID):
		route = domain.DeliveryRouteReadOnly
	case !p.ended(sessionUUID):
		return
	}
	id, err := uuid.Parse(data.ID)
	if err != nil {
		return
	}
	if _, err := s.storage.SetGuidanceDelivery(ctx, id, route, domain.DeliveryStateSavedForLater, 0); err != nil {
		log.Warn("[GuidanceRequest] answer stored but not marked saved for later", "id", data.ID, "err", err)
	}
}

// recordAnswer persists the answer. The operator answering a peer request
// stands in for the peer, and the row records that so the asker is told.
func (s *GuidanceRequestService) recordAnswer(ctx context.Context, id uuid.UUID, answer string, who Answerer, data *domain.GuidanceRequestData) (bool, error) {
	if who.kind == domain.AnswererKindHuman && data.Source == domain.QuestionSourcePeer && data.AnswererSessionUUID != "" {
		return s.storage.AnswerGuidanceRequestOnBehalf(ctx, id, answer)
	}
	return s.storage.AnswerGuidanceRequest(ctx, id, answer)
}
