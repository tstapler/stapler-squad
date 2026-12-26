package prset

import (
	"context"
	"errors"
	"fmt"

	"github.com/tstapler/stapler-squad/session/domain"

	"github.com/tstapler/stapler-squad/github"
	"github.com/tstapler/stapler-squad/log"
)

// PR Tracking Methods for Instance
// These methods provide GitHub PR lifecycle management for sessions created from PR URLs

// ErrNoPullRequest means the session has no PR for an action to target; an unset
// selector never falls through to PR number 0.
var ErrNoPullRequest = errors.New("no pull request")

// ActionClient is the GitHub surface the PR actions call, so tests can observe
// which PR an action reaches without shelling out to gh.
type ActionClient interface {
	MergePR(ctx context.Context, ref github.RepoRef, number int, method string) error
	ClosePR(ctx context.Context, ref github.RepoRef, number int) error
	PostPRComment(ctx context.Context, ref github.RepoRef, number int, body string) error
	GetPRComments(ctx context.Context, ref github.RepoRef, number int) ([]github.PRComment, error)
	GetPRDiff(ctx context.Context, ref github.RepoRef, number int) (string, error)
}

type realPRActions struct{}

func (realPRActions) MergePR(ctx context.Context, r github.RepoRef, n int, m string) error {
	return github.MergePR(ctx, r, n, m)
}
func (realPRActions) ClosePR(ctx context.Context, r github.RepoRef, n int) error {
	return github.ClosePR(ctx, r, n)
}
func (realPRActions) PostPRComment(ctx context.Context, r github.RepoRef, n int, b string) error {
	return github.PostPRComment(ctx, r, n, b)
}
func (realPRActions) GetPRComments(ctx context.Context, r github.RepoRef, n int) ([]github.PRComment, error) {
	return github.GetPRComments(ctx, r, n)
}
func (realPRActions) GetPRDiff(ctx context.Context, r github.RepoRef, n int) (string, error) {
	return github.GetPRDiff(ctx, r, n)
}

// SetActionClient replaces the GitHub client the PR actions use. It takes no lock: call it before
// the instance serves requests (wiring and tests only).
func (t Tracker) SetActionClient(c ActionClient) { t.state.actions = c }

func (t Tracker) actionClient() ActionClient {
	if t.state.actions != nil {
		return t.state.actions
	}
	return realPRActions{}
}

// ResolveTarget names the PR an action targets: ref when given (it must belong
// to the session), else the session's active PR, else the legacy single PR.
func (t Tracker) ResolveTarget(ref *domain.PRRef) (domain.PRRef, error) { return t.resolvePR(ref) }

// resolvePR names the PR an action targets. A nil ref means the session's active
// PR (the legacy scalars for a session without links). An explicit ref must be
// attached to the session, so an action never reaches a PR the session does not
// hold. A session with no PR at all fails with ErrNoPullRequest.
func (t Tracker) resolvePR(ref *domain.PRRef) (domain.PRRef, error) {
	snap := t.host.Snapshot()
	if ref != nil {
		return t.resolveExplicitPR(snap, *ref)
	}
	if active := domain.ActivePR(snap.GitHub.PRs, snap.Branch); active != nil {
		return active.Ref, nil
	}
	return t.legacyPRRef()
}

func (t Tracker) resolveExplicitPR(snap *domain.InstanceSnapshot, ref domain.PRRef) (domain.PRRef, error) {
	if ref.IsZero() {
		return domain.PRRef{}, ErrZeroPRRef
	}
	if domain.IndexOfPR(snap.GitHub.PRs, ref) >= 0 {
		return ref, nil
	}
	if len(snap.GitHub.PRs) == 0 {
		if legacy, err := t.legacyPRRef(); err == nil && legacy == ref {
			return ref, nil
		}
	}
	return domain.PRRef{}, fmt.Errorf("%w: %s", ErrPRNotAttached, ref)
}

func (t Tracker) legacyPRRef() (domain.PRRef, error) {
	gh := t.host.GitHub()
	if !gh.IsPRSession() {
		return domain.PRRef{}, fmt.Errorf("instance '%s' is not a PR session: %w", t.title(), ErrNoPullRequest)
	}
	resolved, err := domain.NewPRRef(gh.Host, gh.Owner, gh.Repo, gh.PRNumber)
	if err != nil {
		return domain.PRRef{}, fmt.Errorf("invalid repo ref for instance '%s': %w", t.title(), err)
	}
	return resolved, nil
}

