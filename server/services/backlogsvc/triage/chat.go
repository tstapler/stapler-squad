package triage

// chat.go — CreateBacklogItemFromChat: a thin front door onto
// the existing CreateBacklogItem/TriggerTriage handlers for chat-originated
// creation and refinement turns.

import (
	"context"
	"fmt"
	"strings"

	"connectrpc.com/connect"
	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/server/services/backlogsvc/backlogproto"
)

// chatDerivedTitleMaxLen bounds the title synthesized from a chat message's
// first line so long free-text messages don't produce unusably long titles.
const chatDerivedTitleMaxLen = 80

// deriveChatItemTitle synthesizes a BacklogItem title from a chat message's
// first line, truncating to chatDerivedTitleMaxLen. The full message is
// preserved verbatim as the item's Description.
func deriveChatItemTitle(message string) string {
	firstLine := message
	if idx := strings.IndexByte(message, '\n'); idx != -1 {
		firstLine = message[:idx]
	}
	firstLine = strings.TrimSpace(firstLine)
	runes := []rune(firstLine)
	if len(runes) > chatDerivedTitleMaxLen {
		return string(runes[:chatDerivedTitleMaxLen])
	}
	return firstLine
}

// CreateBacklogItemFromChat handles a single turn of natural-language chat.
// When ExistingItemId is empty, this is the first turn of a new
// chat-originated item: it synthesizes a minimal BacklogItem from the
// message and delegates to CreateBacklogItem. When ExistingItemId is set,
// this is a refinement turn: it delegates to TriggerTriage with
// Feedback = message, reusing the existing feedback/iteration mechanism.
// +api: backlog:create-item-from-chat
func (h *TriageHandlers) CreateBacklogItemFromChat(
	ctx context.Context,
	req *connect.Request[sessionv1.CreateBacklogItemFromChatRequest],
) (*connect.Response[sessionv1.CreateBacklogItemFromChatResponse], error) {
	message := strings.TrimSpace(req.Msg.Message)
	if message == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("message is required"))
	}

	if existingItemID := strings.TrimSpace(req.Msg.ExistingItemId); existingItemID != "" {
		if _, err := h.TriggerTriage(ctx, connect.NewRequest(&sessionv1.TriggerTriageRequest{
			ItemId:   existingItemID,
			Feedback: message,
			ChatMode: true,
		})); err != nil {
			return nil, err
		}

		// h.storage is guaranteed non-nil here: TriggerTriage above already
		// returns CodeUnavailable as its first check when storage is nil.
		updated, err := h.storage.GetBacklogItem(ctx, existingItemID)
		if err != nil {
			return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to reload backlog item: %w", err))
		}

		return connect.NewResponse(&sessionv1.CreateBacklogItemFromChatResponse{
			Item:            backlogproto.BacklogItemToProto(updated, h.engine, h.buildCostLookup()),
			TriageTriggered: true,
		}), nil
	}

	createReq := &sessionv1.CreateBacklogItemRequest{
		Title:       deriveChatItemTitle(message),
		Description: message,
		RepoPath:    strings.TrimSpace(req.Msg.RepoPath),
	}
	createResp, err := h.createBacklogItem(ctx, connect.NewRequest(createReq))
	if err != nil && createReq.RepoPath != "" && connect.CodeOf(err) == connect.CodeInvalidArgument {
		// An unresolvable repo path (e.g. a mistyped GitHub URL) must not lose the
		// user's text: keep the item, skip triage, and let the client say so.
		createReq.RepoPath = ""
		createResp, err = h.createBacklogItem(ctx, connect.NewRequest(createReq))
	}
	if err != nil {
		return nil, err
	}

	return connect.NewResponse(&sessionv1.CreateBacklogItemFromChatResponse{
		Item:                    createResp.Msg.Item,
		TriageTriggered:         createResp.Msg.TriageTriggered,
		AlreadyClaimedElsewhere: createResp.Msg.AlreadyClaimedElsewhere,
	}), nil
}
