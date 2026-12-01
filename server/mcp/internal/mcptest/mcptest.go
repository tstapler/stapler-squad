// Package mcptest holds fixtures and fakes shared by the server/mcp test packages. Only _test.go
// files may import it (TestServerMCP_should_ImportMCPTestOnlyFromTests).
package mcptest

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"testing"
	"time"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/google/uuid"
	mcpgo "github.com/mark3labs/mcp-go/mcp"
	"github.com/stretchr/testify/require"
	"github.com/tstapler/stapler-squad/executor/safeexec"
	githubpkg "github.com/tstapler/stapler-squad/github"
	"github.com/tstapler/stapler-squad/session"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/backlogdto"
	"github.com/tstapler/stapler-squad/session/git"
	"github.com/tstapler/stapler-squad/session/instance"
)

// httpGitHub is the real github-package client, for tests that point
// githubpkg.GhBaseURL at an httptest server.
type HTTPGitHub struct{}

func (HTTPGitHub) GetIssue(ctx context.Context, a githubpkg.AccountRef, r githubpkg.RepoRef, n int) (*githubpkg.IssueResult, error) {
	return githubpkg.GetIssue(ctx, a, r, n)
}

func (HTTPGitHub) GetPR(ctx context.Context, a githubpkg.AccountRef, r githubpkg.RepoRef, n int) (*githubpkg.PRResult, error) {
	return githubpkg.GetPR(ctx, a, r, n)
}

func (HTTPGitHub) GetPRByNumber(ctx context.Context, r githubpkg.RepoRef, n int) (*githubpkg.PRInfo, error) {
	return githubpkg.GetPRByNumber(ctx, r, n)
}

func (HTTPGitHub) GetCommit(ctx context.Context, a githubpkg.AccountRef, r githubpkg.RepoRef, sha string) (*githubpkg.CommitResult, error) {
	return githubpkg.GetCommit(ctx, a, r, sha)
}

func (HTTPGitHub) GetCurrentUserLogin(ctx context.Context, host string) (string, error) {
	return githubpkg.GetCurrentUserLogin(ctx, host)
}

// fakeGitHub answers from fields and records each call as "Method:arg".
type FakeGitHub struct {
	mu    sync.Mutex
	Calls []string

	Issue  *githubpkg.IssueResult
	PR     *githubpkg.PRResult
	Info   *githubpkg.PRInfo
	Commit *githubpkg.CommitResult
	Login  string
	Err    error
}

func (f *FakeGitHub) Record(call string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Calls = append(f.Calls, call)
}

func (f *FakeGitHub) Recorded() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.Calls...)
}

func (f *FakeGitHub) GetIssue(_ context.Context, a githubpkg.AccountRef, _ githubpkg.RepoRef, n int) (*githubpkg.IssueResult, error) {
	f.Record("GetIssue:" + a.Host + ":" + strconv.Itoa(n))
	return f.Issue, f.Err
}

func (f *FakeGitHub) GetPR(_ context.Context, _ githubpkg.AccountRef, _ githubpkg.RepoRef, n int) (*githubpkg.PRResult, error) {
	f.Record("GetPR:" + strconv.Itoa(n))
	return f.PR, f.Err
}

func (f *FakeGitHub) GetPRByNumber(_ context.Context, _ githubpkg.RepoRef, n int) (*githubpkg.PRInfo, error) {
	f.Record("GetPRByNumber:" + strconv.Itoa(n))
	return f.Info, f.Err
}

func (f *FakeGitHub) GetCommit(_ context.Context, _ githubpkg.AccountRef, _ githubpkg.RepoRef, sha string) (*githubpkg.CommitResult, error) {
	f.Record("GetCommit:" + sha)
	return f.Commit, f.Err
}

func (f *FakeGitHub) GetCurrentUserLogin(_ context.Context, host string) (string, error) {
	f.Record("GetCurrentUserLogin:" + host)
	return f.Login, f.Err
}

// stubStore implements session.InstanceStore for tests.
type StubStore struct {
	Instances []*instance.Instance
	SaveErr   error
	LoadErr   error
}

