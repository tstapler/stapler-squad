package mergehold

import (
	"encoding/json"
	"errors"
	"fmt"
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

// loadState reads the persisted state; a missing file is empty state.
func loadState(path string) (state, error) {
	s := state{}
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		err = nil
	} else if err == nil {
		if err = json.Unmarshal(data, &s); err != nil {
			s = state{}
		}
	}
	if s.Red == nil {
		s.Red = map[string]redRepo{}
	}
	if s.Deferred == nil {
		s.Deferred = map[string]deferredPR{}
	}
	return s, err
}

// setAside keeps an unreadable state file from being overwritten and returns what
// to tell the owner.
func setAside(path string, cause error) string {
	log.ErrorLog().Printf("[MergeHold] load %s: %v", path, cause)
	kept := "It was moved to " + path + ".corrupt."
	if err := os.Rename(path, path+".corrupt"); err != nil {
		log.ErrorLog().Printf("[MergeHold] move %s aside: %v", path, err)
		kept = "It could not be moved aside (" + err.Error() + ")."
	}
	return fmt.Sprintf("%s could not be loaded (%v). %s PRs the hold had disarmed will not be re-armed: check for backlog PRs without auto-merge.", path, cause, kept)
}

// writeSynced writes data and flushes it, so the rename cannot publish an empty file.
func writeSynced(path string, data []byte) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600) // #nosec G304 -- the hold's own state file
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	return errors.Join(err, f.Close())
}

// saveLocked writes the state atomically; h.mu must be held.
func (h *Hold) saveLocked() {
	data, err := json.MarshalIndent(h.state, "", "  ")
	if err == nil {
		tmp := h.path + ".tmp"
		if err = writeSynced(tmp, data); err == nil {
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
	delete(h.failures, disarmKey(repo, number))
	delete(h.failures, releaseKey(repo, number))
	h.saveLocked()
}

// remembered is what the state refers to: its repositories, so one with no
// remaining backlog item is still released, and its deferred PRs by repository.
func (h *Hold) remembered() (map[string]github.RepoRef, map[string]map[int]string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	repos := map[string]github.RepoRef{}
	for r := range maps.Values(h.state.Red) {
		if ref, ok := r.Repo.ref(); ok {
			repos[repoKey(ref)] = ref
		}
	}
	deferred := map[string]map[int]string{}
	for d := range maps.Values(h.state.Deferred) {
		ref, ok := d.Repo.ref()
		if !ok {
			continue
		}
		key := repoKey(ref)
		repos[key] = ref
		if deferred[key] == nil {
			deferred[key] = map[int]string{}
		}
		deferred[key][d.Number] = d.Method
	}
	return repos, deferred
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
