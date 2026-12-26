package mergehold

import (
	"encoding/json"
	"errors"
	"io/fs"
	"maps"
	"os"
	"strconv"
	"strings"

	"github.com/tstapler/stapler-squad/github"
	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/session/domain"
)

// state survives restarts, so a red-main hold stays and disarmed PRs are re-armed.
type state struct {
	Red      map[string]redRepo    `json:"red_main"`
	Deferred map[string]deferredPR `json:"deferred_prs"`
}

type savedRepo struct {
	Owner string `json:"owner"`
	Repo  string `json:"repo"`
	Host  string `json:"host,omitempty"`
}

type redRepo struct {
	Repo    savedRepo `json:"repo"`
	Failing []string  `json:"failing"`
}

type deferredPR struct {
	Repo   savedRepo `json:"repo"`
	Number int       `json:"number"`
	Method string    `json:"method"`
}

// hostOf spells github.com as "": a PR URL and a git remote parse to different
// spellings, and both must be the same repository here.
func hostOf(r github.RepoRef) string {
	if domain.IsGitHubCom(r.Host()) {
		return ""
	}
	return r.Host()
}

func toSaved(r github.RepoRef) savedRepo {
	return savedRepo{Owner: r.Owner(), Repo: r.Repo(), Host: hostOf(r)}
}

func (s savedRepo) ref() (github.RepoRef, bool) {
	r, err := github.NewRepoRefWithHost(s.Owner, s.Repo, s.Host)
	return r, err == nil
}

func repoKey(r github.RepoRef) string {
	return strings.ToLower(hostOf(r) + "/" + r.Owner() + "/" + r.Repo())
}

func prKey(r github.RepoRef, number int) string { return repoKey(r) + "#" + strconv.Itoa(number) }

func loadState(path string) state {
	s := state{}
	data, err := os.ReadFile(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		log.ErrorLog().Printf("[MergeHold] read %s: %v", path, err)
	default:
		if err := json.Unmarshal(data, &s); err != nil {
			log.ErrorLog().Printf("[MergeHold] parse %s: %v", path, err)
		}
	}
	if s.Red == nil {
		s.Red = map[string]redRepo{}
	}
	if s.Deferred == nil {
		s.Deferred = map[string]deferredPR{}
	}
	return s
}

// saveLocked writes the state atomically; h.mu must be held.
func (h *Hold) saveLocked() {
	data, err := json.MarshalIndent(h.state, "", "  ")
	if err == nil {
		tmp := h.path + ".tmp"
		if err = os.WriteFile(tmp, data, 0o600); err == nil {
			err = os.Rename(tmp, h.path)
		}
	}
	if err != nil {
		log.ErrorLog().Printf("[MergeHold] save %s: %v", h.path, err)
	}
}

func (h *Hold) remember(repo github.RepoRef, number int, method string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.state.Deferred[prKey(repo, number)] = deferredPR{Repo: toSaved(repo), Number: number, Method: method}
	h.saveLocked()
}

func (h *Hold) forget(repo github.RepoRef, number int) {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.state.Deferred, prKey(repo, number))
	h.saveLocked()
}

func (h *Hold) deferred(repo github.RepoRef) map[int]string {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := map[int]string{}
	for _, d := range h.state.Deferred {
		if r, ok := d.Repo.ref(); ok && repoKey(r) == repoKey(repo) {
			out[d.Number] = d.Method
		}
	}
	return out
}

// rememberedRepos are the repositories the state still refers to, so a repository
// with no remaining backlog item is still released.
func (h *Hold) rememberedRepos() map[string]github.RepoRef {
	h.mu.Lock()
	defer h.mu.Unlock()
	saved := []savedRepo{}
	for r := range maps.Values(h.state.Red) {
		saved = append(saved, r.Repo)
	}
	for d := range maps.Values(h.state.Deferred) {
		saved = append(saved, d.Repo)
	}
	out := map[string]github.RepoRef{}
	for _, s := range saved {
		if r, ok := s.ref(); ok {
			out[repoKey(r)] = r
		}
	}
	return out
}

func (h *Hold) isRed(key string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	_, ok := h.state.Red[key]
	return ok
}

func (h *Hold) idle() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.state.Red) == 0 && len(h.state.Deferred) == 0
}
