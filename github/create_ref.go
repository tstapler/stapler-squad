package github

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

// ErrRefWriteDenied means the host's token may read the repository but not
// create branches in it.
var ErrRefWriteDenied = errors.New("github: token is not allowed to create branches in this repository")

// ErrInvalidRef means GitHub rejected the requested branch name.
var ErrInvalidRef = errors.New("github: branch name rejected")

const refMaxBodyBytes = 1 << 20

// CreateBranchFromDefault creates branch at the head of ref's default branch.
// created is false, with a nil error, when the branch already exists; that
// branch is left where it is.
func CreateBranchFromDefault(ctx context.Context, ref RepoRef, branch string) (created bool, err error) {
	ctx = WithGitHubCallSite(ctx, "branch.create")
	repoPath := fmt.Sprintf("repos/%s/%s", url.PathEscape(ref.Owner()), url.PathEscape(ref.Repo()))
	token := getGHTokenForAccount(ctx, AccountRef{Host: ref.Host()})

	sha, err := defaultBranchHead(ctx, ref, repoPath, token)
	if err != nil {
		return false, err
	}

	body, err := json.Marshal(map[string]string{"ref": "refs/heads/" + branch, "sha": sha})
	if err != nil {
		return false, fmt.Errorf("marshal create-ref body: %w", err)
	}
	req, err := newGHRequestForHostWithTokenAndBody(ctx, ref.Host(), http.MethodPost, repoPath+"/git/refs", token, body)
	if err != nil {
		return false, fmt.Errorf("build create-ref request: %w", err)
	}
	resp, err := ghHTTPClient.Do(req)
	if err != nil {
		return false, fmt.Errorf("create branch %s: %w", branch, err)
	}
	defer resp.Body.Close()

	switch {
	case resp.StatusCode == http.StatusCreated:
		return true, nil
	case resp.StatusCode == http.StatusUnprocessableEntity:
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, refMaxBodyBytes))
		if strings.Contains(string(msg), "Reference already exists") {
			return false, nil
		}
		return false, fmt.Errorf("create branch %s: %w (422): %s", branch, ErrInvalidRef, redactedSnippet(msg, 300))
	// GitHub answers 404, not 403, to some tokens without write access. The
	// repository was just read with the same token, so it does exist.
	case resp.StatusCode == http.StatusNotFound,
		resp.StatusCode == http.StatusForbidden && !isGHRateLimited(resp):
		return false, fmt.Errorf("create branch %s: %w", branch, ErrRefWriteDenied)
	default:
		return false, fmt.Errorf("create branch %s: %w", branch, classifyGHResponse(resp, "", false))
	}
}

// defaultBranchHead returns the commit SHA at the head of the default branch.
func defaultBranchHead(ctx context.Context, ref RepoRef, repoPath, token string) (string, error) {
	var repo struct {
		DefaultBranch string `json:"default_branch"`
	}
	if err := getRefJSON(ctx, ref, repoPath, token, &repo); err != nil {
		return "", fmt.Errorf("read default branch of %s: %w", ref, err)
	}
	var head struct {
		Object struct {
			SHA string `json:"sha"`
		} `json:"object"`
	}
	// Branch names may contain "/", which the refs API takes unescaped.
	headPath := repoPath + "/git/ref/heads/" + (&url.URL{Path: repo.DefaultBranch}).EscapedPath()
	if err := getRefJSON(ctx, ref, headPath, token, &head); err != nil {
		return "", fmt.Errorf("read head of %s %s: %w", ref, repo.DefaultBranch, err)
	}
	if head.Object.SHA == "" {
		return "", fmt.Errorf("read head of %s %s: GitHub returned no commit", ref, repo.DefaultBranch)
	}
	return head.Object.SHA, nil
}

func getRefJSON(ctx context.Context, ref RepoRef, path, token string, out any) error {
	req, err := newGHRequestForHostWithToken(ctx, ref.Host(), path, token)
	if err != nil {
		return err
	}
	resp, err := ghHTTPClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	// A token that cannot read the repository gets 404 as often as 401 or 403.
	switch {
	case resp.StatusCode == http.StatusUnauthorized, resp.StatusCode == http.StatusNotFound,
		resp.StatusCode == http.StatusForbidden && !isGHRateLimited(resp):
		return fmt.Errorf("%w (status %d)", ErrRefWriteDenied, resp.StatusCode)
	case resp.StatusCode != http.StatusOK:
		return classifyGHResponse(resp, "", false)
	}
	return json.NewDecoder(io.LimitReader(resp.Body, refMaxBodyBytes)).Decode(out)
}
