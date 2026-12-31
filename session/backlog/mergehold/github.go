package mergehold

import (
	"context"

	"github.com/tstapler/stapler-squad/github"
)

// GitHub is the production Gateway, backed by the gh CLI.
type GitHub struct{}

// MainHealth implements Gateway.
func (GitHub) MainHealth(ctx context.Context, repo github.RepoRef) (github.MainHealth, error) {
	return github.GetMainHealth(ctx, repo)
}

// OpenPRs implements Gateway.
func (GitHub) OpenPRs(ctx context.Context, repo github.RepoRef) ([]github.OpenPR, error) {
	return github.ListOpenPRs(ctx, repo)
}

// EnableAutoMerge implements Gateway.
func (GitHub) EnableAutoMerge(ctx context.Context, repo github.RepoRef, number int, method string) error {
	return github.EnableAutoMerge(ctx, repo, number, method)
}

// DisableAutoMerge implements Gateway.
func (GitHub) DisableAutoMerge(ctx context.Context, repo github.RepoRef, number int) error {
	return github.DisableAutoMerge(ctx, repo, number)
}
