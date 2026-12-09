package github

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/tstapler/stapler-squad/log"
)

// REST fallback for hosts whose GraphQL endpoint cannot serve the viewer PR
// query (it answers 502 on some GHES gateways). It trades detail for
// availability: no review/check rollup, so DetailsLoaded stays false.

const (
	restSearchPerPage    = 100
	restSearchMaxPages   = 5
	restDetailTTL        = 10 * time.Minute
	graphQLFailuresToPin = 2
	restDetailLookups    = 20
	graphQLFailureTTL    = 30 * time.Minute
	restDetailCacheSize  = 500
)

type restSearchItem struct {
	Number        int    `json:"number"`
	Title         string `json:"title"`
	HTMLURL       string `json:"html_url"`
	State         string `json:"state"`
	Draft         bool   `json:"draft"`
	Body          string `json:"body"`
	UpdatedAt     string `json:"updated_at"`
	RepositoryURL string `json:"repository_url"`
	NodeID        string `json:"node_id"`
	Labels        []struct {
		Name string `json:"name"`
	} `json:"labels"`
}

type restPullDetail struct {
	Head struct {
		Ref string `json:"ref"`
	} `json:"head"`
	Base struct {
		Ref string `json:"ref"`
	} `json:"base"`
	Additions          int   `json:"additions"`
	Deletions          int   `json:"deletions"`
	ChangedFiles       int   `json:"changed_files"`
	Mergeable          *bool `json:"mergeable"`
	RequestedReviewers []struct {
		Login string `json:"login"`
	} `json:"requested_reviewers"`
}

// restDetailCache avoids refetching /pulls/N when a PR has not changed.
type restDetailCache struct {
	mu sync.Mutex
	m  map[string]restDetailEntry
}

type restDetailEntry struct {
	d  restPullDetail
	at time.Time
}

func (c *restDetailCache) get(key string) (restPullDetail, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.m[key]
	if !ok || time.Since(e.at) > restDetailTTL {
		return restPullDetail{}, false
	}
	return e.d, true
}

func (c *restDetailCache) put(key string, d restPullDetail) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if d.Mergeable == nil {
		return // GitHub is still computing mergeability; do not pin "unknown"
	}
	if c.m == nil || len(c.m) >= restDetailCacheSize {
		c.m = make(map[string]restDetailEntry)
	}
	c.m[key] = restDetailEntry{d: d, at: time.Now()}
}

func (c *UserPRCache) restGetJSON(host, token, path string, out any) error {
	req, err := newGHRequestForHostWithToken(c.ctx, host, path, token)
	if err != nil {
		return err
	}
	resp, err := ghHTTPClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if isGHRateLimited(resp) {
		_, _ = io.Copy(io.Discard, resp.Body)
		return errAccountRateLimited
	}
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		_, _ = io.Copy(io.Discard, resp.Body)
		return errAccountUnauthorized
	}
	if resp.StatusCode != http.StatusOK {
		return classifyGHResponse(resp, "", true)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return err
	}
	return json.Unmarshal(b, out)
}

// fetchUserPRsREST lists login's open PRs with the search API, then reads head
// and base refs (needed to link sessions) for the most recently updated ones.
func (c *UserPRCache) fetchUserPRsREST(host, login, token string) ([]UserPR, error) {
	if login == "" {
		return nil, errNoLoginForREST
	}
	var items []restSearchItem
	for page := 1; page <= restSearchMaxPages; page++ {
		q := url.Values{}
		q.Set("q", "is:pr is:open author:"+login)
		q.Set("sort", "updated")
		q.Set("order", "desc")
		q.Set("per_page", fmt.Sprint(restSearchPerPage))
		q.Set("page", fmt.Sprint(page))
		var search struct {
			Items []restSearchItem `json:"items"`
		}
		if err := c.restGetJSON(host, token, "search/issues?"+q.Encode(), &search); err != nil {
			return nil, fmt.Errorf("REST PR search: %w", err)
		}
		items = append(items, search.Items...)
		if len(search.Items) < restSearchPerPage {
			break
		}
		if page == restSearchMaxPages {
			log.Warn("UserPRCache: REST PR list truncated", "host", host, "login", login, "max", len(items))
		}
	}

	prs := make([]UserPR, 0, len(items))
	for i, it := range items {
		_, ownerRepo, found := strings.Cut(it.RepositoryURL, "/repos/")
		owner, repo, _ := strings.Cut(ownerRepo, "/")
		if !found || owner == "" || repo == "" {
			log.Warn("UserPRCache: REST item without usable repository_url, skipping", "host", host, "pr", it.HTMLURL)
			continue
		}
		pr := UserPR{
			Owner: owner, Repo: repo, Number: it.Number, Title: it.Title, URL: it.HTMLURL,
			State: strings.ToLower(it.State), IsDraft: it.Draft, UpdatedAt: parseGitHubTime(it.UpdatedAt),
			Host: host, AccountLogin: login, NodeID: it.NodeID, Body: truncateBody(it.Body),
		}
		for _, l := range it.Labels {
			pr.Labels = append(pr.Labels, l.Name)
		}
		if i < restDetailLookups {
			key := it.HTMLURL + "@" + it.UpdatedAt
			d, ok := c.restDetails.get(key)
			if !ok {
				if err := c.restGetJSON(host, token, fmt.Sprintf("repos/%s/%s/pulls/%d", owner, repo, it.Number), &d); err != nil {
					log.Warn("UserPRCache: REST PR detail failed", "host", host, "pr", it.HTMLURL, "err", err)
				} else {
					c.restDetails.put(key, d)
					ok = true
				}
			}
			if ok {
				pr.HeadRef, pr.BaseRef = d.Head.Ref, d.Base.Ref
				pr.Additions, pr.Deletions, pr.ChangedFiles = d.Additions, d.Deletions, d.ChangedFiles
				pr.HasMergeConflict = invertMergeable(d.Mergeable)
				for _, r := range d.RequestedReviewers {
					pr.RequestedReviewerLogins = append(pr.RequestedReviewerLogins, r.Login)
				}
			}
		}
		prs = append(prs, pr)
	}
	return prs, nil
}

func invertMergeable(m *bool) *bool {
	if m == nil {
		return nil
	}
	conflict := !*m
	return &conflict
}

// markGraphQLFailure counts consecutive 5xx answers per host and pins the host
// to REST for graphQLFailureTTL only once graphQLFailuresToPin have happened in
// a row, so one transient 5xx does not demote the host for half an hour.
func (c *UserPRCache) markGraphQLFailure(host string) {
	n := 1
	if v, ok := c.graphQLFailures.Load(host); ok {
		n = v.(int) + 1
	}
	c.graphQLFailures.Store(host, n)
	if n >= graphQLFailuresToPin {
		c.graphQLBrokenUntil.Store(host, time.Now().Add(graphQLFailureTTL))
		c.graphQLFailures.Delete(host)
	}
}

func (c *UserPRCache) markGraphQLHealthy(host string) { c.graphQLFailures.Delete(host) }

func (c *UserPRCache) graphQLIsBroken(host string) bool {
	v, ok := c.graphQLBrokenUntil.Load(host)
	return ok && time.Now().Before(v.(time.Time))
}