func (s *StubStore) LoadInstances() ([]*instance.Instance, error) {
	return s.Instances, s.LoadErr
}

func (s *StubStore) SaveInstances(insts []*instance.Instance) error {
	s.Instances = insts
	return s.SaveErr
}

func (s *StubStore) AddInstance(inst *instance.Instance) error {
	s.Instances = append(s.Instances, inst)
	return s.SaveErr
}

func (s *StubStore) DeleteInstance(title string) error {
	for i, inst := range s.Instances {
		if inst.Title == title {
			s.Instances = append(s.Instances[:i], s.Instances[i+1:]...)
			return nil
		}
	}
	return nil
}

func (s *StubStore) UpdateInstanceLastUserResponse(title string, t time.Time) error {
	return nil
}

func (s *StubStore) UpdateInstanceMetadata(currentTitle string, newTitle, category, note, workingDir *string) error {
	return nil
}

func (s *StubStore) ListInstanceData() ([]domain.InstanceData, error) {
	if s.LoadErr != nil {
		return nil, s.LoadErr
	}
	data := make([]domain.InstanceData, 0, len(s.Instances))
	for _, inst := range s.Instances {
		data = append(data, inst.ToInstanceData())
	}
	return data, nil
}

// FindInstanceDataByID mirrors Storage.FindInstanceDataByID's stable-ID-or-title
// matching, scanning s.instances in place of an indexed query.
func (s *StubStore) FindInstanceDataByID(id string) (*domain.InstanceData, error) {
	if s.LoadErr != nil {
		return nil, s.LoadErr
	}
	for _, inst := range s.Instances {
		data := inst.ToInstanceData()
		if data.MatchesID(id) {
			return &data, nil
		}
	}
	return nil, domain.ErrInstanceDataNotFound
}

// makeToolReq constructs a CallToolRequest with the given args.
func MakeToolReq(args map[string]interface{}) mcpgo.CallToolRequest {
	return mcpgo.CallToolRequest{
		Params: mcpgo.CallToolParams{
			Arguments: args,
		},
	}
}

// parseResult extracts and unmarshals the JSON text from a CallToolResult into
// a generic map. Use this when the precise result type is not known statically.
func ParseResult(t *testing.T, res *mcpgo.CallToolResult) map[string]interface{} {
	t.Helper()
	if res == nil {
		t.Fatal("parseResult: result is nil")
	}
	if len(res.Content) == 0 {
		t.Fatal("parseResult: result has no content")
	}
	tc, ok := res.Content[0].(mcpgo.TextContent)
	if !ok {
		t.Fatalf("parseResult: content[0] is not TextContent, got %T", res.Content[0])
	}
	var m map[string]interface{}
	if err := json.Unmarshal([]byte(tc.Text), &m); err != nil {
		t.Fatalf("parseResult: unmarshal JSON: %v\nJSON: %s", err, tc.Text)
	}
	return m
}

// requireToolTextResult asserts res is a plain-text success result (the shape
// every mutating backlog handler returns via mcpgo.NewToolResultText on
// success — errResult's JSON-shaped errors, parsed by parseResult, are the
// only other content[0] shape these handlers produce) and returns its text.
func RequireToolTextResult(t *testing.T, res *mcpgo.CallToolResult) string {
	t.Helper()
	if res == nil {
		t.Fatal("requireToolTextResult: result is nil")
	}
	if len(res.Content) == 0 {
		t.Fatal("requireToolTextResult: result has no content")
	}
	tc, ok := res.Content[0].(mcpgo.TextContent)
	if !ok {
		t.Fatalf("requireToolTextResult: content[0] is not TextContent, got %T", res.Content[0])
	}
	var m map[string]interface{}
	if err := json.Unmarshal([]byte(tc.Text), &m); err == nil {
		if success, ok := m["success"].(bool); ok && !success {
			t.Fatalf("requireToolTextResult: expected success, got error result: %s", tc.Text)
		}
	}
	return tc.Text
}

