package backlog

import (
	"context"
	"fmt"
	"slices"

	"github.com/tstapler/stapler-squad/github"
	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/session/backlog/mergehold"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/backlogdto"
	"github.com/tstapler/stapler-squad/session/repopath"
)

// MergeHold says whether a repository's auto-merge is held, and takes over PRs
// that were therefore not armed. nil means nothing is ever held.
type MergeHold interface {
	Held(repo github.RepoRef) bool
	Defer(repo github.RepoRef, number int)
}

// SetMergeHold wires the auto-merge stop control.
func (l *BacklogLifecycleListener) SetMergeHold(h MergeHold) {
	l.repoSettingsMu.Lock()
	defer l.repoSettingsMu.Unlock()
	l.mergeHold = h
}

// deferAutoMergeIfHeld reports whether the PR's auto-merge must be left unarmed,
// recording it for the hold to arm on release.
func (l *BacklogLifecycleListener) deferAutoMergeIfHeld(repoPath, prURL string, prNumber int) bool {
	l.repoSettingsMu.Lock()
	hold := l.mergeHold
	l.repoSettingsMu.Unlock()
	if hold == nil {
		return false
	}
	repo, err := repopath.ResolvePRRepo(prURL, repoPath)
	if err != nil || !repo.IsValid() || !hold.Held(repo) {
		return false
	}
	hold.Defer(repo, prNumber)
	return true
}

// Enabled reports whether the backlog feature is on.
func (l *BacklogLifecycleListener) Enabled() bool { return l.enabled.Load() }

// MergeHoldTargets lists every backlog PR (including ones agents opened or armed
// themselves) and the repositories with work that could still merge.
func (l *BacklogLifecycleListener) MergeHoldTargets(ctx context.Context) (mergehold.Targets, error) {
	items, err := l.storage.ListBacklogItems(ctx, backlogdto.BacklogItemFilter{})
	if err != nil {
		return mergehold.Targets{}, fmt.Errorf("merge hold targets: %w", err)
	}
	b := targetBuilder{remotes: map[string]github.RepoRef{}, seen: map[string]bool{}}
	open := []domain.BacklogStatus{domain.BacklogStatusReady, domain.BacklogStatusQueued,
		domain.BacklogStatusInProgress, domain.BacklogStatusReview, domain.BacklogStatusPRPending}
	for _, item := range items {
		b.addPR(item.PrURL, item.PrNumber)
		if !slices.Contains(open, domain.BacklogStatus(item.Status)) {
			continue
		}
		b.addWorkspace(item.RepoPath)
		prs, err := l.storage.Repo.ItemPRsByID(ctx, item.ID)
		if err != nil {
			log.WarningLog().Printf("[BacklogLifecycle] merge hold item=%s PR set: %v", item.ID, err)
			continue
		}
		for _, pr := range prs {
			b.addPR(pr.URL, pr.Ref.Number())
		}
	}
	return b.targets, nil
}

type targetBuilder struct {
	targets mergehold.Targets
	remotes map[string]github.RepoRef // repo path -> origin, zero when unreadable
	seen    map[string]bool
}

func (b *targetBuilder) addPR(prURL string, number int) {
	repo, ok := repopath.PRURLRepo(prURL)
	key := fmt.Sprintf("%s#%d", prURL, number)
	if !ok || number <= 0 || b.seen[key] {
		return
	}
	b.seen[key] = true
	b.targets.PRs = append(b.targets.PRs, mergehold.TrackedPR{Repo: repo, Number: number})
}

func (b *targetBuilder) addWorkspace(repoPath string) {
	if _, done := b.remotes[repoPath]; done || repoPath == "" {
		return
	}
	ref, err := github.GetOwnerRepoFromRemote(repoPath, repopath.EnterpriseHostsForRemoteParsing())
	if err != nil {
		ref = github.RepoRef{}
	}
	b.remotes[repoPath] = ref
	if ref.IsValid() {
		b.targets.Repos = append(b.targets.Repos, ref)
	}
}
