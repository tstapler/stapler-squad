package backlog

// A tracked PR can live in a different repo than the item's workspace, as with
// a fork's PR opened upstream. These are the paths that differ for such a PR.

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/tstapler/stapler-squad/github"
	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/session"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/backlogdto"
	"github.com/tstapler/stapler-squad/session/ent"
	"github.com/tstapler/stapler-squad/session/repopath"
)

// outputPRRejected is the reason given for a PR from agent output that did not
// verify as the item's.
const outputPRRejected = "nothing ties it to this item's work; to attach it, call report_pr_created with override_reason from the item's work session"

// shipReportsRejection marks the context of shipViaAgentOrFallback's own
// one-shot, so the out-of-band side effect leaves a rejected PR for it to report.
type shipReportsRejection struct{}

// outputPRUnchecked opens the reason given when that verification itself failed.
const outputPRUnchecked = "it could not be checked"

// outputPRRejection explains why a PR from agent output was not recorded;
// checkErr is set when the check itself failed.
func outputPRRejection(checkErr error) error {
	if checkErr != nil {
		return fmt.Errorf("%s (%w); retry, or attach it with report_pr_created from the item's work session", outputPRUnchecked, checkErr)
	}
	return errors.New(outputPRRejected)
}

// shipHeld reports a PASS whose ship failed since the verdict: retries belong to
// the push_failed row's backoff, and reapplying the verdict would ship every tick.
// Snoozed rows count. A query failure is logged and holds nothing.
func (l *BacklogLifecycleListener) shipHeld(ctx context.Context, er *session.EntRepository, item *backlogdto.BacklogItemData, verdictAt time.Time) bool {
	rows, err := er.ListStuckStatesForItem(ctx, item.ID)
	if err != nil {
		log.WarningLog().Printf("[BacklogLifecycle] shipHeld ListStuckStatesForItem item=%s: %v", item.ID, err)
		return false
	}
	return slices.ContainsFunc(rows, func(row backlogdto.StuckStateHistoryData) bool {
		return row.Reason == domain.StuckReasonPushFailed && row.ResolvedAt == nil && row.LastCheckedAt.After(verdictAt)
	})
}

// freshShipBudget gives an open push_failed row a new retry budget when a verdict
// newer than its last failure ships. The exit-event path ships without consulting
// shipHeld, so a repeated event for an older verdict must keep the spent budget.
func (l *BacklogLifecycleListener) freshShipBudget(ctx context.Context, item *backlogdto.BacklogItemData, verdictAt time.Time) {
	if l.shipHeld(ctx, l.storage.Repo, item, verdictAt) {
		return
	}
	if _, err := l.storage.ResetStuckRemediation(ctx, item.ID, domain.StuckReasonPushFailed); err != nil {
		log.WarningLog().Printf("[BacklogLifecycle] freshShipBudget ResetStuckRemediation item=%s: %v", item.ID, err)
	}
}

// keptCrossRepoPR ships rework for an item whose tracked PR is in another repo:
// it commits and pushes the workspace branch, but never creates or replaces the
// PR, enables auto-merge or requests review, which would all act on this repo.
// Reports whether the item was handled.
func (l *BacklogLifecycleListener) keptCrossRepoPR(ctx context.Context, item *backlogdto.BacklogItemData, is backlogdto.ItemSessionSummary) bool {
	repo, cross := repopath.CrossRepoPR(item.PrURL, item.RepoPath)
	if !cross || item.PrNumber <= 0 {
		return false
	}
	if err := l.pushCrossRepoRework(ctx, item, is); err != nil {
		l.stayInReviewTitled(ctx, "Cross-repo PR needs you", item.ID, item.Title,
			fmt.Sprintf("tracked PR #%d in %s may not have the latest work", item.PrNumber, repo), err)
		return true
	}
	if transErr := l.resolveToPRPending(ctx, item.ID, "", "pushAndCreatePR"); transErr != nil {
		l.handlePRPendingTransitionFailed(ctx, item.ID, "keptCrossRepoPR", transErr)
		return true
	}
	l.notify(item.ID,
		"Auto-merge not enabled",
		fmt.Sprintf("%s — PR #%d is in %s, not this workspace's repo. Handle and merge it there.", item.Title, item.PrNumber, repo),
		8,           // sessionv1.NotificationType_NOTIFICATION_TYPE_WARNING
		false, true, // urgent, important
	)
	return true
}

