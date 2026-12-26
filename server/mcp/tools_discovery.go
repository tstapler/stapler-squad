package mcp

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	mcpgo "github.com/mark3labs/mcp-go/mcp"
	"github.com/tstapler/stapler-squad/server/mcp/mcpkit"
	"github.com/tstapler/stapler-squad/session"
	"github.com/tstapler/stapler-squad/session/instance"
)

type discoveryHandlers struct {
	store session.InstanceStore
	// publicURL is STAPLER_SQUAD_PUBLIC_URL; empty means results carry no ui_url.
	publicURL string
}

// paginationCursor encodes the last-seen session title for list_sessions pagination.
type paginationCursor struct {
	LastTitle string    `json:"last_title"`
	CreatedAt time.Time `json:"created_at"`
}

func encodeCursor(title string, createdAt time.Time) string {
	c := paginationCursor{LastTitle: title, CreatedAt: createdAt}
	b, _ := json.Marshal(c)
	return base64.StdEncoding.EncodeToString(b)
}

func decodeCursor(s string) (*paginationCursor, error) {
	b, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		return nil, err
	}
	var c paginationCursor
	if err := json.Unmarshal(b, &c); err != nil {
		return nil, err
	}
	return &c, nil
}

func instanceToSummary(inst *instance.Instance, publicURL string) mcpkit.SessionSummary {
	snap := inst.Snapshot()
	ws := inst.Workspace()
	tags := snap.Tags
	if tags == nil {
		tags = []string{}
	}
	lastActivity := snap.UpdatedAt
	if snap.CreatedAt.After(lastActivity) {
		lastActivity = snap.CreatedAt
	}
	return mcpkit.SessionSummary{
		ID:             snap.Title,
		Title:          snap.Title,
		Status:         snap.Status.String(),
		Tags:           tags,
		Branch:         snap.Branch,
		Path:           snap.Path,
		ActiveDir:      ws.ActiveDir,
		ExistingDir:    ws.ExistingDir,
		CreatedAt:      snap.CreatedAt,
		LastActivityAt: lastActivity,
		// The stable ID, not the title: it survives rename and is what the UI matches.
		UIURL: sessionUIURL(publicURL, inst.GetStableID()),
	}
}

func instanceToDetail(inst *instance.Instance, publicURL string) mcpkit.SessionDetail {
	snap := inst.Snapshot()
	return mcpkit.SessionDetail{
		SessionSummary:  instanceToSummary(inst, publicURL),
		Program:         snap.Program,
		SessionType:     string(snap.SessionType),
		WorkingDir:      snap.WorkingDir,
		CreationWarning: snap.CreationWarning,
	}
}

func (d *discoveryHandlers) listSessions(ctx context.Context, req mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error) {
	args := req.GetArguments()
	statusFilter, _ := args["status_filter"].(string)
	limitF, _ := args["limit"].(float64)
	cursorStr, _ := args["cursor"].(string)

	limit := 10
	if limitF > 0 {
		limit = int(limitF)
	}
	if limit > 100 {
		limit = 100
	}

	instances, err := d.store.LoadInstances()
	if err != nil {
		return mcpkit.ErrResult(mcpkit.ErrInternalError, fmt.Sprintf("load sessions: %v", err), ""), nil
	}

	// Apply status filter.
	if statusFilter != "" {
		filtered := instances[:0]
		for _, inst := range instances {
			if strings.EqualFold(inst.Status.String(), statusFilter) {
				filtered = append(filtered, inst)
			}
		}
		instances = filtered
	}

	totalCount := len(instances)

	// Apply cursor (skip sessions up to and including the cursor position).
	if cursorStr != "" {
		cursor, err := decodeCursor(cursorStr)
		if err != nil {
			return mcpkit.ErrResult(mcpkit.ErrInvalidArgument, "invalid cursor", "Use the next_cursor value from a previous list_sessions response."), nil
		}
		start := 0
		for i, inst := range instances {
			if inst.Title == cursor.LastTitle {
				start = i + 1
				break
			}
		}
		instances = instances[start:]
	}

	// Apply limit.
	var nextCursor *string
	if len(instances) > limit {
		last := instances[limit-1]
		c := encodeCursor(last.Title, last.CreatedAt)
		nextCursor = &c
		instances = instances[:limit]
	}

	summaries := make([]mcpkit.SessionSummary, len(instances))
	for i, inst := range instances {
		summaries[i] = instanceToSummary(inst, d.publicURL)
	}

	return mcpkit.OkResult(mcpkit.ListSessionsResult{
		MCPResult:  mcpkit.MCPResult{Success: true},
		Sessions:   summaries,
		TotalCount: totalCount,
		NextCursor: nextCursor,
	}), nil
}

