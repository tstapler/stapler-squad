package epicflow

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"

	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/backlogdto"
	"github.com/tstapler/stapler-squad/session/epicplan"
	"github.com/tstapler/stapler-squad/session/instance"
)

// maxPlannerFailures is how many consecutive planner runs may fail before the owner is asked.
const maxPlannerFailures = 3

// Sweep finishes whatever each open epic is waiting on. It is safe to call often; an overlapping
// call returns at once.
func (f *Flow) Sweep(ctx context.Context) {
	if !f.ports.Enabled() || !f.sweepMu.TryLock() {
		return
	}
	defer f.sweepMu.Unlock()
	epics, err := f.storage.Repo.ListOpenEpics(ctx)
	if err != nil {
		log.Warn("[Epic] sweep could not list epics", "error", err)
		return
	}
	for i := range epics {
		f.sweepEpic(ctx, epics[i].ID)
	}
}

func (f *Flow) sweepEpic(ctx context.Context, epicID string) {
	if f.Busy(epicID) || f.ports.PlannerLive(epicID) {
		return
	}
	if pending, err := f.ports.EscalationPending(ctx, epicID); err != nil || pending {
		return
	}
	epic, err := f.storage.GetBacklogItem(ctx, epicID)
	if err != nil {
		return
	}
	answers, err := f.UnconsumedAnswers(ctx, epic)
	if err != nil {
		log.Warn("[Epic] sweep could not read owner answers", "epic", epicID, "error", err)
		return
	}
	if len(answers) > 0 {
		if err := f.ports.Replan(ctx, epicID, answerReason(answers)); err != nil {
			log.Warn("[Epic] re-plan on the owner's answer failed", "epic", epicID, "error", err)
		}
		return
	}
	if epic.PlanValidatedVersion != epic.PlanVersion {
		f.resumePlanning(ctx, epic)
		return
	}
	f.promoteFixes(ctx, epicID)
	f.RerunIntegrationAfterFix(ctx, epic)
	f.Close(ctx, epicID)
}

// resumePlanning handles an unvalidated plan with no planner running: validate what a successful
// run left behind, otherwise run the planner again, and ask the owner after repeated failures.
func (f *Flow) resumePlanning(ctx context.Context, epic *backlogdto.BacklogItemData) {
	if st := domain.BacklogStatus(epic.Status); st != domain.BacklogStatusIdea && st != domain.BacklogStatusReady {
		return
	}
	sessions, err := f.storage.ListItemSessions(ctx, epic.ID)
	if err != nil {
		return
	}
	runs := plannerRunsSinceReplan(epic, sessions)
	if len(runs) == 0 && epic.PlanVersion == 1 {
		return // never planned (triage skipped or unavailable at creation): the owner starts it
	}
	if len(runs) > 0 && runs[len(runs)-1].TriageResult != "" {
		f.ports.Finalize(ctx, epic.ID, epic.PlanVersion)
		return
	}
	failed := 0
	for i := len(runs) - 1; i >= 0 && runs[i].TriageResult == ""; i-- {
		failed++
	}
	if failed >= maxPlannerFailures {
		f.ports.Escalate(ctx, epic, "planner failed", fmt.Sprintf("The planner failed %d times in a row. Answer to try again, or archive the epic.", failed))
		return
	}
	if !f.ports.HeadlessAvailable() {
		return
	}
	if err := f.ports.StartPlanner(ctx, epic.ID); err != nil {
		log.Warn("[Epic] could not restart the planner", "epic", epic.ID, "error", err)
	}
}