func ToolText(t *testing.T, res *mcpgo.CallToolResult) string {
	t.Helper()
	require.NotNil(t, res)
	require.NotEmpty(t, res.Content)
	tc, ok := res.Content[0].(mcpgo.TextContent)
	require.True(t, ok)
	return tc.Text
}

// newTestBacklogStorage creates a temporary Storage for testing.
func NewTestBacklogStorage(t *testing.T) *session.Storage {
	t.Helper()
	repo := session.NewTestEntRepository(t)

	storage, err := session.NewStorageWithRepository(repo)
	require.NoError(t, err)

	return storage
}

// setupTriageSession creates a backlog item, links a triage session with role=triage,
// and returns the item ID and session UUID for use in notification tests.
func SetupTriageSession(t *testing.T, storage *session.Storage) (itemID, sessionUUID string) {
	t.Helper()
	ctx := context.Background()

	itemData := backlogdto.BacklogItemData{
		Title:    "Triage notification test item",
		Status:   string(domain.BacklogStatusIdea),
		Priority: 2,
	}
	item, err := storage.CreateBacklogItem(ctx, itemData)
	require.NoError(t, err)

	sessUUID := uuid.New().String()
	_, isErr := storage.CreateItemSession(ctx, backlogdto.ItemSessionData{
		ItemID:      item.ID,
		SessionUUID: sessUUID,
		SessionRole: instance.SessionRoleTriage,
	})
	require.NoError(t, isErr)

	return item.ID, sessUUID
}

// setupReportDuplicateFixture creates an item at itemStatus with a linked
// work-role session, returning the item and the session UUID.
func SetupReportDuplicateFixture(t *testing.T, storage *session.Storage, itemStatus domain.BacklogStatus) (*backlogdto.BacklogItemData, string) {
	t.Helper()
	ctx := context.Background()

	item, err := storage.CreateBacklogItem(ctx, backlogdto.BacklogItemData{
		Title:  "Maybe a duplicate",
		Status: string(itemStatus),
	})
	require.NoError(t, err)

	sessionUUID := uuid.New().String()
	_, err = storage.CreateItemSession(ctx, backlogdto.ItemSessionData{
		ItemID:      item.ID,
		SessionUUID: sessionUUID,
		SessionRole: instance.SessionRoleWork,
	})
	require.NoError(t, err)

	return item, sessionUUID
}

// resetGhBaseURL overrides githubpkg.GhBaseURL for a test and returns a
// restore func. Mirrors github/commits_test.go's and
// server/services/backlog_github_rpc_test.go's identically-named helpers —
// GhBaseURL is exported specifically so each consuming package can point it
// at an httptest.Server without needing a shared cross-package test helper.
func ResetGhBaseURL(ts *httptest.Server) func() {
	return githubpkg.SetGhBaseURLForTest(ts.URL + "/")
}

// fakeAutoReopenSpawner is a minimal session.AutoReopenSpawner test double —
// records every itemID it's called with, so tests can assert the eager
// transition path was (or wasn't) invoked without needing a real
// *services.BacklogService (heavy setup: SessionService, worktrees, etc.).
type FakeAutoReopenSpawner struct {
	mu    sync.Mutex
	Calls []string
	Err   error
}

func (f *FakeAutoReopenSpawner) AutoReopenAfterFailedReview(ctx context.Context, itemID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Calls = append(f.Calls, itemID)
	return f.Err
}

func (f *FakeAutoReopenSpawner) CalledWith() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]string, len(f.Calls))
	copy(out, f.Calls)
	return out
}

// setupReviewSession creates a review-status BacklogItem with a linked
// review-role ItemSession for sessionUUID, mirroring the setup shape used by
// TestRequestReview_TransitionsItemToReview for the work role.
func SetupReviewSession(t *testing.T, storage *session.Storage) (itemID, sessionUUID string) {
	t.Helper()
	ctx := context.Background()

	item, err := storage.CreateBacklogItem(ctx, backlogdto.BacklogItemData{
		Title:  "Review me",
		Status: string(domain.BacklogStatusReview),
	})
	require.NoError(t, err)

	sessUUID := uuid.New().String()
	_, err = storage.CreateItemSession(ctx, backlogdto.ItemSessionData{
		ItemID:      item.ID,
		SessionUUID: sessUUID,
		SessionRole: instance.SessionRoleReview,
	})
	require.NoError(t, err)

	return item.ID, sessUUID
}

