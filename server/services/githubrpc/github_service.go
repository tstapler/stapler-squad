package githubrpc

import (
	"context"
	"fmt"

	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/github"
	"github.com/tstapler/stapler-squad/server/services/prs"
	"github.com/tstapler/stapler-squad/session"
	"github.com/tstapler/stapler-squad/session/instance"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// GitHubService handles all GitHub PR RPC methods.
//
// These methods shell out to the `gh` CLI and have no dependency on review
// queue, terminal streaming, or search. They only need to look up a session
// by ID and call PR operations on it.
type GitHubService struct {
	storage *session.Storage
	// find replaces the storage lookup in tests.
	find func(id string) (*instance.Instance, error)
}

// NewGitHubService creates a GitHubService backed by the given storage.
func NewGitHubService(storage *session.Storage) *GitHubService {
	return &GitHubService{storage: storage}
}

// findInstance loads all instances from storage and returns the one matching id.
// id may be either the session UUID or the legacy Title; both are accepted.
// Returns CodeNotFound if not found.
func (gs *GitHubService) findInstance(id string) (*instance.Instance, error) {
	if gs.find != nil {
		return gs.find(id)
	}
	instances, err := gs.storage.LoadInstances()
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to load instances: %w", err))
	}
	for _, inst := range instances {
		if inst.MatchesID(id) {
			return inst, nil
		}
	}
	return nil, connect.NewError(connect.CodeNotFound, fmt.Errorf("session not found: %s", id))
}

// GetPRInfo retrieves the latest PR information for a session.
func (gs *GitHubService) GetPRInfo(
	ctx context.Context,
	req *connect.Request[sessionv1.GetPRInfoRequest],
) (*connect.Response[sessionv1.GetPRInfoResponse], error) {
	ctx = github.WithGitHubCallOrigin(ctx, github.OriginInteractive)

	if req.Msg.Id == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("session id is required"))
	}

	instance, err := gs.findInstance(req.Msg.Id)
	if err != nil {
		return nil, err
	}

	if !instance.IsPRSession() {
		return nil, connect.NewError(connect.CodeFailedPrecondition, fmt.Errorf("session '%s' is not a PR session", req.Msg.Id))
	}

	prInfo, err := instance.PRTracker().RefreshPRInfo(ctx)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, prs.ClassifyGitHubRateLimitError(fmt.Errorf("failed to refresh PR info: %w", err)))
	}

	return connect.NewResponse(&sessionv1.GetPRInfoResponse{
		PrInfo: &sessionv1.PRInfo{
			// #nosec G115 -- prInfo.Number is a GitHub PR number (currently under
			// 8 digits across all of GitHub), far below int32 range.
			Number:    int32(prInfo.Number),
			Title:     prInfo.Title,
			Body:      prInfo.Body,
			HeadRef:   prInfo.HeadRef,
			BaseRef:   prInfo.BaseRef,
			State:     prInfo.State,
			Author:    prInfo.Author,
			Labels:    prInfo.Labels,
			HtmlUrl:   prInfo.HTMLURL,
			CreatedAt: timestamppb.New(prInfo.CreatedAt),
			UpdatedAt: timestamppb.New(prInfo.UpdatedAt),
			IsDraft:   prInfo.IsDraft,
			Mergeable: prInfo.Mergeable,
			// #nosec G115 -- gh CLI diff stat for a single PR the user owns;
			// realistic diffs never approach int32 range.
			Additions: int32(prInfo.Additions),
			// #nosec G115 -- see Additions above.
			Deletions: int32(prInfo.Deletions),
			// #nosec G115 -- see Additions above.
			ChangedFiles: int32(prInfo.ChangedFiles),
		},
	}), nil
}

// GetPRComments retrieves all comments on the PR for a session.
func (gs *GitHubService) GetPRComments(
	ctx context.Context,
	req *connect.Request[sessionv1.GetPRCommentsRequest],
) (*connect.Response[sessionv1.GetPRCommentsResponse], error) {
	ctx = github.WithGitHubCallOrigin(ctx, github.OriginInteractive)

	if req.Msg.Id == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("session id is required"))
	}

	instance, err := gs.findInstance(req.Msg.Id)
	if err != nil {
		return nil, err
	}

	target, err := prs.ResolveTargetPR(instance, req.Msg.GetPr())
	if err != nil {
		return nil, err
	}

	comments, err := instance.PRTracker().GetPRComments(ctx, target)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, prs.ClassifyGitHubRateLimitError(fmt.Errorf("failed to get PR comments: %w", err)))
	}

	protoComments := make([]*sessionv1.PRComment, 0, len(comments))
	for _, comment := range comments {
		protoComment := &sessionv1.PRComment{
			// GitHub comment IDs already exceed int32 range in practice
			// (observed values over 5 billion as of 2026-09) -- PRComment.id
			// is int64 in the proto for exactly this reason, so no G115
			// conversion happens here.
			Id:        int64(comment.ID),
			Author:    comment.Author,
			Body:      comment.Body,
			CreatedAt: timestamppb.New(comment.CreatedAt),
			IsReview:  comment.IsReview,
		}
		if comment.Path != "" {
			protoComment.Path = &comment.Path
		}
		if comment.Line != 0 {
			// #nosec G115 -- comment.Line is a 1-based file line number from a
			// PR review comment; bounded by the file's actual line count.
			line := int32(comment.Line)
			protoComment.Line = &line
		}
		protoComments = append(protoComments, protoComment)
	}

	return connect.NewResponse(&sessionv1.GetPRCommentsResponse{
		Comments: protoComments,
	}), nil
}

