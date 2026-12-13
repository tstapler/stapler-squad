package scenario

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/tstapler/stapler-squad/tests/demo/scenario/fixtures"
)

// Client calls a Connect JSON unary RPC.
type Client interface {
	Call(ctx context.Context, service, method string, req, resp any) error
	// Hook posts a Claude Code permission request on behalf of a session. A
	// request that waits for a human is abandoned and is not an error.
	Hook(ctx context.Context, session string, payload any) error
}

// HTTPClient is a Client over the server's /api Connect JSON endpoint.
type HTTPClient struct {
	BaseURL string
	HTTP    *http.Client
}

// hookPatience is how long Hook waits; an auto-decided request answers at once.
const hookPatience = 2 * time.Second

func (h HTTPClient) post(ctx context.Context, path string, header map[string]string, req any) ([]byte, int, error) {
	body, err := json.Marshal(req)
	if err != nil {
		return nil, 0, err
	}
	hr, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(h.BaseURL, "/")+path, bytes.NewReader(body))
	if err != nil {
		return nil, 0, err
	}
	hr.Header.Set("Content-Type", "application/json")
	for k, v := range header {
		hr.Header.Set(k, v)
	}
	hc := h.HTTP
	if hc == nil {
		hc = &http.Client{Timeout: 30 * time.Second}
	}
	res, err := hc.Do(hr)
	if err != nil {
		return nil, 0, err
	}
	defer res.Body.Close()
	data, err := io.ReadAll(res.Body)
	return data, res.StatusCode, err
}

// Call posts req as JSON to /api/session.v1.<service>/<method>.
func (h HTTPClient) Call(ctx context.Context, service, method string, req, resp any) error {
	data, status, err := h.post(ctx, fmt.Sprintf("/api/session.v1.%s/%s", service, method), nil, req)
	if err != nil {
		return fmt.Errorf("%s/%s: %w", service, method, err)
	}
	if status != http.StatusOK {
		return fmt.Errorf("%s/%s: status %d: %s", service, method, status, data)
	}
	if resp == nil {
		return nil
	}
	return json.Unmarshal(data, resp)
}

// Hook posts to the server's permission-request endpoint.
func (h HTTPClient) Hook(ctx context.Context, session string, payload any) error {
	ctx, cancel := context.WithTimeout(ctx, hookPatience)
	defer cancel()
	data, status, err := h.post(ctx, "/api/hooks/permission-request", map[string]string{"X-CS-Session-ID": session}, payload)
	if errors.Is(err, context.DeadlineExceeded) {
		return nil // escalated to a human; the server drops it when we disconnect
	}
	if err != nil {
		return fmt.Errorf("hook for %s: %w", session, err)
	}
	if status != http.StatusOK {
		return fmt.Errorf("hook for %s: status %d: %s", session, status, data)
	}
	return nil
}

// SeedRPC runs the post-boot stage: flags, approval rules, ~/.claude files,
// backlog items, sessions, hook traffic and notifications, then the marker the
// recorder requires. Route fixtures are the recorder's job.
func (c *Composite) SeedRPC(ctx context.Context, cl Client, ref time.Time) error {
	b, err := c.Bundle(ref)
	if err != nil {
		return err
	}
	// Every refusal happens here, before the first call that changes the server.
	home, err := c.scratchServerHome(ctx, cl)
	if err != nil {
		return fmt.Errorf("check server home: %w", err)
	}
	claudeDir := filepath.Join(home, ".claude")
	if len(b.HomeFiles) > 0 {
		if _, err := os.Stat(filepath.Join(claudeDir, "history.jsonl")); err == nil {
			return fmt.Errorf("refusing to seed %s: it already has a history.jsonl", claudeDir)
		}
	}
	for _, f := range b.Flags {
		req := map[string]any{"name": f.Name, "enabled": f.Enabled}
		if err := cl.Call(ctx, "SessionService", "UpdateFeatureFlag", req, nil); err != nil {
			return err
		}
	}
	for _, r := range b.ApprovalRules {
		req := map[string]any{"rule": map[string]any{
			"id": r.ID, "name": r.Name, "toolName": r.ToolName, "commandPattern": r.CommandPattern,
			"decision": r.Decision, "riskLevel": r.RiskLevel, "reason": r.Reason, "priority": r.Priority, "enabled": true, "source": "user",
		}}
		if err := cl.Call(ctx, "SessionService", "UpsertApprovalRule", req, nil); err != nil {
			return err
		}
	}
	steps := []func() error{
		func() error { return seedHome(claudeDir, b.HomeFiles) },
		func() error { return seedHomeRepos(home, b.HomeRepos) },
		func() error { return seedAliases(ctx, cl, b.Programs, b.Aliases) },
		func() error { return c.seedBacklog(ctx, cl, b.Backlog) },
		func() error { return c.seedAutomation(ctx, cl, b, home) },
		func() error { return c.seedTerminals(ctx, cl, b.Terminals) },
		// Hooks and notifications name sessions, so they follow them.
		func() error { return seedHooks(ctx, cl, b.HookRequests) },
		func() error { return seedNotifications(ctx, cl, b.Notifications) },
		func() error { return markDemoServer(home) },
	}
	for _, step := range steps {
		if err := step(); err != nil {
			return err
		}
	}
	return nil
}