// pushCrossRepoRework commits the session's workspace branch and pushes it when
// it has commits the tracked PR lacks. It errors when the PR will not pick them up.
func (l *BacklogLifecycleListener) pushCrossRepoRework(ctx context.Context, item *backlogdto.BacklogItemData, is backlogdto.ItemSessionSummary) error {
	wt, wtErr := l.storage.GetWorktreeDataBySessionUUID(ctx, is.SessionUUID)
	if wtErr != nil {
		return fmt.Errorf("read the session's worktree: %w", wtErr)
	}
	if wt.WorktreePath == "" {
		return nil // no local work to push
	}
	info, err := l.getPRByNumberFinder()(ctx, wt.RepoPath, item.PrURL, item.PrNumber)
	if err != nil {
		return fmt.Errorf("could not look up the PR before pushing branch %s: %w", wt.BranchName, err)
	}
	g := l.getPRCreatorFactory()(wt.RepoPath, wt.WorktreePath, wt.SessionName, wt.BranchName, wt.BaseCommitSHA)
	if err := g.CommitChanges(prePRCommitMessage(item.Title)); err != nil {
		return fmt.Errorf("commit failed: %w", err)
	}
	tip := l.storage.ResolveLatestWorkCommit(ctx, is.SessionUUID, wt.RepoPath)
	if tip != "" && (tip == info.HeadSHA || tip == wt.BaseCommitSHA) {
		return nil // nothing the PR lacks; pushing could recreate a deleted branch
	}
	if err := g.PushBranch(); err != nil {
		return fmt.Errorf("push failed: %w", err)
	}
	if prFollowsBranch(info, item.PrURL, wt) {
		return nil
	}
	return fmt.Errorf("branch %s was pushed to origin, but the PR is %s with head %q; open a follow-up PR from that branch and report it",
		wt.BranchName, info.State, info.HeadRef)
}

// prFollowsBranch reports whether pushing wt's branch to origin updates the PR.
func prFollowsBranch(info *github.PRInfo, prURL string, wt domain.GitWorktreeData) bool {
	pr, ok := repopath.PRURLRepo(prURL)
	if !ok || !strings.EqualFold(info.State, github.PRStateOpen) || info.HeadRef != wt.BranchName {
		return false
	}
	owner, name, _ := strings.Cut(info.HeadRepo, "/")
	head, err := github.NewRepoRefWithHost(owner, name, pr.Host())
	return err == nil && repopath.OriginIs(wt.RepoPath, head)
}

// authoredBySelf reports whether author is the login this server is
// authenticated as on prURL's host. An unknown login is an error.
func (l *BacklogLifecycleListener) authoredBySelf(ctx context.Context, prURL, author string) (bool, error) {
	ref, ok := repopath.PRURLRepo(prURL)
	if !ok {
		return false, nil
	}
	login, err := l.selfLogin(ctx, ref.Host())
	if err != nil {
		return false, fmt.Errorf("resolve own GitHub login: %w", err)
	}
	if login == "" {
		return false, fmt.Errorf("not authenticated to GitHub, so authorship of %s is unknown", prURL)
	}
	return author == login, nil
}

// UnverifiedPRDisclaimer is the warning to prepend to a fix session's context
// when itemID's tracked PR is in another repo and does not verify as the item's;
// "" otherwise. A nil listener verifies nothing.
func (l *BacklogLifecycleListener) UnverifiedPRDisclaimer(ctx context.Context, item *backlogdto.BacklogItemData) string {
	if _, cross := repopath.CrossRepoPR(item.PrURL, item.RepoPath); !cross {
		return ""
	}
	if l != nil && l.verifyPRAssociationForFixSpawn(ctx, item.ID, item.RepoPath, item.PrURL, item.PrNumber) {
		return ""
	}
	return unverifiedPRAssociationDisclaimer
}

