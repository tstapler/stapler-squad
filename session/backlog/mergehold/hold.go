// Package mergehold is the stop control for backlog auto-merge: while a
// repository is held (the owner's switch, or a red required check on its default
// branch) no backlog PR stays armed, and PRs it disarmed are re-armed on release.
package mergehold

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/tstapler/stapler-squad/github"
	"github.com/tstapler/stapler-squad/log"
)

const (
	pollEvery  = 5 * time.Second
	sweepEvery = 60 * time.Second
)

// TrackedPR is one pull request the backlog pipeline owns.
type TrackedPR struct {
	Repo   github.RepoRef
	Number int
}

// Targets is what a sweep looks at: the repositories whose default branch
// matters and the backlog's pull requests.
type Targets struct {
	Repos []github.RepoRef
	PRs   []TrackedPR
}

// Gateway is the GitHub surface the hold needs.
type Gateway interface {
	MainHealth(ctx context.Context, repo github.RepoRef) (github.MainHealth, error)
	OpenPRs(ctx context.Context, repo github.RepoRef) ([]github.OpenPR, error)
	EnableAutoMerge(ctx context.Context, repo github.RepoRef, number int, method string) error
	DisableAutoMerge(ctx context.Context, repo github.RepoRef, number int) error
}

// Ports are the hold's collaborators. All are required.
type Ports struct {
	// Switch reports the owner's live hold setting.
	Switch func() bool
	// WatchMain reports whether default branches should be checked for red.
	WatchMain func() bool
	Targets   func(ctx context.Context) (Targets, error)
	GitHub    Gateway
	Notify    func(title, message string, urgent bool)
}

// Hold decides which repositories are held and keeps GitHub's auto-merge in step.
type Hold struct {
	ports Ports
	path  string

	mu    sync.Mutex
	state state
	// failureNotified keeps a repeating disarm/re-arm failure to one notification.
	failureNotified map[string]bool
}

// New loads the persisted hold state from path (a missing file is empty state).
func New(path string, ports Ports) *Hold {
	return &Hold{ports: ports, path: path, state: loadState(path), failureNotified: map[string]bool{}}
}

// Held reports whether auto-merge must not be armed for repo.
func (h *Hold) Held(repo github.RepoRef) bool {
	if h.ports.Switch() {
		return true
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	_, red := h.state.Red[repoKey(repo)]
	return red
}

// Defer records a PR whose auto-merge was not armed because of the hold, so
// release arms it.
func (h *Hold) Defer(repo github.RepoRef, number int) {
	h.remember(repo, number, "SQUASH")
}

// Run sweeps every minute, and within seconds of the owner's switch changing.
func (h *Hold) Run(ctx context.Context) {
	ticker := time.NewTicker(pollEvery)
	defer ticker.Stop()
	var last time.Time
	lastSwitch := h.ports.Switch()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			on := h.ports.Switch()
			if on == lastSwitch && now.Sub(last) < sweepEvery {
				continue
			}
			last, lastSwitch = now, on
			h.safeSweep(ctx)
		}
	}
}

func (h *Hold) safeSweep(ctx context.Context) {
	defer func() {
		if r := recover(); r != nil {
			log.ErrorLog().Printf("[MergeHold] sweep panic: %v", r)
		}
	}()
	h.Sweep(ctx)
}

// Sweep refreshes each watched default branch, then disarms held PRs and re-arms
// released ones. A GitHub error leaves that repository's state as it was.
func (h *Hold) Sweep(ctx context.Context) {
	watch := h.ports.WatchMain()
	on := h.ports.Switch()
	// Nothing to watch, hold or release: skip the queries entirely.
	if !watch && !on && h.idle() {
		return
	}
	targets, err := h.ports.Targets(ctx)
	if err != nil {
		log.WarningLog().Printf("[MergeHold] list targets: %v", err)
		return
	}
	repos := map[string]github.RepoRef{}
	for _, r := range targets.Repos {
		repos[repoKey(r)] = r
	}
	tracked := map[string][]int{}
	for _, pr := range targets.PRs {
		key := repoKey(pr.Repo)
		repos[key] = pr.Repo
		tracked[key] = append(tracked[key], pr.Number)
	}
	for key, r := range h.rememberedRepos() {
		repos[key] = r
	}
	for key, repo := range repos {
		if watch || h.isRed(key) {
			h.checkMain(ctx, repo)
		}
		h.syncPRs(ctx, repo, tracked[key])
	}
}

