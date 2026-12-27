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
	// maxReleaseAttempts stops retrying a PR that can never be re-armed.
	maxReleaseAttempts = 10
	// healthFailureLimit is how many failed default-branch checks in a row are
	// reported, since a red main then goes unnoticed.
	healthFailureLimit = 5
)

// TrackedPR is one pull request the backlog pipeline owns.
type TrackedPR struct {
	Repo   github.RepoRef
	Number int
	// Active is false once its item is finished or abandoned: it is still
	// disarmed while held, but never re-armed.
	Active bool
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

	pollEvery, sweepEvery time.Duration

	mu    sync.Mutex
	state state
	// failures counts consecutive failures per operation and target, so a
	// repeating one notifies once.
	failures map[string]int
	// lostState is sent by the first sweep, once the server can deliver it.
	lostState string
}

// New loads the persisted hold state from path (a missing file is empty state).
func New(path string, ports Ports) *Hold {
	s, err := loadState(path)
	h := &Hold{ports: ports, path: path, pollEvery: pollEvery, sweepEvery: sweepEvery, state: s, failures: map[string]int{}}
	if err != nil {
		h.lostState = setAside(path, err)
	}
	return h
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
	ticker := time.NewTicker(h.pollEvery)
	defer ticker.Stop()
	var last time.Time
	lastSwitch := h.ports.Switch()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			on := h.ports.Switch()
			if on == lastSwitch && now.Sub(last) < h.sweepEvery {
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
	if h.lostState != "" {
		h.ports.Notify("Backlog auto-merge hold state was lost", h.lostState, true)
		h.lostState = ""
	}
	watch := h.ports.WatchMain()
	on := h.ports.Switch()
	// Nothing to watch, hold or release: skip the queries entirely.
	if !watch && !on && h.idle() {
		return
	}
	// Read before Targets: a PR deferred while it is listed waits for the next sweep.
	repos, deferred := h.remembered()
	targets, err := h.ports.Targets(ctx)
	if err != nil {
		log.WarningLog().Printf("[MergeHold] list targets: %v", err)
		return
	}
	for _, r := range targets.Repos {
		repos[repoKey(r)] = r
	}
	tracked := map[string][]TrackedPR{}
	for _, pr := range targets.PRs {
		key := repoKey(pr.Repo)
		repos[key] = pr.Repo
		tracked[key] = append(tracked[key], pr)
	}
	watched := map[string]bool{}
	for _, r := range targets.Repos {
		watched[repoKey(r)] = true
	}
	for key, repo := range repos {
		if (watch && watched[key]) || h.isRed(key) {
			h.checkMain(ctx, repo)
		}
		h.syncPRs(ctx, repo, tracked[key], deferred[key])
	}
}

func (h *Hold) checkMain(ctx context.Context, repo github.RepoRef) {
	health, err := h.ports.GitHub.MainHealth(ctx, repo)
	key := repoKey(repo)
	if err != nil {
		log.WarningLog().Printf("[MergeHold] check %s: %v", repo, err)
		if h.count("health/"+key) == healthFailureLimit {
			h.ports.Notify("Backlog cannot check main",
				fmt.Sprintf("%s: the default branch check failed %d times in a row (%v). A red main will not hold auto-merge until it succeeds.", repo, healthFailureLimit, err), true)
		}
		return
	}
	h.succeeded("health/" + key)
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
			fmt.Sprintf("%s %s: required check(s) %s failed. Backlog PRs will not auto-merge until they pass again; "+
				"turning the owner switch off does not clear this. An agent's own `gh pr merge` is not blocked: "+
				"auto-merge it arms is only disarmed at the next sweep, and an immediate merge goes through.",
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

func (h *Hold) syncPRs(ctx context.Context, repo github.RepoRef, tracked []TrackedPR, deferred map[int]string) {
	held := h.Held(repo)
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
		h.disarmAll(ctx, repo, tracked, armed)
	}
	active := map[int]bool{}
	for _, pr := range tracked {
		active[pr.Number] = active[pr.Number] || pr.Active
	}
	for number, method := range deferred {
		current, isOpen := armed[number]
		// A PR missing from the listing is unknown (its item's PRs may have
		// failed to load), so it is neither forgotten nor re-armed.
		stillActive, known := active[number]
		switch {
		case !isOpen:
			h.forget(repo, number)
		case known && !stillActive:
			// Still armed under a hold: forgetting it would reset the failure count and notify again.
			if current == "" || !held {
				h.forget(repo, number)
			}
		case known && !held:
			h.release(ctx, repo, number, method, current)
		}
	}
}

func (h *Hold) disarmAll(ctx context.Context, repo github.RepoRef, tracked []TrackedPR, armed map[int]string) {
	for _, pr := range tracked {
		if method := armed[pr.Number]; method != "" {
			h.disarm(ctx, repo, pr.Number, method)
		}
	}
}

// Disarm takes back an auto-merge that was armed as the hold came on, and records
// the PR so release arms it again.
func (h *Hold) Disarm(ctx context.Context, repo github.RepoRef, number int) {
	h.disarm(ctx, repo, number, "SQUASH")
}

func (h *Hold) disarm(ctx context.Context, repo github.RepoRef, number int, method string) {
	// Recorded first: a crash between the two calls must not lose the re-arm.
	h.remember(repo, number, method)
	key := disarmKey(repo, number)
	if err := h.ports.GitHub.DisableAutoMerge(ctx, repo, number); err != nil {
		h.fail(key, repo, number, "could not be held: it is still set to auto-merge", err)
		return
	}
	h.succeeded(key)
	log.InfoLog().Printf("[MergeHold] %s#%d auto-merge held", repo, number)
}

// release arms a recorded PR again, unless someone else already has.
func (h *Hold) release(ctx context.Context, repo github.RepoRef, number int, method, current string) {
	// Asked again: the switch may have come on since this sweep began.
	if h.Held(repo) {
		return
	}
	if current == "" {
		if err := h.ports.GitHub.EnableAutoMerge(ctx, repo, number, method); err != nil {
			if h.fail(releaseKey(repo, number), repo, number, "could not be set to auto-merge again after the hold; merge it manually", err) >= maxReleaseAttempts {
				h.forget(repo, number)
			}
			return
		}
		log.InfoLog().Printf("[MergeHold] %s#%d auto-merge re-armed", repo, number)
	}
	h.forget(repo, number)
}

func disarmKey(repo github.RepoRef, number int) string  { return "disarm/" + prKey(repo, number) }
func releaseKey(repo github.RepoRef, number int) string { return "release/" + prKey(repo, number) }

// fail records a PR failure and returns how many in a row that operation has had.
func (h *Hold) fail(key string, repo github.RepoRef, number int, what string, err error) int {
	log.WarningLog().Printf("[MergeHold] %s#%d %s: %v", repo, number, what, err)
	count := h.count(key)
	if count == 1 {
		h.ports.Notify("Backlog auto-merge hold failed", fmt.Sprintf("%s PR #%d %s (%v).", repo, number, what, err), true)
	}
	return count
}

func (h *Hold) count(key string) int {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.failures[key]++
	return h.failures[key]
}

func (h *Hold) succeeded(key string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.failures, key)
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
