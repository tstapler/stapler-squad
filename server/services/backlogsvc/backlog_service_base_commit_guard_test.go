package backlogsvc

import (
	"go/ast"
	"go/parser"
	"go/token"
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
	for _, leaf := range []string{"backlogkernel", "backlogproto"} {
		require.Contains(t, files, filepath.Join(leaf, "doc.go"), "leaf sources are missing from the scan")
	}
	return files
}

// callsByFunc maps each top-level function name in those files to the function
// and method names that it, or a namesake in another package of the tree, calls.
func callsByFunc(t *testing.T) map[string]map[string]bool {
	t.Helper()
	fset := token.NewFileSet()
	out := map[string]map[string]bool{}
	for _, file := range treeSources(t) {
		f, err := parser.ParseFile(fset, file, nil, 0)
		require.NoError(t, err)
		for _, decl := range f.Decls {
			if fn, ok := decl.(*ast.FuncDecl); ok && fn.Body != nil {
				if out[fn.Name.Name] == nil {
					out[fn.Name.Name] = map[string]bool{}
				}
				maps.Copy(out[fn.Name.Name], calledNames(fn.Body))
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
		if fn != "stampBaseCommit" {
			assert.Falsef(t, c["SetItemSessionBaseCommit"], "%s writes the base commit directly; use stampBaseCommit so failures are reported", fn)
		}
	}
	for _, fn := range []string{"spawnSessionAfterGates", "AttachSessionToItem", "TriggerReReview"} {
		require.Truef(t, calls[fn]["CreateItemSession"], "%s no longer creates an ItemSession; update this guard", fn)
		assert.Truef(t, calls[fn]["stampBaseCommit"], "%s creates an ItemSession but never stamps its base commit", fn)
	}
}
