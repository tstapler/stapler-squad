package sessionguards

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type callerRule struct {
	method  string
	allowed []string // module-relative files that may call it
	why     string
}

// stateWriterRules covers the repository method and the Storage wrapper alike:
// both are called as x.Method(, so one pattern sees every call site.
var stateWriterRules = []callerRule{
	{
		method:  "UpdatePullRequestState",
		allowed: []string{"session/prpoller/pr_status_poller.go", "session/prpoller/pr_state_poller.go" /* the poll core, split out of the poller */, "session/storage.go" /* the Storage wrapper's own delegation */},
		why:     "invariant I1: the PR status poller is the only writer of PullRequestState state columns",
	},
	{
		method:  "ResetVerifyCounters",
		allowed: []string{"session/session_pr_maintenance.go"},
		why:     "only RunPRStartupMaintenance may reset the verify counters of seeded rows (never NewEntRepository or a migration)",
	},
}

// disallowedCallers returns "file:line method" for every call of a rule's method
// outside its allowed files. Comment-only lines are ignored.
func disallowedCallers(sources map[string]string, rules []callerRule) []string {
	var out []string
	for _, rule := range rules {
		call := regexp.MustCompile(`\.` + rule.method + `\(`)
		allowed := make(map[string]bool, len(rule.allowed))
		for _, f := range rule.allowed {
			allowed[f] = true
		}
		for file, src := range sources {
			if allowed[file] {
				continue
			}
			for n, line := range strings.Split(src, "\n") {
				if strings.HasPrefix(strings.TrimSpace(line), "//") || !call.MatchString(line) {
					continue
				}
				out = append(out, file+":"+strconv.Itoa(n+1)+" "+rule.method)
			}
		}
	}
	sort.Strings(out)
	return out
}

// nonTestGoSources reads every non-test Go file of the module (skipping generated
// and non-Go trees), keyed by module-relative path.
func nonTestGoSources(t *testing.T) map[string]string {
	t.Helper()
	root := moduleRoot(t)
	out := map[string]string{}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		if d.IsDir() {
			if skippedLegacyScanDirs[d.Name()] || rel == filepath.Join("session", "ent") {
				return fs.SkipDir
			}
			return nil
		}
		if strings.HasSuffix(path, ".go") && !strings.HasSuffix(path, "_test.go") {
			src, readErr := os.ReadFile(path)
			if readErr != nil {
				return readErr
			}
			out[filepath.ToSlash(rel)] = string(src)
		}
		return nil
	})
	require.NoError(t, err)
	return out
}

func TestStateWriterAllowList_ShouldFail_WhenNewCallerOfUpdatePullRequestState(t *testing.T) {
	t.Parallel()
	t.Run("the repository passes", func(t *testing.T) {
		t.Parallel()
		offenders := disallowedCallers(nonTestGoSources(t), stateWriterRules)
		require.Empty(t, offenders, "invariant I1: only session/prpoller/pr_status_poller.go (and the Storage wrapper) may call "+
			"UpdatePullRequestState, and only RunPRStartupMaintenance may call ResetVerifyCounters. "+
			"Route the write through the poll core, or extend the rule with the reason.")
	})

	t.Run("a new caller of either method fails", func(t *testing.T) {
		t.Parallel()
		sources := map[string]string{
			"session/prpoller/pr_status_poller.go": "func a() { s.UpdatePullRequestState(ctx, ref, obs) }",
			"session/session_pr_maintenance.go":    "func b() { r.ResetVerifyCounters(ctx) }",
			"session/ent_repository.go":            "func c() { r.ResetVerifyCounters(ctx) }",
			"server/some_handler.go":               "func d() {\n\t// calls .UpdatePullRequestState( in a comment only\n\tstorage.UpdatePullRequestState(ctx, ref, obs)\n}",
		}
		got := disallowedCallers(sources, stateWriterRules)
		require.Len(t, got, 2)
		assert.Contains(t, got[0]+got[1], "session/ent_repository.go:1 ResetVerifyCounters")
		assert.Contains(t, got[0]+got[1], "server/some_handler.go:3 UpdatePullRequestState")
	})
}

func TestOnScanComplete_ShouldNeverCreateSessionPR_WhenFlagOff(t *testing.T) {
	t.Parallel()
	path := filepath.Join(moduleRoot(t), "server", "artifact_scan_complete.go")
	file, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
	require.NoError(t, err)

	var handler *ast.FuncDecl
	for _, decl := range file.Decls {
		if fn, ok := decl.(*ast.FuncDecl); ok && fn.Name.Name == "artifactScanCompleteHandler" {
			handler = fn
		}
	}
	require.NotNil(t, handler, "server/artifact_scan_complete.go no longer defines artifactScanCompleteHandler; update this guard")

	banned := map[string]bool{
		"AttachPR": true, "AttachScannedPR": true, "SetGitHubPR": true, "SetGitHubPRNumber": true,
		"UpdateInstancePRNumber": true, "AttachSessionPR": true, "UpsertSessionPR": true, "PersistPRMirror": true,
	}
	ast.Inspect(handler, func(n ast.Node) bool {
		if sel, ok := n.(*ast.SelectorExpr); ok && banned[sel.Sel.Name] {
			t.Errorf("artifactScanCompleteHandler calls %s: a PR URL the scanner merely found must not be polled (ADR-004), whatever the flag", sel.Sel.Name)
		}
		return true
	})
}
