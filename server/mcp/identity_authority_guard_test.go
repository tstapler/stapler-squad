package mcp

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// identityAuthoritySites are the only production places that may mint a verified identity, install
// the middleware that does, or build the gate that trusts it (ADR-007). Adding one needs review.
var identityAuthoritySites = map[string]int{
	"server/mcp/mcpkit/identity_context.go WithVerifiedSessionUUID": 1,
	// The context key's two uses: the setter's WithValue and the reader's Value.
	"server/mcp/mcpkit/identity_context.go verifiedSessionUUIDKey":   2,
	"server/mcp_proofs_wiring.go NewIdentityMiddleware":              1,
	"server/mcp/tool_modules.go CallerIdentityGate":                  1,
	"server/mcp/backlogtools/tools_backlog_pr.go CallerIdentityGate": 1,
}

// identityAuthorityUses counts, in one file, references to the two functions and the verified-identity
// context key, and constructions of the gate (literal, new() or zero-value declaration).
// Declarations themselves are not counted.
func identityAuthorityUses(f *ast.File) map[string]int {
	out := map[string]int{}
	declared := map[*ast.Ident]bool{}
	name := func(e ast.Expr) string {
		switch x := e.(type) {
		case *ast.Ident:
			return x.Name
		case *ast.SelectorExpr:
			return x.Sel.Name
		}
		return ""
	}
	gate := func(e ast.Expr) {
		if name(e) == "CallerIdentityGate" {
			out["CallerIdentityGate"]++
		}
	}
	ast.Inspect(f, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.FuncDecl:
			declared[x.Name] = true
		case *ast.TypeSpec:
			declared[x.Name] = true
		case *ast.Ident:
			if !declared[x] && (x.Name == "WithVerifiedSessionUUID" || x.Name == "NewIdentityMiddleware" || x.Name == "verifiedSessionUUIDKey") {
				out[x.Name]++
			}
		case *ast.CompositeLit:
			gate(x.Type)
		case *ast.CallExpr:
			if name(x.Fun) == "new" && len(x.Args) == 1 {
				gate(x.Args[0])
			}
		case *ast.ValueSpec:
			gate(x.Type)
		}
		return true
	})
	return out
}

// Walks every non-test file outside session/ (which may not import server). Under Bazel the files
// come from module_go_sources; a missing one fails the equality below.
func TestIdentityAuthority_should_BeUsedOnlyAtThePinnedSites_When_ModuleScanned(t *testing.T) {
	t.Parallel()
	root := filepath.Join("..", "..")
	skip := []string{"node_modules", "vendor", "web-app", "gen", "session", "testdata"}
	got := map[string]int{}
	require.NoError(t, filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if path != root && (strings.HasPrefix(d.Name(), ".") || slices.Contains(skip, d.Name()) && filepath.Dir(path) == root) {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		f, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		for use, count := range identityAuthorityUses(f) {
			got[filepath.ToSlash(rel)+" "+use] = count
		}
		return err
	}))

	require.Equal(t, identityAuthoritySites, got)
}

func TestIdentityAuthorityUses_should_SeeEachShape_When_GivenMutants(t *testing.T) {
	t.Parallel()
	src := `package x
func WithVerifiedSessionUUID() {}
var mint = mcpkit.WithVerifiedSessionUUID
func f() {
	_ = mcpkit.NewIdentityMiddleware(nil, nil, nil)
	_ = &mcpkit.CallerIdentityGate{}
	_ = new(CallerIdentityGate)
	var g mcpkit.CallerIdentityGate
	_ = g
	_ = context.WithValue(ctx, verifiedSessionUUIDKey{}, "id")
}
type verifiedSessionUUIDKey struct{}
`
	f, err := parser.ParseFile(token.NewFileSet(), "x.go", src, parser.SkipObjectResolution)
	require.NoError(t, err)

	require.Equal(t, map[string]int{"WithVerifiedSessionUUID": 1, "NewIdentityMiddleware": 1, "CallerIdentityGate": 3,
		"verifiedSessionUUIDKey": 1},
		identityAuthorityUses(f))
}