func VerdictsArg(outcome string) []interface{} {
	return []interface{}{
		map[string]interface{}{
			"criterion_index": float64(0),
			"outcome":         outcome,
			"evidence":        "clear evidence from the diff",
		},
	}
}

// mustRepoRef builds a github.com githubpkg.RepoRef for owner/repo, failing the
// test immediately on the (owner=="" || repo=="") construction error rather
// than threading that impossible-in-practice error through every call site.
func MustRepoRef(t *testing.T, owner, repo string) githubpkg.RepoRef {
	t.Helper()
	ref, err := githubpkg.NewRepoRef(owner, repo)
	require.NoError(t, err)
	return ref
}

// recordingGuidanceStore is the second GuidanceStore implementation: it records
// every call's arguments and returns canned results, so the tests pin what the
// handlers pass the store and reach store errors real Ent cannot produce.
type RecordingGuidanceStore struct {
	CreateCalls []domain.CreateGuidanceRequestInput
	CreateRes   *domain.GuidanceRequestData
	CreateErr   error

	MirroredReqs []domain.GuidanceRequest
	MirroredCaps []int
	MirroredRes  *domain.GuidanceRequestData
	MirroredErr  error

	GetCalls []uuid.UUID
	GetRes   *domain.GuidanceRequestData
	GetErr   error

	CancelIDs     []uuid.UUID
	CancelReasons []string
	CancelErr     error

	LinkCalls [][2]string
	LinkErr   error

	ItemCalls []string
	Item      backlogdto.BacklogItemData
	ItemErrs  []error // consumed one per GetBacklogItem call; empty means nil
}

func NewRecordingGuidanceStore() *RecordingGuidanceStore {
	return &RecordingGuidanceStore{
		CreateRes:   &domain.GuidanceRequestData{ID: uuid.NewString(), Scope: domain.RequestScopeStandalone, QuestionType: domain.QuestionTypeYesNo},
		MirroredRes: &domain.GuidanceRequestData{ID: uuid.NewString(), Scope: domain.RequestScopeSession, QuestionType: domain.QuestionTypeMultipleChoice},
	}
}

func (f *RecordingGuidanceStore) CreateGuidanceRequest(_ context.Context, in domain.CreateGuidanceRequestInput) (*domain.GuidanceRequestData, error) {
	f.CreateCalls = append(f.CreateCalls, in)
	return f.CreateRes, f.CreateErr
}

func (f *RecordingGuidanceStore) CreateMirroredGuidanceRequest(_ context.Context, req domain.GuidanceRequest, capLimit int) (*domain.GuidanceRequestData, error) {
	f.MirroredReqs = append(f.MirroredReqs, req)
	f.MirroredCaps = append(f.MirroredCaps, capLimit)
	return f.MirroredRes, f.MirroredErr
}

func (f *RecordingGuidanceStore) GetGuidanceRequest(_ context.Context, id uuid.UUID) (*domain.GuidanceRequestData, error) {
	f.GetCalls = append(f.GetCalls, id)
	return f.GetRes, f.GetErr
}

func (f *RecordingGuidanceStore) CancelGuidanceRequest(_ context.Context, id uuid.UUID, reason string) (bool, error) {
	f.CancelIDs = append(f.CancelIDs, id)
	f.CancelReasons = append(f.CancelReasons, reason)
	return f.CancelErr == nil, f.CancelErr
}

func (f *RecordingGuidanceStore) GetItemSessionBySessionAndItem(_ context.Context, sessionUUID, itemID string) (backlogdto.ItemSessionSummary, error) {
	f.LinkCalls = append(f.LinkCalls, [2]string{sessionUUID, itemID})
	return backlogdto.ItemSessionSummary{BacklogItemID: itemID}, f.LinkErr
}