func (h *Hold) checkMain(ctx context.Context, repo github.RepoRef) {
	health, err := h.ports.GitHub.MainHealth(ctx, repo)
	if err != nil {
		log.WarningLog().Printf("[MergeHold] check %s: %v", repo, err)
		return
	}
	key := repoKey(repo)
	h.mu.Lock()
	before := h.state.Red[key].Failing
	failing := nextFailing(before, health.Required)
	if len(failing) == 0 {
		delete(h.state.Red, key)
	} else {
		h.state.Red[key] = redRepo{Repo: toSaved(repo), Failing: failing}
	}
	if !slices.Equal(before, failing) {
		h.saveLocked()
	}
	h.mu.Unlock()

	switch {
	case len(before) == 0 && len(failing) > 0:
		h.ports.Notify("Backlog auto-merge held: main is red",
			fmt.Sprintf("%s %s: required check(s) %s failed. Backlog PRs will not auto-merge until they pass again.",
				repo, health.Branch, strings.Join(failing, ", ")), true)
	case len(before) > 0 && len(failing) == 0:
		h.ports.Notify("Backlog auto-merge released: main is green",
			fmt.Sprintf("%s %s: %s no longer failing.", repo, health.Branch, strings.Join(before, ", ")), false)
	}
}

// nextFailing keeps a check failing while it is still unfinished. It is released
// by passing, by no longer being required, or by no longer running on the branch,
// which would otherwise hold the repository for good.
func nextFailing(before []string, required map[string]github.CheckResult) []string {
	var failing []string
	for name, result := range required {
		if result == github.CheckFailing || (result == github.CheckUnknown && slices.Contains(before, name)) {
			failing = append(failing, name)
		}
	}
	slices.Sort(failing)
	return failing
}

func (h *Hold) syncPRs(ctx context.Context, repo github.RepoRef, tracked []int) {
	held := h.Held(repo)
	deferred := h.deferred(repo)
	if len(deferred) == 0 && (!held || len(tracked) == 0) {
		return
	}
	open, err := h.ports.GitHub.OpenPRs(ctx, repo)
	if err != nil {
		log.WarningLog().Printf("[MergeHold] list open PRs of %s: %v", repo, err)
		return
	}
	armed := make(map[int]string, len(open))
	for _, pr := range open {
		armed[pr.Number] = pr.AutoMergeMethod
	}
	if held {
		h.disarm(ctx, repo, tracked, armed)
	}
	for number, method := range deferred {
		h.release(ctx, repo, number, method, armed, held)
	}
}

func (h *Hold) disarm(ctx context.Context, repo github.RepoRef, tracked []int, armed map[int]string) {
	for _, number := range tracked {
		method := armed[number]
		if method == "" {
			continue
		}
		// Recorded first: a crash between the two calls must not lose the re-arm.
		h.remember(repo, number, method)
		if err := h.ports.GitHub.DisableAutoMerge(ctx, repo, number); err != nil {
			h.fail(repo, number, "could not be held: it is still set to auto-merge", err)
			continue
		}
		h.succeeded(repo, number)
		log.InfoLog().Printf("[MergeHold] %s#%d auto-merge held", repo, number)
	}
}

// release forgets a recorded PR that is no longer open, and arms it again once
// its repository is no longer held.
func (h *Hold) release(ctx context.Context, repo github.RepoRef, number int, method string, open map[int]string, held bool) {
	current, isOpen := open[number]
	if !isOpen {
		h.forget(repo, number)
		return
	}
	if held {
		return
	}
	if current == "" {
		if err := h.ports.GitHub.EnableAutoMerge(ctx, repo, number, method); err != nil {
			h.fail(repo, number, "could not be set to auto-merge again after the hold; merge it manually", err)
			return
		}
		log.InfoLog().Printf("[MergeHold] %s#%d auto-merge re-armed", repo, number)
	}
	h.succeeded(repo, number)
	h.forget(repo, number)
}

func (h *Hold) fail(repo github.RepoRef, number int, what string, err error) {
	log.WarningLog().Printf("[MergeHold] %s#%d %s: %v", repo, number, what, err)
	key := prKey(repo, number)
	h.mu.Lock()
	seen := h.failureNotified[key]
	h.failureNotified[key] = true
	h.mu.Unlock()
	if !seen {
		h.ports.Notify("Backlog auto-merge hold failed", fmt.Sprintf("%s PR #%d %s (%v).", repo, number, what, err), true)
	}
}

func (h *Hold) succeeded(repo github.RepoRef, number int) {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.failureNotified, prKey(repo, number))
}

// Status is the hold's reason for the settings page, "" when main holds nothing.
func (h *Hold) Status() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	parts := make([]string, 0, len(h.state.Red))
	for _, r := range h.state.Red {
		parts = append(parts, fmt.Sprintf("%s/%s (%s)", r.Repo.Owner, r.Repo.Repo, strings.Join(r.Failing, ", ")))
	}
	if len(parts) == 0 {
		return ""
	}
	slices.Sort(parts)
	return "Held by red main: " + strings.Join(parts, "; ")
}