// PRRepoRef converts a PRRef to the github package's repo reference. github.com is
// the empty host there, matching what the legacy scalars carried.
func PRRepoRef(r domain.PRRef) (github.RepoRef, error) {
	host := r.Host()
	if domain.IsGitHubCom(host) {
		host = ""
	}
	return github.NewRepoRefWithHost(r.Owner(), r.Repo(), host)
}

// RefreshPRInfo fetches the latest PR information from GitHub
// Returns an error if this is not a PR session or if the GitHub API call fails
func (t Tracker) RefreshPRInfo(ctx context.Context) (*github.PRInfo, error) {
	pr, err := t.resolvePR(nil)
	if err != nil {
		return nil, err
	}
	return t.refreshPRInfoFor(ctx, pr)
}

func (t Tracker) refreshPRInfoFor(ctx context.Context, pr domain.PRRef) (*github.PRInfo, error) {
	log.Info("refreshing PR info", "session", t.title(), "pr", pr.Number(), "owner", pr.Owner(), "repo", pr.Repo())

	ref, err := PRRepoRef(pr)
	if err != nil {
		return nil, fmt.Errorf("invalid repo ref for instance '%s': %w", t.title(), err)
	}
	prInfo, err := github.GetPRInfoCtx(ctx, ref, pr.Number())
	if err != nil {
		return nil, fmt.Errorf("failed to fetch PR info for instance '%s': %w", t.title(), err)
	}

	log.Info("successfully refreshed PR info", "session", t.title(), "title", prInfo.Title, "state", prInfo.State)

	return prInfo, nil
}

// GetPRComments fetches all comments on the PR
// Returns an error if this is not a PR session or if the GitHub API call fails
func (t Tracker) GetPRComments(ctx context.Context, target *domain.PRRef) ([]github.PRComment, error) {
	pr, err := t.resolvePR(target)
	if err != nil {
		return nil, err
	}

	log.Info("fetching PR comments", "session", t.title(), "pr", pr.Number(), "owner", pr.Owner(), "repo", pr.Repo())

	ref, err := PRRepoRef(pr)
	if err != nil {
		return nil, fmt.Errorf("invalid repo ref for instance '%s': %w", t.title(), err)
	}
	comments, err := t.actionClient().GetPRComments(ctx, ref, pr.Number())
	if err != nil {
		return nil, fmt.Errorf("failed to fetch PR comments for instance '%s': %w", t.title(), err)
	}

	log.Info("successfully fetched PR comments", "session", t.title(), "count", len(comments))

	return comments, nil
}

// GetPRDiff fetches the diff for the PR
// Returns an error if this is not a PR session or if the GitHub API call fails
func (t Tracker) GetPRDiff(ctx context.Context, target *domain.PRRef) (string, error) {
	pr, err := t.resolvePR(target)
	if err != nil {
		return "", err
	}

	log.Info("fetching PR diff", "session", t.title(), "pr", pr.Number(), "owner", pr.Owner(), "repo", pr.Repo())

	ref, err := PRRepoRef(pr)
	if err != nil {
		return "", fmt.Errorf("invalid repo ref for instance '%s': %w", t.title(), err)
	}
	diff, err := t.actionClient().GetPRDiff(ctx, ref, pr.Number())
	if err != nil {
		return "", fmt.Errorf("failed to fetch PR diff for instance '%s': %w", t.title(), err)
	}

	log.Info("successfully fetched PR diff", "session", t.title(), "bytes", len(diff))

	return diff, nil
}

// PostComment posts a comment to the PR
// Returns an error if this is not a PR session or if the GitHub API call fails
func (t Tracker) PostComment(ctx context.Context, target *domain.PRRef, body string) error {
	pr, err := t.resolvePR(target)
	if err != nil {
		return err
	}

	if body == "" {
		return fmt.Errorf("comment body cannot be empty")
	}

	log.Info("posting comment to PR", "pr", pr.Number(), "session", t.title())

	ref, err := PRRepoRef(pr)
	if err != nil {
		return fmt.Errorf("invalid repo ref for instance '%s': %w", t.title(), err)
	}
	if err := t.actionClient().PostPRComment(ctx, ref, pr.Number(), body); err != nil {
		return fmt.Errorf("failed to post comment to PR for instance '%s': %w", t.title(), err)
	}

	log.Info("successfully posted comment to PR", "pr", pr.Number(), "session", t.title())

	return nil
}

