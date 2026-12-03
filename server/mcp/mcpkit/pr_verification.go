package mcpkit

import (
	"context"
	"errors"

	githubpkg "github.com/tstapler/stapler-squad/github"
	"github.com/tstapler/stapler-squad/log"
)

// PRVerification is the result of cross-checking a self-reported PR number
// against GitHub. It replaces a bare (bool, error) return so callers can see
// *why* a mismatch occurred (a different head branch vs. no PR at all) and
// make a policy decision — e.g. reportPRCreated's override path — instead of
// VerifyPRMatchesBranch having to bake that policy in itself.
//
// The implicit invariant Matched ⇒ Exists is enforced at construction by
// NewPRVerification — every PRVerification value, in production and in
// tests, must be built through NewPRVerification, never a bare struct
// literal, or the invariant has no enforcement point.
type PRVerification struct {
	Exists           bool
	Matched          bool
	ActualHeadBranch string
	State            string
	Author           string
}

// NewPRVerification is the sole constructor for PRVerification. It enforces
// Matched ⇒ Exists: a caller passing matched=true with exists=false has
// produced an illegal state (a PR can't match a branch if it doesn't exist).
// Rather than panic — which would take down the whole handler for what's
// almost certainly a code-level logic bug in this package rather than bad
// external input — the violation is forced to matched=false and logged
// loudly via log.ErrorLog().Printf so it's impossible to miss in logs/tests,
// while production keeps running.
//
// Author is not part of this invariant and is carried through unvalidated;
// it is consumed only by reportPRCreated's override-path author-match gate
// (tools_backlog.go's decideOverridePolicy) — this constructor makes no
// policy decision based on it.
func NewPRVerification(exists, matched bool, actualHeadBranch, state, author string) PRVerification {
	if matched && !exists {
		log.ErrorLog().Printf("NewPRVerification: illegal state matched=true with exists=false (actualHeadBranch=%q, state=%q, author=%q) — forcing matched=false", actualHeadBranch, state, author)
		matched = false
	}
	return PRVerification{
		Exists:           exists,
		Matched:          matched,
		ActualHeadBranch: actualHeadBranch,
		State:            state,
		Author:           author,
	}
}

// VerifyPRMatchesBranch confirms a PR number self-reported to
// report_pr_created (tools_backlog.go, Epic 3.1 of "PR Metadata Capture
// Fix" — project_plans/backlog-agent-communication) genuinely exists on
// GitHub, before that self-report is trusted and persisted. A hallucinated,
// stale, or mistyped PR reference would otherwise silently poison the item
// record — a class of bad data the mechanical pushAndCreatePR path
// (session/backlog_lifecycle.go) never has to guard against, since it only
// ever writes PR data it itself just created.
//
// Root-cause fix: this looks the PR up by its immutable number
// (githubpkg.GetPRByNumber) rather than by branch name
// (githubpkg.GetPRForBranch, the prior implementation). A branch-keyed
// lookup silently matches the wrong PR whenever the branch was reused,
// renamed, or (the confirmed real-world case) polluted by another session
// sharing the same worktree, so the caller opened the PR from a different,
// clean branch — the branch name the item is tracked under and the PR's
// actual head branch legitimately diverge, and a branch-keyed lookup cannot
// tell that apart from an unrelated PR.
//
// Because the lookup is now number-keyed, Matched == false with
// Exists == true is a distinct, *possible-to-accept* outcome — it's a real,
// existing PR for this repo whose head branch just doesn't match the item's
// tracked branch, rather than a fabricated PR number. Whether to accept that
// fallback case is a policy decision made by the caller (reportPRCreated's
// decideOverridePolicy, tools_backlog.go), never by this function — it
// stays a pure fact-reporter about what GitHub actually says.
//
// Returns:
//   - (NewPRVerification(false, false, "", "", ""), nil): no PR exists for
//     prNumber in ref's repo at all (githubpkg.ErrNoPR). Callers must NOT
//     persist on this result, with or without an override — re-asking
//     GitHub the same question will not change the answer.
//   - (NewPRVerification(true, ..., info.HeadRef, info.State, info.Author), nil):
//     the PR exists; Matched reflects whether info.HeadRef == expectedBranch.
//   - (PRVerification{}, err): the lookup itself failed (rate limit, network,
//     auth) — transient. Callers should surface a retryable error rather
//     than treating this as a confirmed mismatch or a confirmed non-existence.
func VerifyPRMatchesBranch(ctx context.Context, gh GitHub, ref githubpkg.RepoRef, prNumber int, expectedBranch string) (PRVerification, error) {
	info, err := gh.GetPRByNumber(ctx, ref, prNumber)
	if err != nil {
		if errors.Is(err, githubpkg.ErrNoPR) {
			return NewPRVerification(false, false, "", "", ""), nil
		}
		return PRVerification{}, err
	}
	return NewPRVerification(true, info.HeadRef == expectedBranch, info.HeadRef, info.State, info.Author), nil
}