func (d *discoveryHandlers) getSession(ctx context.Context, req mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error) {
	args := req.GetArguments()
	sessionID, ok := args["session_id"].(string)
	if !ok || sessionID == "" {
		return mcpkit.ErrResult(mcpkit.ErrInvalidArgument, "session_id is required", ""), nil
	}

	instances, err := d.store.LoadInstances()
	if err != nil {
		return mcpkit.ErrResult(mcpkit.ErrInternalError, fmt.Sprintf("load sessions: %v", err), ""), nil
	}

	for _, inst := range instances {
		if inst.MatchesID(sessionID) {
			detail := instanceToDetail(inst, d.publicURL)
			return mcpkit.OkResult(mcpkit.GetSessionResult{
				MCPResult:    mcpkit.MCPResult{Success: true},
				Session:      &detail,
				ProofPresent: mcpkit.SessionHasMCPProof(inst.UUID),
			}), nil
		}
	}

	return mcpkit.ErrResult(mcpkit.ErrSessionNotFound, fmt.Sprintf("session %q not found", sessionID),
		"Use list_sessions or search_sessions to find valid session IDs."), nil
}

func (d *discoveryHandlers) searchSessions(ctx context.Context, req mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error) {
	args := req.GetArguments()
	query, ok := args["query"].(string)
	if !ok || query == "" {
		return mcpkit.ErrResult(mcpkit.ErrInvalidArgument, "query is required", ""), nil
	}
	limitF, _ := args["limit"].(float64)
	limit := 10
	if limitF > 0 {
		limit = int(limitF)
	}
	if limit > 50 {
		limit = 50
	}

	// Extract tag_filter as []string.
	var tagFilter []string
	if raw, ok := args["tag_filter"]; ok {
		if arr, ok := raw.([]interface{}); ok {
			for _, v := range arr {
				if s, ok := v.(string); ok {
					tagFilter = append(tagFilter, s)
				}
			}
		}
	}

	instances, err := d.store.LoadInstances()
	if err != nil {
		return mcpkit.ErrResult(mcpkit.ErrInternalError, fmt.Sprintf("load sessions: %v", err), ""), nil
	}

	queryLower := strings.ToLower(query)
	var matched []*instance.Instance
	for _, inst := range instances {
		if matchesSearch(inst, queryLower, tagFilter) {
			matched = append(matched, inst)
		}
	}

	totalCount := len(matched)
	if len(matched) > limit {
		matched = matched[:limit]
	}

	summaries := make([]mcpkit.SessionSummary, len(matched))
	for i, inst := range matched {
		summaries[i] = instanceToSummary(inst, d.publicURL)
	}

	return mcpkit.OkResult(mcpkit.SearchSessionsResult{
		MCPResult:  mcpkit.MCPResult{Success: true},
		Sessions:   summaries,
		TotalCount: totalCount,
	}), nil
}

func matchesSearch(inst *instance.Instance, queryLower string, tagFilter []string) bool {
	snap := inst.Snapshot()

	// Must match all required tags.
	for _, required := range tagFilter {
		found := false
		for _, t := range snap.Tags {
			if strings.EqualFold(t, required) {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}

	// Must match query in at least one field.
	if queryLower == "" {
		return true
	}
	searchable := strings.ToLower(snap.Title + " " + snap.Path + " " + snap.Branch + " " + strings.Join(snap.Tags, " "))
	return strings.Contains(searchable, queryLower)
}
