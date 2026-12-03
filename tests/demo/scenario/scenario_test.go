package scenario

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

func refA() time.Time { return time.Date(2026, 11, 10, 12, 0, 0, 0, time.UTC) }

type call struct{ service, method string }

type fakeClient struct {
	mu    sync.Mutex
	calls []call
	hooks []string
	// home is the fake server's ~/.claude; worktree answers new sessions.
	home, worktree string
	workflowDirs   []string
}

func newFakeClient(t *testing.T) *fakeClient {
	t.Helper()
	worktree := t.TempDir()
	if err := os.Mkdir(filepath.Join(worktree, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	return &fakeClient{home: t.TempDir(), worktree: worktree}
}

func (f *fakeClient) Call(_ context.Context, service, method string, req, resp any) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, call{service, method})
	if method == "CreateWorkflow" {
		dir, _ := req.(map[string]any)["targetDirectory"].(string)
		f.workflowDirs = append(f.workflowDirs, dir)
	}
	if resp == nil {
		return nil
	}
	probe := filepath.Join(f.home, homeProbe)
	if method == "UpdateClaudeConfig" {
		if err := os.WriteFile(probe, []byte("probe"), 0o600); err != nil {
			return err
		}
	}
	canned, err := json.Marshal(map[string]any{
		"item":    map[string]any{"id": "item-x"},
		"session": map[string]any{"id": "session-x", "worktreeDir": f.worktree},
		"config":  map[string]any{"path": probe},
	})
	if err != nil {
		return err
	}
	return json.Unmarshal(canned, resp)
}

func (f *fakeClient) Hook(_ context.Context, session string, _ any) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.hooks = append(f.hooks, session)
	return nil
}

func (f *fakeClient) count() map[call]int {
	count := map[call]int{}
	for _, cl := range f.calls {
		count[cl]++
	}
	return count
}

func TestDefaultScenarioDelegatesToLegacySeeder(t *testing.T) {
	t.Parallel()
	var gotDir string
	var gotCount int
	deps := Deps{WriteDefault: func(dir string, n int) error { gotDir, gotCount = dir, n; return nil }}
	c, err := Compose([]string{DefaultName}, deps)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.SeedFiles("d", refA()); err != nil {
		t.Fatal(err)
	}
	if gotDir != "d" || gotCount != 6 {
		t.Fatalf("legacy seeder got (%q, %d), want (d, 6)", gotDir, gotCount)
	}
	b, _ := c.Bundle(refA())
	if len(b.keys()) != 0 {
		t.Fatalf("default scenario must add no bundle data, got %v", b.keys())
	}
}

func TestScenariosComposeDuplicateIDErrors(t *testing.T) {
	t.Parallel()
	if _, err := Compose([]string{"dashboard", "approvals"}, Deps{}); err != nil {
		t.Fatalf("dashboard,approvals should compose: %v", err)
	}
	_, err := Compose([]string{"backlog", "backlog"}, Deps{})
	if err == nil || strings.Count(err.Error(), `"backlog"`) < 2 {
		t.Fatalf("want duplicate error naming both scenarios, got %v", err)
	}
	if _, err := Compose([]string{"nope"}, Deps{}); err == nil {
		t.Fatal("unknown scenario must error")
	}
}

func TestAllScenariosComposeTogether(t *testing.T) {
	t.Parallel()
	names := Names()
	if _, err := Compose(names, Deps{}); err != nil {
		t.Fatalf("all scenarios must have disjoint ids: %v", err)
	}
}

func TestEveryScenarioNonEmpty(t *testing.T) {
	t.Parallel()
	for _, n := range Names() {
		if n == DefaultName {
			continue
		}
		b, err := BuildBundle(n, refA())
		if err != nil || len(b.keys()) == 0 {
			t.Errorf("%s: err=%v keys=%d", n, err, len(b.keys()))
		}
	}
}

func TestSeedFilesWritesBundleSessions(t *testing.T) {
	t.Parallel()
	var got []SessionRecord
	deps := Deps{WriteSessions: func(_ string, r []SessionRecord) error { got = r; return nil }}
	c, err := Compose([]string{"dashboard"}, deps)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.SeedFiles(t.TempDir(), refA()); err != nil {
		t.Fatal(err)
	}
	if len(got) != 4 {
		t.Fatalf("want 4 dashboard sessions, got %d", len(got))
	}
	for _, s := range got {
		if s.Status != "active" && s.Status != "paused" {
			t.Errorf("%s: status %q would be reclassified by the poller", s.ID, s.Status)
		}
	}
}

func TestSeedRPCCallsExpectedEndpoints(t *testing.T) {
	t.Parallel()
	var backdated []BacklogHistory
	backdate := func(_ context.Context, items []BacklogHistory) error { backdated = items; return nil }
	c, err := Compose([]string{"backlog", "approvals"}, Deps{WorkDir: t.TempDir(), Backdate: backdate})
	if err != nil {
		t.Fatal(err)
	}
	fc := newFakeClient(t)
	if err := c.SeedRPC(context.Background(), fc, refA()); err != nil {
		t.Fatal(err)
	}
	want := map[call]int{
		{"SessionService", "UpdateFeatureFlag"}:           2,
		{"SessionService", "UpsertApprovalRule"}:          5,
		{"BacklogService", "CreateBacklogItem"}:           8,
		{"BacklogService", "AddBacklogItemDependency"}:    1,
		{"BacklogService", "TransitionBacklogItemStatus"}: 26,
		{"SessionService", "CreateSession"}:               3,
		{"SessionService", "UpdateSession"}:               3,
		{"SessionService", "GetSessionDiff"}:              1,
	}
	if got := fc.count(); !reflect.DeepEqual(got, want) {
		t.Fatalf("calls = %v, want %v", got, want)
	}
	if len(fc.hooks) != 11 {
		t.Errorf("hook requests = %d, want 11", len(fc.hooks))
	}
	if len(backdated) != 8 {
		t.Errorf("backdated items = %d, want 8", len(backdated))
	}
}