// DemoMarker is the directory below the server's HOME that says this seeder filled
// it. tests/e2e/website-demos/guard.ts reads it back before the recorder changes anything.
const DemoMarker = ".ssq-website-demo-server"

// completion is the part of ListPathCompletions the seeder reads.
type completion struct {
	BaseDir    string `json:"baseDir"`
	PathExists bool   `json:"pathExists"`
}

func completePath(ctx context.Context, cl Client, prefix string) (completion, error) {
	var out completion
	err := cl.Call(ctx, "SessionService", "ListPathCompletions", map[string]any{"pathPrefix": prefix, "maxResults": 1}, &out)
	return out, err
}

// scratchServerHome returns the server's HOME using only read-only calls. It refuses
// the seeding user's own home or ~/.claude, and a server on another host.
func (c *Composite) scratchServerHome(ctx context.Context, cl Client) (string, error) {
	if c.deps.OwnHome == "" {
		return "", fmt.Errorf("seeding a server needs Deps.OwnHome to protect it")
	}
	got, err := completePath(ctx, cl, "~")
	if err != nil {
		return "", err
	}
	home := got.BaseDir
	if !filepath.IsAbs(home) {
		return "", fmt.Errorf("unexpected server home %q", home)
	}
	if sameDir(home, c.deps.OwnHome) || sameDir(filepath.Join(home, ".claude"), filepath.Join(c.deps.OwnHome, ".claude")) {
		return "", fmt.Errorf("refusing to seed %s: it is your own home or ~/.claude; start the server with a scratch HOME", home)
	}
	// A randomly named directory this process creates and the server can see proves a shared filesystem.
	probe, err := os.MkdirTemp(home, ".ssq-seed-probe-*")
	if err != nil {
		return "", fmt.Errorf("the server must run on this host: %w", err)
	}
	defer func() { _ = os.Remove(probe) }()
	seen, err := completePath(ctx, cl, probe)
	if err != nil {
		return "", err
	}
	if !seen.PathExists {
		return "", fmt.Errorf("the server must run on this host: it does not see %s", probe)
	}
	return home, nil
}

func markDemoServer(home string) error {
	if err := os.Mkdir(filepath.Join(home, DemoMarker), 0o700); err != nil && !errors.Is(err, os.ErrExist) {
		return fmt.Errorf("mark demo server: %w", err)
	}
	return nil
}

// seedHomeRepos builds fixture repos below the server's HOME.
func seedHomeRepos(home string, repos []HomeRepo) error {
	for _, r := range repos {
		if err := initFixtureRepo(filepath.Join(home, filepath.FromSlash(r.Dir)), r.Repo); err != nil {
			return fmt.Errorf("home repo %s: %w", r.Dir, err)
		}
	}
	return nil
}

// seedAliases saves the custom programs, then the aliases that may name them.
func seedAliases(ctx context.Context, cl Client, programs []Program, aliases []Alias) error {
	for _, p := range programs {
		req := map[string]any{"program": map[string]any{"id": p.ID, "label": p.Label, "command": p.Command, "description": p.Description}}
		if err := cl.Call(ctx, "SessionService", "UpsertProgramConfig", req, nil); err != nil {
			return err
		}
	}
	for _, a := range aliases {
		req := map[string]any{"alias": map[string]any{
			"name": a.Name, "group": a.Group, "description": a.Description, "path": a.Path, "program": a.Program, "tags": a.Tags,
		}}
		if err := cl.Call(ctx, "SessionService", "UpsertAlias", req, nil); err != nil {
			return err
		}
	}
	return nil
}