// PostPRComment posts a new comment to the PR for a session.
func (gs *GitHubService) PostPRComment(
	ctx context.Context,
	req *connect.Request[sessionv1.PostPRCommentRequest],
) (*connect.Response[sessionv1.PostPRCommentResponse], error) {
	ctx = github.WithGitHubCallOrigin(ctx, github.OriginInteractive)

	if req.Msg.Id == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("session id is required"))
	}
	if req.Msg.Body == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("comment body is required"))
	}

	instance, err := gs.findInstance(req.Msg.Id)
	if err != nil {
		return nil, err
	}

	target, err := prs.ResolveTargetPR(instance, req.Msg.GetPr())
	if err != nil {
		return nil, err
	}

	if err := instance.PRTracker().PostComment(ctx, target, req.Msg.Body); err != nil {
		return nil, connect.NewError(connect.CodeInternal, prs.ClassifyGitHubRateLimitError(fmt.Errorf("failed to post comment: %w", err)))
	}

	return connect.NewResponse(&sessionv1.PostPRCommentResponse{
		Success: true,
		Message: fmt.Sprintf("Comment posted successfully to PR for session '%s'", req.Msg.Id),
	}), nil
}

// MergePR merges the PR for a session using the specified merge method.
func (gs *GitHubService) MergePR(
	ctx context.Context,
	req *connect.Request[sessionv1.MergePRRequest],
) (*connect.Response[sessionv1.MergePRResponse], error) {
	ctx = github.WithGitHubCallOrigin(ctx, github.OriginInteractive)

	if req.Msg.Id == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("session id is required"))
	}

	instance, err := gs.findInstance(req.Msg.Id)
	if err != nil {
		return nil, err
	}

	target, err := prs.ResolveTargetPR(instance, req.Msg.GetPr())
	if err != nil {
		return nil, err
	}

	method := resolveMergeMethod(req.Msg)

	if err := instance.PRTracker().MergePR(ctx, target, method); err != nil {
		return nil, connect.NewError(connect.CodeInternal, prs.ClassifyGitHubRateLimitError(fmt.Errorf("failed to merge PR: %w", err)))
	}

	return connect.NewResponse(&sessionv1.MergePRResponse{
		Success: true,
		Message: fmt.Sprintf("PR merged successfully for session '%s' using method '%s'", req.Msg.Id, method),
	}), nil
}

// resolveMergeMethod prefers the typed merge_method, then the deprecated
// legacy method string (passed through unvalidated, as before), then "merge"
// (the pre-multi-PR default; never squash unless explicitly requested).
func resolveMergeMethod(req *sessionv1.MergePRRequest) string {
	switch req.GetMergeMethod() {
	case sessionv1.MergeMethod_MERGE_METHOD_MERGE:
		return "merge"
	case sessionv1.MergeMethod_MERGE_METHOD_SQUASH:
		return "squash"
	case sessionv1.MergeMethod_MERGE_METHOD_REBASE:
		return "rebase"
	}
	if m := req.GetMethod(); m != "" { //nolint:staticcheck // deprecated legacy field, intentionally still honored
		return m
	}
	return "merge"
}

// ClosePR closes the PR without merging for a session.
func (gs *GitHubService) ClosePR(
	ctx context.Context,
	req *connect.Request[sessionv1.ClosePRRequest],
) (*connect.Response[sessionv1.ClosePRResponse], error) {
	ctx = github.WithGitHubCallOrigin(ctx, github.OriginInteractive)

	if req.Msg.Id == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("session id is required"))
	}

	instance, err := gs.findInstance(req.Msg.Id)
	if err != nil {
		return nil, err
	}

	target, err := prs.ResolveTargetPR(instance, req.Msg.GetPr())
	if err != nil {
		return nil, err
	}

	if err := instance.PRTracker().ClosePR(ctx, target); err != nil {
		return nil, connect.NewError(connect.CodeInternal, prs.ClassifyGitHubRateLimitError(fmt.Errorf("failed to close PR: %w", err)))
	}

	return connect.NewResponse(&sessionv1.ClosePRResponse{
		Success: true,
		Message: fmt.Sprintf("PR closed successfully for session '%s'", req.Msg.Id),
	}), nil
}
