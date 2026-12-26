package backlog

import (
	"context"
	"fmt"
	"strings"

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
	Disarm(ctx context.Context, repo github.RepoRef, number int)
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
	hold, repo, held := l.mergeHeld(repoPath, prURL)
	if held && repo.IsValid() {
		hold.Defer(repo, prNumber)
	}
	return held
}

// disarmIfHeld takes back an auto-merge just armed if the hold came on meanwhile.
func (l *BacklogLifecycleListener) disarmIfHeld(ctx context.Context, repoPath, prURL string, prNumber int) {
	hold, repo, held := l.mergeHeld(repoPath, prURL)
	if held && repo.IsValid() {
		hold.Disarm(ctx, repo, prNumber)
	}
}

func (l *BacklogLifecycleListener) mergeHeld(repoPath, prURL string) (MergeHold, github.RepoRef, bool) {
	l.repoSettingsMu.Lock()
	hold := l.mergeHold
	l.repoSettingsMu.Unlock()
	if hold == nil {
		return nil, github.RepoRef{}, false
	}
	repo, err := repopath.ResolvePRRepo(prURL, repoPath)
	if err != nil {
		repo = github.RepoRef{}
	}
	// Asked even for an unresolved repository, so the owner's switch never fails open.
	return hold, repo, hold.Held(repo)
}

// Enabled reports whether the backlog feature is on.
func (l *BacklogLifecycleListener) Enabled() bool { return l.enabled.Load() }

const mergeHoldPageSize = 500

// MergeHoldTargets lists every backlog PR (including ones agents opened or armed
// themselves) and the repositories with work that could still merge.
func (l *BacklogLifecycleListener) MergeHoldTargets(ctx context.Context) (mergehold.Targets, error) {
	b := targetBuilder{remotes: map[string]github.RepoRef{}, prs: map[string]int{}, repos: map[github.RepoRef]bool{}}
	for offset := 0; ; offset += mergeHoldPageSize {
		items, err := l.storage.ListBacklogItems(ctx, backlogdto.BacklogItemFilter{Limit: mergeHoldPageSize, Offset: offset})
		if err != nil {
			return mergehold.Targets{}, fmt.Errorf("merge hold targets: %w", err)
		}
		for _, item := range items {
			l.addMergeHoldItem(ctx, &b, item)
		}
		if len(items) < mergeHoldPageSize {
			return b.targets, nil
		}
	}
}

func (l *BacklogLifecycleListener) addMergeHoldItem(ctx context.Context, b *targetBuilder, item backlogdto.BacklogItemData) {
	switch domain.BacklogStatus(item.Status) {
	case domain.BacklogStatusReady, domain.BacklogStatusQueued, domain.BacklogStatusInProgress,
		domain.BacklogStatusReview, domain.BacklogStatusPRPending:
	default:
		b.addPR(item.PrURL, item.PrNumber, false)
		return
	}
	b.addPR(item.PrURL, item.PrNumber, true)
	b.addWorkspace(item.RepoPath)
	prs, err := l.storage.Repo.ItemPRsByID(ctx, item.ID)
	if err != nil {
		log.WarningLog().Printf("[BacklogLifecycle] merge hold item=%s PR set: %v", item.ID, err)
		return
	}
	for _, pr := range prs {
		b.addRef(pr.Ref, true)
	}
}

type targetBuilder struct {
	targets mergehold.Targets
	remotes map[string]github.RepoRef // repo path -> origin, zero when unreadable
	prs     map[string]int            // lowercased repo#number -> index in targets.PRs
	repos   map[github.RepoRef]bool
}

func (b *targetBuilder) addPR(prURL string, number int, active bool) {
	if repo, ok := repopath.PRURLRepo(prURL); ok && number > 0 {
		b.add(repo, number, active)
	}
}

// addRef adds a linked PR by its ref, since a link need not carry a URL.
func (b *targetBuilder) addRef(pr domain.PRRef, active bool) {
	host := pr.Host()
	if domain.IsGitHubCom(host) {
		host = "" // RepoRef spells github.com as ""
	}
	if repo, err := github.NewRepoRefWithHost(pr.Owner(), pr.Repo(), host); err == nil {
		b.add(repo, pr.Number(), active)
	}
}

func (b *targetBuilder) add(repo github.RepoRef, number int, active bool) {
	key := strings.ToLower(fmt.Sprintf("%s/%s/%s#%d", repo.Host(), repo.Owner(), repo.Repo(), number))
	i, seen := b.prs[key]
	if !seen {
		i = len(b.targets.PRs)
		b.prs[key] = i
		b.targets.PRs = append(b.targets.PRs, mergehold.TrackedPR{Repo: repo, Number: number})
	}
	if active {
		b.targets.PRs[i].Active = true
		b.addRepo(repo)
	}
}

func (b *targetBuilder) addWorkspace(repoPath string) {
	ref, done := b.remotes[repoPath]
	if !done && repoPath != "" {
		var err error
		ref, err = github.GetOwnerRepoFromRemote(repoPath, repopath.EnterpriseHostsForRemoteParsing())
		if err != nil {
			ref = github.RepoRef{}
		}
		b.remotes[repoPath] = ref
	}
	b.addRepo(ref)
}

func (b *targetBuilder) addRepo(ref github.RepoRef) {
	if !ref.IsValid() || b.repos[ref] {
		return
	}
	b.repos[ref] = true
	b.targets.Repos = append(b.targets.Repos, ref)
}