func TestSeedRPCSeedsNotificationsTaggingRulesAndWorkflows(t *testing.T) {
	t.Parallel()
	c, err := Compose([]string{"notifications", "automation"}, Deps{WorkDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	fc := newFakeClient(t)
	if err := c.SeedRPC(context.Background(), fc, refA()); err != nil {
		t.Fatal(err)
	}
	want := map[call]int{
		{"SessionService", "SendNotification"}:  4,
		{"SessionService", "UpsertTaggingRule"}: 2,
		{"SessionService", "CreateWorkflow"}:    2,
	}
	if got := fc.count(); !reflect.DeepEqual(got, want) {
		t.Fatalf("calls = %v, want %v", got, want)
	}
	for _, dir := range fc.workflowDirs {
		if _, err := os.Stat(filepath.Join(dir, ".git")); err != nil {
			t.Errorf("workflow directory %q must exist, or running it fails: %v", dir, err)
		}
	}
}

func TestSeedHomeWritesIntoTheServersClaudeDirOnly(t *testing.T) {
	t.Parallel()
	seed := func(fc *fakeClient, ownHome string) error {
		c, err := Compose([]string{"history"}, Deps{OwnHome: ownHome})
		if err != nil {
			t.Fatal(err)
		}
		return c.SeedRPC(context.Background(), fc, refA())
	}

	fc := newFakeClient(t)
	if err := seed(fc, t.TempDir()); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(filepath.Join(fc.home, "history.jsonl"))
	if err != nil || !info.ModTime().Equal(refA().Add(-time.Hour)) {
		t.Fatalf("history.jsonl: %v, %v", info, err)
	}
	if _, err := os.Stat(filepath.Join(fc.home, homeProbe)); !os.IsNotExist(err) {
		t.Errorf("probe must be removed: %v", err)
	}
	if err := seed(fc, t.TempDir()); err == nil || !strings.Contains(err.Error(), "already has a history") {
		t.Errorf("a populated ~/.claude must be refused, got %v", err)
	}

	own := newFakeClient(t)
	ownHome := t.TempDir()
	own.home = filepath.Join(ownHome, ".claude")
	if err := os.Mkdir(own.home, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := seed(own, ownHome); err == nil || !strings.Contains(err.Error(), "your own") {
		t.Errorf("the seeding user's ~/.claude must be refused, got %v", err)
	}
	if err := seed(newFakeClient(t), ""); err == nil {
		t.Error("seeding without OwnHome must fail")
	}

	mixed, err := Compose([]string{"approvals", "history"}, Deps{OwnHome: ownHome})
	if err != nil {
		t.Fatal(err)
	}
	refused := newFakeClient(t)
	refused.home = own.home
	if err := mixed.SeedRPC(context.Background(), refused, refA()); err == nil {
		t.Fatal("the seeding user's ~/.claude must be refused")
	}
	for c := range refused.count() {
		if c.method != "UpdateClaudeConfig" {
			t.Errorf("%s ran before the refusal", c.method)
		}
	}
}

func TestTimestampsAreFixedOffsetsFromRef(t *testing.T) {
	t.Parallel()
	refB := refA().Add(37*time.Hour + 5*time.Minute)
	for _, n := range Names() {
		if n == DefaultName {
			continue
		}
		a, _ := BuildBundle(n, refA())
		b, _ := BuildBundle(n, refB)
		ta, tb := collectTimes(reflect.ValueOf(a)), collectTimes(reflect.ValueOf(b))
		if len(ta) != len(tb) {
			t.Fatalf("%s: timestamp count differs", n)
		}
		for i := range ta {
			if ta[i].Sub(refA()) != tb[i].Sub(refB) {
				t.Errorf("%s: timestamp %d offset differs: %v vs %v", n, i, ta[i].Sub(refA()), tb[i].Sub(refB))
			}
			if !ta[i].Before(refA()) {
				t.Errorf("%s: timestamp %d is not before ref", n, i)
			}
		}
	}
}

func collectTimes(v reflect.Value) []time.Time {
	var out []time.Time
	timeType := reflect.TypeOf(time.Time{})
	var walk func(reflect.Value)
	walk = func(v reflect.Value) {
		if v.Kind() == reflect.Struct {
			if v.Type() == timeType {
				out = append(out, v.Interface().(time.Time))
				return
			}
			for i := 0; i < v.NumField(); i++ {
				walk(v.Field(i))
			}
		} else if v.Kind() == reflect.Slice {
			for i := 0; i < v.Len(); i++ {
				walk(v.Index(i))
			}
		}
	}
	walk(v)
	return out
}

func TestRouteFixturesAreMarkedRoute(t *testing.T) {
	t.Parallel()
	for _, n := range Names() {
		if n == DefaultName {
			continue
		}
		b, _ := BuildBundle(n, refA())
		for _, r := range b.Routes {
			if r.Seeded != SeededRoute {
				t.Errorf("%s/%s: seeded = %q, want route", n, r.ID, r.Seeded)
			}
		}
	}
}