// SetCommitStatus posts a commit status to the PR's current head commit via the GitHub
// Statuses API. It re-fetches PR info first so the status always lands on the current
// HEAD SHA rather than a stale one cached before a force-push or rebase.
// Returns an error if this is not a PR session or if the GitHub API call fails.
//
// Currently has no non-test callers; an untagged ctx inherits GitHubCallOriginFrom's
// background default until a caller exists.
func (t Tracker) SetCommitStatus(ctx context.Context, state github.CommitStatusState, statusContext, description string) error {
	pr, err := t.resolvePR(nil)
	if err != nil {
		return err
	}

	prInfo, err := t.RefreshPRInfo(ctx)
	if err != nil {
		return err
	}

	req, err := github.NewCommitStatusRequest(prInfo.HeadSHA, state, statusContext, description)
	if err != nil {
		return fmt.Errorf("invalid commit status request for instance '%s': %w", t.title(), err)
	}

	repo, err := PRRepoRef(pr)
	if err != nil {
		return fmt.Errorf("invalid repo ref for instance '%s': %w", t.title(), err)
	}

	log.Info("setting commit status on PR", "pr", pr.Number(), "session", t.title(), "sha", prInfo.HeadSHA, "state", state, "context", statusContext)

	if err := github.SetCommitStatus(repo, req); err != nil {
		return fmt.Errorf("failed to set commit status for instance '%s': %w", t.title(), err)
	}

	log.Info("successfully set commit status on PR", "pr", pr.Number(), "session", t.title(), "sha", prInfo.HeadSHA, "state", state)

	return nil
}

// MergePR merges the PR using the specified merge method
// method can be: "merge", "squash", or "rebase"
// Returns an error if this is not a PR session or if the GitHub API call fails
func (t Tracker) MergePR(ctx context.Context, target *domain.PRRef, method string) error {
	pr, err := t.resolvePR(target)
	if err != nil {
		return err
	}

	// Validate merge method
	switch method {
	case "merge", "squash", "rebase":
		// Valid method
	case "":
		method = "merge" // Default to merge if not specified
	default:
		return fmt.Errorf("invalid merge method '%s': must be 'merge', 'squash', or 'rebase'", method)
	}

	log.Info("merging PR", "pr", pr.Number(), "session", t.title(), "method", method)

	ref, err := PRRepoRef(pr)
	if err != nil {
		return fmt.Errorf("invalid repo ref for instance '%s': %w", t.title(), err)
	}
	if err := t.actionClient().MergePR(ctx, ref, pr.Number(), method); err != nil {
		return fmt.Errorf("failed to merge PR for instance '%s': %w", t.title(), err)
	}

	log.Info("successfully merged PR", "pr", pr.Number(), "session", t.title())

	return nil
}

// ClosePR closes the PR without merging
// Returns an error if this is not a PR session or if the GitHub API call fails
func (t Tracker) ClosePR(ctx context.Context, target *domain.PRRef) error {
	pr, err := t.resolvePR(target)
	if err != nil {
		return err
	}

	log.Info("closing PR without merging", "pr", pr.Number(), "session", t.title())

	ref, err := PRRepoRef(pr)
	if err != nil {
		return fmt.Errorf("invalid repo ref for instance '%s': %w", t.title(), err)
	}
	if err := t.actionClient().ClosePR(ctx, ref, pr.Number()); err != nil {
		return fmt.Errorf("failed to close PR for instance '%s': %w", t.title(), err)
	}

	log.Info("successfully closed PR", "pr", pr.Number(), "session", t.title())

	return nil
}

// GeneratePRContextPrompt generates a context prompt for Claude based on PR information
// This can be used to initialize a Claude Code session with comprehensive PR context
// Returns an error if this is not a PR session or if the GitHub API call fails
//
// Currently has no non-test callers; an untagged ctx inherits GitHubCallOriginFrom's
// background default until a caller exists.
func (t Tracker) GeneratePRContextPrompt(ctx context.Context, target *domain.PRRef) (string, error) {
	pr, err := t.resolvePR(target)
	if err != nil {
		return "", err
	}

	log.Info("generating PR context prompt", "session", t.title(), "pr", pr.Number(), "owner", pr.Owner(), "repo", pr.Repo())

	// Fetch PR information
	prInfo, err := t.refreshPRInfoFor(ctx, pr)
	if err != nil {
		return "", fmt.Errorf("failed to fetch PR info for context prompt: %w", err)
	}

	// Generate prompt with PR description
	prompt := github.GeneratePRPrompt(prInfo, true)

	log.Info("successfully generated PR context prompt", "session", t.title(), "bytes", len(prompt))

	return prompt, nil
}

var _ ActionClient = realPRActions{}