func (f *RecordingGuidanceStore) GetBacklogItem(_ context.Context, id string) (*backlogdto.BacklogItemData, error) {
	f.ItemCalls = append(f.ItemCalls, id)
	var err error
	if len(f.ItemErrs) > 0 {
		err, f.ItemErrs = f.ItemErrs[0], f.ItemErrs[1:]
	}
	item := f.Item
	item.ID = id
	return &item, err
}

func (f *RecordingGuidanceStore) GetItemSessionBySessionUUID(context.Context, string) (backlogdto.ItemSessionSummary, error) {
	return backlogdto.ItemSessionSummary{}, domain.ErrNotFound
}

// fakeStuckReportPRChecker is a test double for stuckReportPRChecker so
// TestGetBacklogStuckReport_CICrossCheck_* never shells out to the real gh
// CLI or makes a real GitHub API call.
type FakeStuckReportPRChecker struct {
	Status    *git.PRStatus
	DiffFiles []string
	CheckLogs map[git.CheckRunRef]string
}

func (f *FakeStuckReportPRChecker) GetPRStatus(ctx context.Context, prNumber int) (*git.PRStatus, error) {
	return f.Status, nil
}

func (f *FakeStuckReportPRChecker) GetPRDiffFiles(ctx context.Context, prNumber int) ([]string, error) {
	return f.DiffFiles, nil
}

func (f *FakeStuckReportPRChecker) GetCheckRunLog(ctx context.Context, ref git.CheckRunRef) (string, error) {
	return f.CheckLogs[ref], nil
}

func ToolResultText(t *testing.T, result *mcpgo.CallToolResult) string {
	t.Helper()
	require.Len(t, result.Content, 1)
	tc, ok := result.Content[0].(mcpgo.TextContent)
	require.True(t, ok)
	return tc.Text
}

func IntPtr(v int) *int { return &v }

func StrPtr(v string) *string { return &v }

// initGitRepo creates a temporary directory with an initialised git repository
// that has at least one commit so that git commands succeed. Uses go-git
// directly rather than shelling out — see the `prefer-go-git-over-subshells` skill.
func InitGitRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	repo, err := gogit.PlainInit(dir, false)
	if err != nil {
		t.Fatalf("git init: %v", err)
	}
	cfg, err := repo.Config()
	if err != nil {
		t.Skipf("git config: %v", err)
	}
	cfg.User.Name = "Test User"
	cfg.User.Email = "test@example.com"
	if err := repo.SetConfig(cfg); err != nil {
		t.Skipf("git set config: %v", err)
	}
	WriteFile(t, dir, "README.md", "# Test\n")
	wt, err := repo.Worktree()
	if err != nil {
		t.Fatalf("worktree: %v", err)
	}
	if _, err := wt.Add("README.md"); err != nil {
		t.Fatalf("git add: %v", err)
	}
	if _, err := wt.Commit("initial", &gogit.CommitOptions{
		Author: &object.Signature{Name: "Test", Email: "test@test.com", When: time.Now()},
	}); err != nil {
		t.Fatalf("git commit: %v", err)
	}
	return dir
}

// runGit runs an arbitrary git subcommand against dir. Used for git operations
// go-git doesn't cover directly (e.g. rev-parse); prefer go-git per
// the `prefer-go-git-over-subshells` skill when a native call exists.
func RunGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := safeexec.CommandContext(context.Background(), "git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return string(out)
}

func WriteFile(t *testing.T, dir, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0644); err != nil {
		t.Fatalf("writeFile: %v", err)
	}
}

func ResultCode(m map[string]any) string {
	e, _ := m["error"].(map[string]any)
	code, _ := e["code"].(string)
	return code
}

func ResultErrField(m map[string]any, key string) string {
	e, _ := m["error"].(map[string]any)
	v, _ := e[key].(string)
	return v
}
