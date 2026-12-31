package guidancestore

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/ent"
	"github.com/tstapler/stapler-squad/session/ent/guidancerequest"
)

// ask.go holds the batched-ask (ask_version > 0) half of the repository.

// CreateAsk creates one batched ask, or returns the open one of the same item (or
// session, without an item) whatever it asks and whoever asked; created tells the
// two apart. On an item, a question already answered there with the same inputs
// is refused with domain.ErrAskAlreadyAnswered.
func (r *Repo) CreateAsk(ctx context.Context, in domain.CreateAskInput) (data *domain.GuidanceRequestData, created bool, err error) {
	row, err := newAskRow(in)
	if err != nil {
		return nil, false, fmt.Errorf("create ask: %w", err)
	}
	// Transactions share one writer connection, so this read-then-create cannot race.
	tx, err := r.client.Tx(ctx)
	if err != nil {
		return nil, false, fmt.Errorf("create ask: begin transaction: %w", err)
	}
	defer tx.Rollback() //nolint:errcheck

	saved, created, err := upsertAsk(ctx, tx, in, row)
	if err != nil {
		return nil, false, fmt.Errorf("create ask: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return nil, false, fmt.Errorf("create ask: commit: %w", err)
	}
	r.cache.invalidate() // the mutation hook ran before this commit
	r.publishGuidanceChange(ctx, saved.Scope, saved.ScopeKey)
	data = guidanceRequestToData(saved)
	if created {
		r.announce(ctx, in.HoldAnnouncement, data)
	}
	return data, created, nil
}

// askRow is the columns of a new ask, derived and checked before the transaction.
type askRow struct {
	scope                       domain.RequestScope
	scopeKey                    string
	itemID                      *uuid.UUID
	specJSON, contextJSON, hash string
}

func newAskRow(in domain.CreateAskInput) (askRow, error) {
	spec := in.Spec
	if spec.Title == "" || len(spec.Questions) == 0 {
		return askRow{}, fmt.Errorf("%w: build the spec with domain.NewAskSpec", domain.ErrInvalidAsk)
	}
	for _, q := range spec.Questions {
		if q.Kind.HasServerChoices() && q.Target == nil {
			return askRow{}, fmt.Errorf("%w: question %q has no server-resolved target", domain.ErrInvalidAsk, q.ID)
		}
	}
	row := askRow{scope: domain.RequestScopeSession, scopeKey: in.SessionUUID}
	if spec.ItemID != "" {
		itemID, err := uuid.Parse(spec.ItemID)
		if err != nil {
			return askRow{}, fmt.Errorf("%w: item id %q: %w", domain.ErrInvalidAsk, spec.ItemID, err)
		}
		row = askRow{scope: domain.RequestScopeBacklogItem, scopeKey: itemID.String(), itemID: &itemID}
	}
	if row.scopeKey == "" {
		return askRow{}, fmt.Errorf("%w: an ask needs an item or a session", domain.ErrInvalidAsk)
	}
	var err error
	if row.specJSON, row.contextJSON, err = spec.Encode(); err != nil {
		return askRow{}, fmt.Errorf("encode ask: %w", err)
	}
	if row.hash, err = spec.Hash(); err != nil {
		return askRow{}, fmt.Errorf("hash ask: %w", err)
	}
	return row, nil
}

func upsertAsk(ctx context.Context, tx *ent.Tx, in domain.CreateAskInput, row askRow) (*ent.GuidanceRequest, bool, error) {
	open, err := tx.GuidanceRequest.Query().Where(
		guidancerequest.Scope(string(row.scope)),
		guidancerequest.ScopeKey(row.scopeKey),
		guidancerequest.AskVersionGT(0),
		guidancerequest.AnsweredAtIsNil(),
		guidancerequest.CancelledAtIsNil(),
	).First(ctx)
	switch {
	case err == nil:
		if err := takeOverAsker(ctx, tx, open, domain.CreateGuidanceRequestInput{
			AskerSessionUUID: in.AskerSessionUUID, AskerPolicy: in.AskerPolicy,
		}); err != nil {
			return nil, false, fmt.Errorf("take over open ask: %w", err)
		}
		reread, err := tx.GuidanceRequest.Get(ctx, open.ID)
		if err != nil {
			return nil, false, fmt.Errorf("read open ask %s: %w", open.ID, err)
		}
		return reread, false, nil
	case !ent.IsNotFound(err):
		return nil, false, fmt.Errorf("query open ask: %w", err)
	}

	if row.itemID != nil {
		if err := rejectAnswered(ctx, tx, row.scopeKey, in.Spec.Questions); err != nil {
			return nil, false, fmt.Errorf("check answered asks: %w", err)
		}
	}
	create := tx.GuidanceRequest.Create().
		SetScope(string(row.scope)).
		SetScopeKey(row.scopeKey).
		SetNillableItemID(row.itemID).
		SetQuestionText(in.Spec.Title).
		SetQuestionType(string(domain.QuestionTypeShortAnswer)).
		SetSource(string(domain.QuestionSourceAgentMCP)).
		SetAskerSessionUUID(in.AskerSessionUUID).
		SetAskVersion(domain.AskSpecVersion).
		SetAskSpecJSON(row.specJSON).
		SetContextJSON(row.contextJSON).
		SetAskSpecHash(row.hash)
	if row.scope == domain.RequestScopeSession {
		create = create.SetSessionUUID(row.scopeKey)
	}
	saved, err := create.Save(ctx)
	if err != nil {
		return nil, false, fmt.Errorf("create ask row: %w", err)
	}
	return saved, true, nil
}

// rejectAnswered refuses questions identical to ones answered on the item, unless
// that answer's effect was refused. A row whose stored spec no longer parses is
// logged and skipped, not a veto.
func rejectAnswered(ctx context.Context, tx *ent.Tx, itemKey string, questions []domain.AskQuestion) error {
	rows, err := tx.GuidanceRequest.Query().Where(
		guidancerequest.Scope(string(domain.RequestScopeBacklogItem)),
		guidancerequest.ScopeKey(itemKey),
		guidancerequest.AskVersionGT(0),
		guidancerequest.AnsweredAtNotNil(),
		guidancerequest.CancelledAtIsNil(),
	).All(ctx)
	if err != nil {
		return fmt.Errorf("query answered asks: %w", err)
	}
	answered := map[string]bool{}
	for _, row := range rows {
		spec, err := domain.ParseStoredAskSpec(row.AskSpecJSON, "")
		if err != nil {
			log.Warn("[GuidanceRequest] unreadable answered ask spec", "id", row.ID, "error", err)
			continue
		}
		refused := refusedQuestions(row)
		for _, q := range spec.Questions {
			if !refused[q.ID] {
				answered[q.Hash()] = true
			}
		}
	}
	var repeated []string
	for _, q := range questions {
		if answered[q.Hash()] {
			repeated = append(repeated, q.ID)
		}
	}
	if len(repeated) > 0 {
		return fmt.Errorf("%w: %s", domain.ErrAskAlreadyAnswered, strings.Join(repeated, ", "))
	}
	return nil
}

// refusedQuestions is the ids whose effect was refused, which the owner was told to
// ask again. Unreadable effects yield none, so the answers keep vetoing.
func refusedQuestions(row *ent.GuidanceRequest) map[string]bool {
	var effects []domain.AskEffectResult
	if err := json.Unmarshal([]byte(row.AskEffectsJSON), &effects); err != nil {
		log.Warn("[GuidanceRequest] unreadable answered ask effects", "id", row.ID, "error", err)
		return nil
	}
	refused := map[string]bool{}
	for _, e := range effects {
		if e.Status == domain.AskEffectRefused {
			refused[e.QuestionID] = true
		}
	}
	return refused
}

// CancelAskIfAsker cancels an open ask only while asker still owns it, so one
// that another session has since taken over is left standing.
func (r *Repo) CancelAskIfAsker(ctx context.Context, id uuid.UUID, asker, reason string) (applied bool, err error) {
	n, err := r.client.GuidanceRequest.Update().
		Where(
			guidancerequest.ID(id),
			guidancerequest.AskVersionGT(0),
			guidancerequest.AskerSessionUUID(asker),
			guidancerequest.AnsweredAtIsNil(),
			guidancerequest.CancelledAtIsNil(),
		).
		SetCancelledAt(time.Now()).
		SetCancelReason(reason).
		Save(ctx)
	if err != nil {
		return false, fmt.Errorf("cancel ask %s (%s): %w", id, reason, err)
	}
	if n > 0 {
		r.publishGuidanceChangeByID(ctx, id)
	}
	return n > 0, nil
}

// AnswerAsk validates the answers against the stored spec and writes them, the
// effect list (one per question) and the server's summary in one conditional
// update. applied is false when the row was already answered or cancelled.
func (r *Repo) AnswerAsk(ctx context.Context, id uuid.UUID, answers []domain.AskAnswer, effects []domain.AskEffectResult, summary string) (applied bool, err error) {
	row, spec, err := r.getAsk(ctx, id)
	if err != nil {
		return false, fmt.Errorf("answer ask %s: %w", id, err)
	}
	if row.AnsweredAt != nil || row.CancelledAt != nil {
		return false, nil
	}
	valid, err := spec.ValidateAnswers(answers)
	if err != nil {
		return false, fmt.Errorf("answer ask %s: %w", id, err)
	}
	if strings.TrimSpace(summary) == "" {
		return false, fmt.Errorf("answer ask %s: %w: empty summary", id, domain.ErrInvalidAsk)
	}
	answersJSON, err := json.Marshal(valid)
	if err != nil {
		return false, fmt.Errorf("answer ask %s: encode answers: %w", id, err)
	}
	effectsJSON, err := encodeEffects(spec, effects)
	if err != nil {
		return false, fmt.Errorf("answer ask %s: %w", id, err)
	}
	n, err := r.client.GuidanceRequest.Update().
		Where(
			guidancerequest.ID(id),
			guidancerequest.AnsweredAtIsNil(),
			guidancerequest.CancelledAtIsNil(),
		).
		SetAnswer(summary).
		SetAskAnswersJSON(string(answersJSON)).
		SetAskEffectsJSON(effectsJSON).
		SetAnsweredAt(time.Now()).
		Save(ctx)
	if err != nil {
		return false, fmt.Errorf("answer ask %s: %w", id, err)
	}
	if n > 0 {
		r.recordGuidanceAnswered(ctx, id)
		r.publishGuidanceChange(ctx, row.Scope, row.ScopeKey)
	}
	return n > 0, nil
}

// ListUnfinishedAsks returns answered asks whose effects or follow-ups have not all
// run, oldest answer first, so a startup pass can finish what a dead process left.
func (r *Repo) ListUnfinishedAsks(ctx context.Context) ([]*domain.GuidanceRequestData, error) {
	rows, err := r.client.GuidanceRequest.Query().
		Where(
			guidancerequest.AskVersionGT(0),
			guidancerequest.AnsweredAtNotNil(),
			guidancerequest.CancelledAtIsNil(),
			guidancerequest.AskFollowedUpAtIsNil(),
		).
		Order(guidancerequest.ByAnsweredAt()).
		All(ctx)
	if err != nil {
		return nil, fmt.Errorf("list unfinished asks: %w", err)
	}
	return guidanceRequestsToData(rows), nil
}

// MarkAskFollowedUp records that nothing is left to do for an answered ask.
func (r *Repo) MarkAskFollowedUp(ctx context.Context, id uuid.UUID) error {
	if err := r.client.GuidanceRequest.UpdateOneID(id).SetAskFollowedUpAt(time.Now()).Exec(ctx); err != nil {
		return fmt.Errorf("mark ask %s followed up: %w", id, err)
	}
	r.cache.invalidate()
	return nil
}

// SetAskEffects replaces the effect list of an answered ask, only while it still
// equals previousJSON (GuidanceRequestData.AskEffectsJSON), so two appliers cannot
// overwrite each other's results.
func (r *Repo) SetAskEffects(ctx context.Context, id uuid.UUID, previousJSON string, effects []domain.AskEffectResult) (applied bool, err error) {
	_, spec, err := r.getAsk(ctx, id)
	if err != nil {
		return false, fmt.Errorf("set ask effects %s: %w", id, err)
	}
	effectsJSON, err := encodeEffects(spec, effects)
	if err != nil {
		return false, fmt.Errorf("set ask effects %s: %w", id, err)
	}
	n, err := r.client.GuidanceRequest.Update().
		Where(
			guidancerequest.ID(id),
			guidancerequest.AnsweredAtNotNil(),
			guidancerequest.AskEffectsJSON(previousJSON),
		).
		SetAskEffectsJSON(effectsJSON).
		Save(ctx)
	if err != nil {
		return false, fmt.Errorf("set ask effects %s: %w", id, err)
	}
	return n > 0, nil
}

func (r *Repo) getAsk(ctx context.Context, id uuid.UUID) (*ent.GuidanceRequest, domain.AskSpec, error) {
	row, err := r.client.GuidanceRequest.Get(ctx, id)
	if err != nil {
		if ent.IsNotFound(err) {
			return nil, domain.AskSpec{}, fmt.Errorf("%w: guidance request %s", domain.ErrNotFound, id)
		}
		return nil, domain.AskSpec{}, fmt.Errorf("get guidance request %s: %w", id, err)
	}
	if row.AskVersion == 0 {
		return nil, domain.AskSpec{}, fmt.Errorf("%w: guidance request %s is not a batched ask", domain.ErrInvalidAsk, id)
	}
	spec, err := domain.ParseStoredAskSpec(row.AskSpecJSON, row.ContextJSON)
	if err != nil {
		return nil, domain.AskSpec{}, fmt.Errorf("load ask spec: %w", err)
	}
	return row, spec, nil
}

// encodeEffects requires one result per question, in question order.
func encodeEffects(spec domain.AskSpec, effects []domain.AskEffectResult) (string, error) {
	if len(effects) != len(spec.Questions) {
		return "", fmt.Errorf("%w: %d effects for %d questions", domain.ErrInvalidAsk, len(effects), len(spec.Questions))
	}
	for i, e := range effects {
		if e.QuestionID != spec.Questions[i].ID || !e.Status.IsValid() {
			return "", fmt.Errorf("%w: effect %d: question %q status %q", domain.ErrInvalidAsk, i, e.QuestionID, e.Status)
		}
	}
	b, err := json.Marshal(effects)
	if err != nil {
		return "", fmt.Errorf("encode ask effects: %w", err)
	}
	return string(b), nil
}
