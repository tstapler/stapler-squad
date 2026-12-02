package backlogaux

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/backlogdto"
	"github.com/tstapler/stapler-squad/session/instance"
)

// BuildCompletionReviewContext assembles the text the completion reviewer reads for a
// backlog item that reached done: title, description, AC checklist, triage notes, the most
// recent review verdict, and a best-effort diff summary. Adapted from BuildSessionInitialPrompt.
// Each optional section is omitted entirely (no placeholder) when its data is absent — the SkipReviewGate path has
// no verdict, and a cleaned-up worktree is why the diff summary uses persisted commit fields
// instead of a live diff.
// redact is applied to every free-text field before it is truncated, so a cut cannot
// leave part of a secret that no longer matches. Each field is cut to
// MaxRedactInputBytes first, so redaction never scans an unbounded body; every field is
// shortened far below that afterwards.
func BuildCompletionReviewContext(item *backlogdto.BacklogItemData, sessions []backlogdto.ItemSessionSummary, redact func(string) string) string {
	if item == nil {
		return ""
	}
	redactCapped := redact
	redact = func(s string) string { return redactCapped(capBytes(s, MaxRedactInputBytes)) }
	var sb strings.Builder
	fmt.Fprintf(&sb, "## Completed Item\nTitle: %s\n", domain.TruncateField(redact(item.Title), 300))
	if d := strings.TrimSpace(domain.SanitizeField(redact(item.Description), 2000)); d != "" {
		fmt.Fprintf(&sb, "\n## Description\n%s\n", d)
	}
	criteria, _ := domain.ParseAcCriteria(item.AcceptanceCriteria)
	for i := range criteria {
		criteria[i].Text = redact(criteria[i].Text)
	}
	fmt.Fprintf(&sb, "\n## Acceptance Criteria (final status)\n%s\n", domain.BuildAcChecklist(criteria))
	if n := strings.TrimSpace(domain.SanitizeField(redact(item.Notes), 1000)); n != "" {
		fmt.Fprintf(&sb, "\n## Triage Notes\n%s\n", n)
	}
	writeCompletionVerdictSection(&sb, sessions, redact)
	writeCompletionDiffSection(&sb, sessions, redact)
	// Item text is untrusted: neutralize the prompt envelope's closing tag everywhere.
	return strings.ReplaceAll(sb.String(), "</completed_item>", "[/completed_item]")
}

// MaxRedactInputBytes is the most text of one field that is handed to the redactor.
const MaxRedactInputBytes = 64 << 10

// capBytes cuts s to at most n bytes, on a character boundary.
func capBytes(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

func writeCompletionVerdictSection(sb *strings.Builder, sessions []backlogdto.ItemSessionSummary, redact func(string) string) {
	verdicts := ReviewVerdictSummariesMostRecentFirst(sessions)
	if len(verdicts) == 0 {
		return
	}
	v := verdicts[0]
	fmt.Fprintf(sb, "\n## Review Verdict\nOutcome: %s\n", v.OverallOutcome)
	if s := strings.TrimSpace(domain.SanitizeField(redact(v.Summary), 1000)); s != "" {
		fmt.Fprintf(sb, "Summary: %s\n", s)
	}
	per, err := domain.ParsePerCriterionVerdicts(v.PerCriterion)
	if err != nil {
		return // treated as "no per-criterion evidence", not fatal
	}
	for _, c := range per {
		fmt.Fprintf(sb, "- criterion %d: %s — %s\n", c.CriterionIndex, c.Outcome, domain.SanitizeField(redact(c.Evidence), 300))
	}
}

func writeCompletionDiffSection(sb *strings.Builder, sessions []backlogdto.ItemSessionSummary, redact func(string) string) {
	for i := len(sessions) - 1; i >= 0; i-- {
		s := sessions[i]
		if s.Role != instance.SessionRoleWork || (s.LastCommitMessage == "" && s.CommitCountSinceSpawn == 0) {
			continue
		}
		fmt.Fprintf(sb, "\n## Work Summary\nCommits: %d\nLast commit: %s\n", s.CommitCountSinceSpawn, domain.SanitizeField(redact(s.LastCommitMessage), 300))
		return
	}
}

// ExtractJSONObjects returns every top-level JSON object found in raw, in order, tolerating
// surrounding prose and markdown fences. Exported for server/services' completion-review parser.
func ExtractJSONObjects(raw string) []string { return domain.ExtractTopLevelJSONObjects(raw) }