// plannerRunsSinceReplan returns the planner runs belonging to the current plan version, oldest first.
func plannerRunsSinceReplan(epic *backlogdto.BacklogItemData, sessions []backlogdto.ItemSessionSummary) []backlogdto.ItemSessionSummary {
	entries := epicplan.ParseLog(epic.PlanLog)
	var runs []backlogdto.ItemSessionSummary
	for _, s := range sessions {
		if s.Role != instance.SessionRoleTriage {
			continue
		}
		if len(entries) > 0 && s.CreatedAt.Before(entries[len(entries)-1].Timestamp) {
			continue
		}
		runs = append(runs, s)
	}
	slices.SortStableFunc(runs, func(a, b backlogdto.ItemSessionSummary) int { return a.CreatedAt.Compare(b.CreatedAt) })
	return runs
}

// promoteFixes covers a restart between creating a fix item and promoting it.
func (f *Flow) promoteFixes(ctx context.Context, epicID string) {
	children, err := f.storage.Repo.ListEpicChildren(ctx, epicID)
	if err != nil {
		return
	}
	for _, c := range children {
		if !slices.Contains(c.Labels, epicplan.IntegrationFixLabel) {
			continue
		}
		if err := f.Promote(ctx, c.ID); err != nil {
			log.Warn("[Epic] could not promote a fix item", "item", c.ID, "error", err)
		}
	}
}

// answeredEscalations returns the epic's answered escalations, newest first.
func (f *Flow) answeredEscalations(ctx context.Context, epicID string) ([]*domain.GuidanceRequestData, error) {
	id, err := uuid.Parse(epicID)
	if err != nil {
		return nil, fmt.Errorf("parse epic id: %w", err)
	}
	rows, _, _, err := f.storage.ListGuidanceRequestsForScope(ctx, domain.RequestScopeBacklogItem, id.String(), 0)
	if err != nil {
		return nil, err
	}
	var out []*domain.GuidanceRequestData
	for _, r := range rows {
		if r.Status() == domain.GuidanceRequestStatusAnswered && strings.HasPrefix(r.LegacyQuestionText(), epicplan.EscalationPrefix) {
			out = append(out, r)
		}
	}
	return out, nil
}

// UnconsumedAnswers returns owner answers that have not yet reached a planner through a re-plan.
// A budget answer only resumes the epic, so it is never returned.
func (f *Flow) UnconsumedAnswers(ctx context.Context, epic *backlogdto.BacklogItemData) ([]*domain.GuidanceRequestData, error) {
	answered, err := f.answeredEscalations(ctx, epic.ID)
	if err != nil {
		return nil, err
	}
	var out []*domain.GuidanceRequestData
	for _, r := range answered {
		if strings.HasPrefix(r.QuestionText, epicplan.EscalationPrefix+epicplan.BudgetEscalationKind) {
			continue
		}
		marker := answerMarker(r.ID)
		if !slices.ContainsFunc(epicplan.ParseLog(epic.PlanLog), func(e epicplan.LogEntry) bool { return strings.Contains(e.Reason, marker) }) {
			out = append(out, r)
		}
	}
	return out, nil
}

// AnswersForPrompt renders the latest owner answers for a planner prompt, "" when there are none.
func (f *Flow) AnswersForPrompt(ctx context.Context, epicID string) string {
	answered, err := f.answeredEscalations(ctx, epicID)
	if err != nil || len(answered) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("Owner answers to earlier escalations (newest first); follow them:\n")
	for i, r := range answered {
		if i == 5 {
			break
		}
		fmt.Fprintf(&b, "- question: %q\n  answer: %q\n", epicplan.SanitizeText(r.QuestionText, 600), epicplan.SanitizeText(r.Answer, 1000))
	}
	return b.String()
}

func answerMarker(guidanceID string) string { return "[g:" + guidanceID + "]" }

// ownerAnsweredPrefix starts the plan-log reason of a re-plan driven by the owner's answer.
const ownerAnsweredPrefix = "owner answered "

func answerReason(answers []*domain.GuidanceRequestData) string {
	var b strings.Builder
	b.WriteString(ownerAnsweredPrefix)
	for _, a := range answers {
		b.WriteString(answerMarker(a.ID))
	}
	b.WriteString(": " + epicplan.SanitizeText(answers[0].Answer, 300))
	return b.String()
}
