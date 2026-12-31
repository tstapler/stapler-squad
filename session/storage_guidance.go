package session

import (
	"context"

	"github.com/google/uuid"

	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/guidancestore"
)

// This file forwards *EntRepository's GuidanceRequest methods
// (session/guidancestore/guidance.go) through *Storage, mirroring
// GetBacklogItem's forwarding shape — server/mcp and server/services hold a
// *Storage, not a *EntRepository directly, per this codebase's existing
// convention (see e.g. BacklogService/GitHubService's constructors).

// CreateGuidanceRequest forwards to EntRepository.CreateGuidanceRequest.
func (s *Storage) CreateGuidanceRequest(ctx context.Context, in domain.CreateGuidanceRequestInput) (*domain.GuidanceRequestData, error) {
	return s.Repo.CreateGuidanceRequest(ctx, in)
}

// SetGuidanceCreatedHook forwards to guidancestore.Repo.SetGuidanceCreatedHook.
func (s *Storage) SetGuidanceCreatedHook(fn guidancestore.CreatedHook) {
	s.Repo.SetGuidanceCreatedHook(fn)
}

// AnswerGuidanceRequest forwards to EntRepository.AnswerGuidanceRequest.
func (s *Storage) AnswerGuidanceRequest(ctx context.Context, id uuid.UUID, answer string) (bool, error) {
	return s.Repo.AnswerGuidanceRequest(ctx, id, answer)
}

// MarkGuidanceRequestNotified forwards to EntRepository.MarkGuidanceRequestNotified.
func (s *Storage) MarkGuidanceRequestNotified(ctx context.Context, id uuid.UUID) (bool, error) {
	return s.Repo.MarkGuidanceRequestNotified(ctx, id)
}

// CancelGuidanceRequest forwards to EntRepository.CancelGuidanceRequest.
func (s *Storage) CancelGuidanceRequest(ctx context.Context, id uuid.UUID, reason string) (bool, error) {
	return s.Repo.CancelGuidanceRequest(ctx, id, reason)
}

// GetGuidanceRequest forwards to EntRepository.GetGuidanceRequest.
func (s *Storage) GetGuidanceRequest(ctx context.Context, id uuid.UUID) (*domain.GuidanceRequestData, error) {
	return s.Repo.GetGuidanceRequest(ctx, id)
}

// ListPendingGuidanceRequests forwards to EntRepository.ListPendingGuidanceRequests.
func (s *Storage) ListPendingGuidanceRequests(ctx context.Context, scope domain.RequestScope, scopeKey string, cap int) ([]*domain.GuidanceRequestData, int, int, error) {
	return s.Repo.ListPendingGuidanceRequests(ctx, scope, scopeKey, cap)
}

// ListGuidanceRequestsForScope forwards to EntRepository.ListGuidanceRequestsForScope.
func (s *Storage) ListGuidanceRequestsForScope(ctx context.Context, scope domain.RequestScope, scopeKey string, cap int) ([]*domain.GuidanceRequestData, int, int, error) {
	return s.Repo.ListGuidanceRequestsForScope(ctx, scope, scopeKey, cap)
}

// ListAllPendingGuidanceRequests forwards to EntRepository.ListAllPendingGuidanceRequests.
func (s *Storage) ListAllPendingGuidanceRequests(ctx context.Context) ([]*domain.GuidanceRequestData, error) {
	return s.Repo.ListAllPendingGuidanceRequests(ctx)
}

// CreateAsk forwards to guidancestore.Repo.CreateAsk.
func (s *Storage) CreateAsk(ctx context.Context, in domain.CreateAskInput) (*domain.GuidanceRequestData, bool, error) {
	return s.Repo.CreateAsk(ctx, in)
}

// CancelAskIfAsker forwards to guidancestore.Repo.CancelAskIfAsker.
func (s *Storage) CancelAskIfAsker(ctx context.Context, id uuid.UUID, asker, reason string) (bool, error) {
	return s.Repo.CancelAskIfAsker(ctx, id, asker, reason)
}

// AnswerAsk forwards to guidancestore.Repo.AnswerAsk.
func (s *Storage) AnswerAsk(ctx context.Context, id uuid.UUID, answers []domain.AskAnswer, effects []domain.AskEffectResult, summary string) (bool, error) {
	return s.Repo.AnswerAsk(ctx, id, answers, effects, summary)
}

// ListUnfinishedAsks forwards to guidancestore.Repo.ListUnfinishedAsks.
func (s *Storage) ListUnfinishedAsks(ctx context.Context) ([]*domain.GuidanceRequestData, error) {
	return s.Repo.ListUnfinishedAsks(ctx)
}

// MarkAskFollowedUp forwards to guidancestore.Repo.MarkAskFollowedUp.
func (s *Storage) MarkAskFollowedUp(ctx context.Context, id uuid.UUID) error {
	return s.Repo.MarkAskFollowedUp(ctx, id)
}

// SetAskEffects forwards to guidancestore.Repo.SetAskEffects.
func (s *Storage) SetAskEffects(ctx context.Context, id uuid.UUID, previousJSON string, effects []domain.AskEffectResult) (bool, error) {
	return s.Repo.SetAskEffects(ctx, id, previousJSON, effects)
}
