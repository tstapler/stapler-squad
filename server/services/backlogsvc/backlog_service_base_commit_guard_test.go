package backlogsvc

import (
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"io/fs"
	"maps"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// treeSources lists the non-test Go files of this package and its leaves, so a
// call that moves into a leaf stays visible to the source-scanning guards.
func treeSources(t *testing.T) []string {
	t.Helper()
	var files []string
	require.NoError(t, filepath.WalkDir(".", func(path string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.HasSuffix(path, ".go") && !strings.HasSuffix(path, "_test.go") {
			files = append(files, path)
		}
		return err
	}))
	for _, leaf := range []string{"backlogkernel", "backlogproto", "reads", "steer", "triage", "workflowcfg"} {
		require.Contains(t, files, filepath.Join(leaf, "doc.go"), "leaf sources are missing from the scan")
	}
	return files
}

// funcKey identifies a declaration by leaf directory, receiver and name, so that
// a namesake in a leaf cannot stand in for (or share the exemption of) another:
// "BacklogService.Name" here, "backlogkernel/Name" in a leaf.
func funcKey(file string, fn *ast.FuncDecl) string {
	key := fn.Name.Name
	if fn.Recv != nil {
		recv := fn.Recv.List[0].Type
		if star, ok := recv.(*ast.StarExpr); ok {
			recv = star.X
		}
		key = types.ExprString(recv) + "." + key
	}
	if dir := filepath.ToSlash(filepath.Dir(file)); dir != "." {
		key = dir + "/" + key
	}
	return key
}

// callsByFunc maps each funcKey in those files to the function and method names
// its body calls.
func callsByFunc(t *testing.T) map[string]map[string]bool {
	t.Helper()
	fset := token.NewFileSet()
	out := map[string]map[string]bool{}
	for _, file := range treeSources(t) {
		f, err := parser.ParseFile(fset, file, nil, 0)
		require.NoError(t, err)
		for _, decl := range f.Decls {
			if fn, ok := decl.(*ast.FuncDecl); ok && fn.Body != nil {
				key := funcKey(file, fn)
				if out[key] == nil { // a package may declare init more than once
					out[key] = map[string]bool{}
				}
				maps.Copy(out[key], calledNames(fn.Body))
			}
		}
	}
	return out
}

func calledNames(body *ast.BlockStmt) map[string]bool {
	calls := map[string]bool{}
	ast.Inspect(body, func(n ast.Node) bool {
		c, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		switch fun := c.Fun.(type) {
		case *ast.SelectorExpr:
			calls[fun.Sel.Name] = true
		case *ast.Ident:
			calls[fun.Name] = true
		}
		return true
	})
	return calls
}

// Class guard for "swallowed base-commit stamp": the spawn paths once wrote
// `_ = SetItemSessionBaseCommit(...)` behind an `err == nil` check, so a failure left the
// session with no base and the PR-ownership guard blind. Writes must go through
// stampBaseCommit (which logs and notifies), and every path that creates a work or
// re-review ItemSession must call it.
func TestBaseCommitStamping_should_GoThroughStampBaseCommit_OnEverySpawnPath(t *testing.T) {
	t.Parallel()
	calls := callsByFunc(t)

	for fn, c := range calls {
		if fn != "BacklogService.stampBaseCommit" {
			assert.Falsef(t, c["SetItemSessionBaseCommit"], "%s writes the base commit directly; use stampBaseCommit so failures are reported", fn)
		}
	}
	for _, fn := range []string{"BacklogService.spawnSessionAfterGates", "BacklogService.AttachSessionToItem", "triage/TriageHandlers.TriggerReReview"} {
		require.Truef(t, calls[fn]["CreateItemSession"], "%s no longer creates an ItemSession; update this guard", fn)
		assert.Truef(t, calls[fn]["stampBaseCommit"], "%s creates an ItemSession but never stamps its base commit", fn)
	}
}