// seedHome writes files into the scratch server's ~/.claude.
func seedHome(claudeDir string, files []HomeFile) error {
	for _, f := range files {
		full := filepath.Join(claudeDir, filepath.FromSlash(f.Path))
		if err := fixtures.WriteFiles(claudeDir, []fixtures.File{{Path: filepath.FromSlash(f.Path), Content: f.Body}}); err != nil {
			return fmt.Errorf("seed ~/.claude: %w", err)
		}
		if err := os.Chtimes(full, f.ModTime, f.ModTime); err != nil {
			return fmt.Errorf("seed ~/.claude: %w", err)
		}
	}
	return nil
}

func sameDir(a, b string) bool {
	ia, errA := os.Stat(a)
	ib, errB := os.Stat(b)
	if errA == nil && errB == nil {
		return os.SameFile(ia, ib)
	}
	return filepath.Clean(a) == filepath.Clean(b)
}

// BacklogHistory is the server id of a seeded item and the span its status
// history should cover.
type BacklogHistory struct {
	ID                   string
	CreatedAt, UpdatedAt time.Time
}

func (c *Composite) seedBacklog(ctx context.Context, cl Client, items []BacklogItem) error {
	repo := "/demo/shop/checkout-service"
	ids := map[string]string{}
	var history []BacklogHistory
	for _, it := range items {
		// skipTriage: auto-triage would launch an agent and move the item under the seeder.
		req := map[string]any{"title": it.Title, "description": it.Description, "priority": it.Priority, "repoPath": repo, "skipTriage": true}
		path := backlogPath(it.Status)
		if len(path) > 0 {
			req["skipPlanning"] = true // in_progress needs an approved plan or skip_planning
			req["acceptanceCriteria"] = []map[string]any{{"index": 0, "text": "Behaviour matches the description", "status": "pending"}}
		}
		var out struct {
			Item struct {
				ID string `json:"id"`
			} `json:"item"`
		}
		if err := cl.Call(ctx, "BacklogService", "CreateBacklogItem", req, &out); err != nil {
			return err
		}
		ids[it.ID] = out.Item.ID
		history = append(history, BacklogHistory{ID: out.Item.ID, CreatedAt: it.CreatedAt, UpdatedAt: it.UpdatedAt})
		// The blocker must exist before the item leaves "idea", or it is dispatched first.
		if it.BlockedBy != "" {
			dep := map[string]any{"blockerItemId": ids[it.BlockedBy], "blockedItemId": out.Item.ID}
			if err := cl.Call(ctx, "BacklogService", "AddBacklogItemDependency", dep, nil); err != nil {
				return err
			}
		}
		for _, step := range path {
			tr := map[string]any{"itemId": out.Item.ID, "targetStatus": step}
			if step == "pr_pending" || step == "done" {
				tr["overrideReason"] = "demo seed" // no review session exists to record a PASS verdict
			}
			if err := cl.Call(ctx, "BacklogService", "TransitionBacklogItemStatus", tr, nil); err != nil {
				return fmt.Errorf("move %q to %s: %w", it.Title, step, err)
			}
		}
	}
	if len(history) == 0 || c.deps.Backdate == nil {
		return nil
	}
	return c.deps.Backdate(ctx, history)
}

func (c *Composite) seedAutomation(ctx context.Context, cl Client, b Bundle, home string) error {
	for _, r := range b.TaggingRules {
		req := map[string]any{"rule": map[string]any{
			"id": r.ID, "name": r.Name, "pathPattern": r.PathPattern, "outputTag": r.OutputTag,
			"priority": r.Priority, "enabled": true, "source": "user",
		}}
		if err := cl.Call(ctx, "SessionService", "UpsertTaggingRule", req, nil); err != nil {
			return err
		}
	}
	if len(b.Workflows) == 0 {
		return nil
	}
	// Running a workflow fails unless its directory exists.
	dir, err := ensureFixtureRepo(c.deps.WorkDir, repoCheckout)
	if err != nil {
		return fmt.Errorf("workflow directory: %w", err)
	}
	for _, w := range b.Workflows {
		target := dir
		if w.HomeDir != "" {
			if len(b.HomeRepos) == 0 {
				return fmt.Errorf("workflow %s: HomeDir needs a HomeRepo", w.Slug)
			}
			target = filepath.Join(home, filepath.FromSlash(w.HomeDir))
		}
		req := map[string]any{"slug": w.Slug, "name": w.Name, "description": w.Description, "command": w.Command,
			"inputTemplate": w.InputTemplate, "agentType": w.Program,
			"targetDirectory": target, "cronExpression": w.Cron, "cronEnabled": w.Cron != ""}
		if w.KeepSessions > 0 {
			req["keepSessions"] = w.KeepSessions
		}
		if err := cl.Call(ctx, "SessionService", "CreateWorkflow", req, nil); err != nil {
			return err
		}
	}
	return nil
}