// AcceptsOutputPR reports whether a PR URL read from agent output may be
// recorded for work on branch in repoPath: a PR in that repo may, any other
// only under verifyPRBelongsToItem's rule. Safe on a nil listener.
func (l *BacklogLifecycleListener) AcceptsOutputPR(ctx context.Context, repoPath, branch, prURL string) bool {
	parsed, err := repopath.ParseGitHubURLWithHosts(prURL, repopath.EnterpriseHostsForRemoteParsing())
	if err != nil {
		return false
	}
	if _, ok := repopath.PRURLRepo(prURL); !ok {
		return false
	}
	if _, cross := repopath.CrossRepoPR(prURL, repoPath); !cross {
		return true
	}
	if l == nil || branch == "" {
		return false
	}
	matches, err := l.verifyPRBelongsToItem(ctx, repoPath, prURL, prOwnership{branches: []string{branch}}, parsed.PRNumber)
	return err == nil && matches
}

// acceptsItemOutputPR is AcceptsOutputPR judged against item's latest work
// session. The error is set when the PR could not be checked.
func (l *BacklogLifecycleListener) acceptsItemOutputPR(ctx context.Context, item *backlogdto.BacklogItemData, prURL string, prNumber int) (bool, error) {
	if _, ok := repopath.PRURLRepo(prURL); !ok {
		return false, nil
	}
	if _, cross := repopath.CrossRepoPR(prURL, item.RepoPath); !cross {
		return true, nil
	}
	return l.verifyPRAssociation(ctx, item.ID, item.RepoPath, prURL, prNumber)
}

// holdUnverifiedCrossRepoPR keeps an unverified PR from another repo out of fix
// sessions; it records a stuck row and notifies once instead. A rate-limited
// lookup just retries next tick.
func (l *BacklogLifecycleListener) holdUnverifiedCrossRepoPR(ctx context.Context, er *session.EntRepository, item *ent.BacklogItem, prURL string, verified bool, verifyErr error) bool {
	if _, cross := repopath.CrossRepoPR(prURL, item.RepoPath); !cross || verified {
		return false
	}
	if verifyErr != nil && github.IsTransientRequestError(verifyErr) {
		return true
	}
	itemID := item.ID.String()
	detail := fmt.Sprintf("%s is closed or failing, but nothing ties it to this item's work, so no fix session was started", prURL)
	applied, err := er.MarkStuck(ctx, itemID, domain.StuckReasonPRNeedsFix, domain.BacklogStatusPRPending, detail)
	if err != nil || !applied {
		if err != nil {
			log.WarningLog().Printf("[BacklogLifecycle] holdUnverifiedCrossRepoPR MarkStuck item=%s: %v", itemID, err)
		}
		return true
	}
	rows, findErr := er.FindOpenStuckStates(ctx)
	if findErr != nil {
		log.WarningLog().Printf("[BacklogLifecycle] holdUnverifiedCrossRepoPR FindOpenStuckStates item=%s: %v", itemID, findErr)
		return true
	}
	row, ok := backlogdto.FindOpenStuckStateFor(rows, itemID, domain.StuckReasonPRNeedsFix)
	if !ok || row.NotifiedAt != nil {
		return true
	}
	l.notify(itemID, "Cross-repo PR needs you", fmt.Sprintf("%s — %s.", item.Title, detail),
		8,           // sessionv1.NotificationType_NOTIFICATION_TYPE_WARNING
		false, true, // urgent, important
	)
	if _, notifyErr := er.MarkStuckNotified(ctx, itemID, domain.StuckReasonPRNeedsFix); notifyErr != nil {
		log.WarningLog().Printf("[BacklogLifecycle] holdUnverifiedCrossRepoPR MarkStuckNotified item=%s: %v", itemID, notifyErr)
	}
	return true
}
