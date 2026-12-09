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
	restSearchPerPage   = 50
	restDetailLookups   = 20
	graphQLFailureTTL   = 30 * time.Minute
	restDetailCacheSize = 500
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
	m  map[string]restPullDetail
}

func (c *restDetailCache) get(key string) (restPullDetail, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	d, ok := c.m[key]
	return d, ok
}

func (c *restDetailCache) put(key string, d restPullDetail) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.m == nil || len(c.m) >= restDetailCacheSize {
		c.m = make(map[string]restPullDetail)
	}
	c.m[key] = d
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
	q := url.Values{}
	q.Set("q", "is:pr is:open author:"+login)
	q.Set("sort", "updated")
	q.Set("order", "desc")
	q.Set("per_page", fmt.Sprint(restSearchPerPage))
	var search struct {
		Items []restSearchItem `json:"items"`
	}
	if err := c.restGetJSON(host, token, "search/issues?"+q.Encode(), &search); err != nil {
		return nil, fmt.Errorf("REST PR search: %w", err)
	}

	prs := make([]UserPR, 0, len(search.Items))
	for i, it := range search.Items {
		ownerRepo := strings.TrimPrefix(it.RepositoryURL[strings.Index(it.RepositoryURL, "/repos/")+len("/repos/"):], "/")
		owner, repo, _ := strings.Cut(ownerRepo, "/")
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

// graphQLBroken records hosts whose GraphQL endpoint returned a 5xx, so the
// next polls go straight to REST until the TTL lapses.
func (c *UserPRCache) markGraphQLBroken(host string) {
	c.graphQLBrokenUntil.Store(host, time.Now().Add(graphQLFailureTTL))
}

func (c *UserPRCache) graphQLIsBroken(host string) bool {
	v, ok := c.graphQLBrokenUntil.Load(host)
	return ok && time.Now().Before(v.(time.Time))
}