func seedHooks(ctx context.Context, cl Client, hooks []HookRequest) error {
	for _, h := range hooks {
		cwd := "/demo/shop/" + h.Session
		input := map[string]any{"command": h.Command}
		if h.Command == "" {
			input = map[string]any{"file_path": cwd + "/README.md"}
		}
		payload := map[string]any{
			"session_id": "demo-" + h.ID, "cwd": cwd, "hook_event_name": "PermissionRequest",
			"tool_name": h.Tool, "tool_input": input,
		}
		if err := cl.Hook(ctx, h.Session, payload); err != nil {
			return err
		}
	}
	return nil
}

func seedNotifications(ctx context.Context, cl Client, ns []Notification) error {
	for _, n := range ns {
		req := map[string]any{"sessionId": n.Session, "notificationType": n.Type, "title": n.Title, "message": n.Message}
		if err := cl.Call(ctx, "SessionService", "SendNotification", req, nil); err != nil {
			return err
		}
	}
	return nil
}

// backlogPath lists the statuses to walk from "idea", where every item is created, to target;
// the workflow graph has no shortcuts. "pr_pending > done" is what the flow page counts as merged.
func backlogPath(target string) []string {
	if target == "" || target == "idea" {
		return nil
	}
	chain := []string{"ready", "in_progress", "review", "pr_pending", "done"}
	for i, s := range chain {
		if s == target {
			return chain[:i+1]
		}
	}
	return []string{target}
}

// worktreePatience bounds the wait for a new session's worktree to appear.
const worktreePatience = 60 * time.Second

func (c *Composite) seedTerminals(ctx context.Context, cl Client, ts []Terminal) error {
	if len(ts) == 0 {
		return nil
	}
	if c.deps.WorkDir == "" {
		return fmt.Errorf("terminal scenarios need Deps.WorkDir")
	}
	for _, t := range ts {
		if err := c.seedTerminal(ctx, cl, t); err != nil {
			return fmt.Errorf("terminal %s: %w", t.Title, err)
		}
	}
	return nil
}

type sessionReply struct {
	Session struct {
		ID          string `json:"id"`
		WorktreeDir string `json:"worktreeDir"`
	} `json:"session"`
}

func (c *Composite) seedTerminal(ctx context.Context, cl Client, t Terminal) error {
	repoDir, err := ensureFixtureRepo(c.deps.WorkDir, t.Repo)
	if err != nil {
		return err
	}
	script, err := writeTranscript(filepath.Join(c.deps.WorkDir, "terminals"), t)
	if err != nil {
		return err
	}
	req := map[string]any{"title": t.Title, "path": repoDir, "sessionType": "SESSION_TYPE_DIRECTORY", "program": script, "category": t.Category}
	if t.Worktree {
		req["sessionType"], req["branch"] = "SESSION_TYPE_NEW_WORKTREE", t.Branch
	}
	var created sessionReply
	if err := cl.Call(ctx, "SessionService", "CreateSession", req, &created); err != nil {
		return err
	}
	dir := repoDir
	if t.Worktree {
		if dir, err = worktreeOf(ctx, cl, created); err != nil {
			return err
		}
	}
	if err := fixtures.WriteFiles(dir, t.Edits); err != nil {
		return err
	}
	if len(t.Edits) > 0 {
		// Session rows show cached diff stats, which only a diff read fills this early.
		if err := cl.Call(ctx, "SessionService", "GetSessionDiff", map[string]any{"id": created.Session.ID}, nil); err != nil {
			return err
		}
	}
	if len(t.Tags) == 0 {
		return nil
	}
	update := map[string]any{"id": created.Session.ID, "tags": t.Tags}
	return cl.Call(ctx, "SessionService", "UpdateSession", update, nil)
}

func worktreeOf(ctx context.Context, cl Client, s sessionReply) (string, error) {
	deadline := time.Now().Add(worktreePatience)
	for {
		if dir := s.Session.WorktreeDir; dir != "" {
			if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
				return dir, nil
			}
		}
		if time.Now().After(deadline) {
			return "", fmt.Errorf("no worktree after %s", worktreePatience)
		}
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(500 * time.Millisecond):
		}
		if err := cl.Call(ctx, "SessionService", "GetSession", map[string]any{"id": s.Session.ID}, &s); err != nil {
			return "", err
		}
	}
}
