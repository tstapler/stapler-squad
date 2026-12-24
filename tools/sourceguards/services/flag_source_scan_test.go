package servicesguards

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/tstapler/stapler-squad/config"
	"github.com/tstapler/stapler-squad/server/services/featureflags"
	"github.com/tstapler/stapler-squad/server/services/flagsvc"
)

// plainFlagReads returns "file:line" for each plain GetFeatureFlag call (which
// returns false for an unset flag) whose argument names one of the mode flags.
func plainFlagReads(t *testing.T, filename, src string) []string {
	t.Helper()
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, filename, src, parser.SkipObjectResolution)
	require.NoError(t, err)
	names := map[string]bool{
		config.WorkflowEngineShadowFeatureFlag: true, config.WorkflowEngineEnforceFeatureFlag: true,
		"WorkflowEngineShadowFeatureFlag": true, "WorkflowEngineEnforceFeatureFlag": true,
	}
	var hits []string
	ast.Inspect(f, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok || sel.Sel.Name != "GetFeatureFlag" {
			return true
		}
		for _, arg := range call.Args {
			ast.Inspect(arg, func(a ast.Node) bool {
				switch v := a.(type) {
				case *ast.BasicLit:
					if s, err := strconv.Unquote(v.Value); err == nil && names[s] {
						hits = append(hits, fset.Position(v.Pos()).String())
					}
				case *ast.Ident:
					if names[v.Name] {
						hits = append(hits, fset.Position(v.Pos()).String())
					}
				}
				return true
			})
		}
		return true
	})
	return hits
}

func TestWorkflowEngineModeFlags_NoNonTestCodeReadsThemWithPlainGetFeatureFlag(t *testing.T) {
	t.Parallel()
	bad := `package x
func f(c *C) bool { return c.GetFeatureFlag("backlog:workflow-engine-enforce") || c.GetFeatureFlag(config.WorkflowEngineShadowFeatureFlag) }`
	require.Len(t, plainFlagReads(t, "bad.go", bad), 2, "the scanner must catch both literal and constant reads")
	good := `package x
func f(c *C) bool { return c.GetFeatureFlagWithDefault(config.WorkflowEngineShadowFeatureFlag, true) }`
	require.Empty(t, plainFlagReads(t, "good.go", good))

	root := filepath.Join("..", "..")
	skip := map[string]bool{"node_modules": true, "web-app": true, "gen": true, ".git": true, "ent": true, "tests": true, "docs": true, "project_plans": true, ".claude": true}
	var hits []string
	require.NoError(t, filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if skip[d.Name()] && path != root {
				return fs.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		src, err := os.ReadFile(path) // #nosec G304 -- walking this repo's own source
		if err != nil {
			return err
		}
		if !strings.Contains(string(src), "GetFeatureFlag(") {
			return nil
		}
		hits = append(hits, plainFlagReads(t, path, string(src))...)
		return nil
	}))
	require.Empty(t, hits, "read the mode flags with GetFeatureFlagWithDefault and the registered default")
}

// dfltKnownLiteralSites are the call sites that still pass a bool literal to
// GetFeatureFlagWithDefault for a registered flag. The literal agrees with the
// registry today; the list is a ratchet, so a new literal fails the test.
var dfltKnownLiteralSites = map[string]bool{
	"server/changelog_handler.go|" + featureflags.ChangelogFlagName:                               true,
	"server/changelog_handler.go|" + featureflags.UpdateCheckFlagName:                             true,
	"server/services/guards_flag.go|" + featureflags.HiddenSessionReadonlyGuardsFlagName:          true,
	"server/services/qareply/hidden_question_reply.go|" + featureflags.HiddenSessionReplyFlagName: true,
	"server/services/lease_flag.go|" + featureflags.TerminalWriteLeaseFlagName:                    true,
	"github/client.go|" + flagsvc.GithubGraphQLMigrationFlagName:                                  true,
	"github/http_client.go|" + flagsvc.GithubPriorityAdmissionFlagName:                            true,
	"session/gitwt/manager.go|" + flagsvc.WorktreeChangeDetectionFlagName:                         true,
}

// dfltKnownPlainReadDisagreements are plain GetFeatureFlag reads of a flag whose
// registry default is true, so an unset flag reads false there and true elsewhere.
// Changing the read is a behavior change and needs an owner decision.
var dfltKnownPlainReadDisagreements = map[string]bool{
	"session/pane/capture.go|" + featureflags.TerminalResyncExecGateFastLaneFlagName: true,
}

type dfltFile struct {
	path string
	src  *ast.File
	fset *token.FileSet
}

func dfltParseRepoSources(t *testing.T) []dfltFile {
	t.Helper()
	root := filepath.Join("..", "..")
	skip := map[string]bool{"node_modules": true, "web-app": true, "gen": true, ".git": true, "ent": true, "tests": true, "docs": true, "project_plans": true, ".claude": true, "tools": true}
	var files []dfltFile
	require.NoError(t, filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if skip[d.Name()] && path != root {
				return fs.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		files = append(files, dfltFile{path: filepath.ToSlash(rel), src: f, fset: fset})
		return nil
	}))
	return files
}

// dfltStringConsts maps every top-level string constant name to its value.
func dfltStringConsts(files []dfltFile) map[string]string {
	consts := map[string]string{}
	for _, f := range files {
		for _, decl := range f.src.Decls {
			gd, ok := decl.(*ast.GenDecl)
			if !ok || gd.Tok != token.CONST {
				continue
			}
			for _, spec := range gd.Specs {
				vs := spec.(*ast.ValueSpec)
				for i, name := range vs.Names {
					if i >= len(vs.Values) {
						continue
					}
					if lit, ok := vs.Values[i].(*ast.BasicLit); ok && lit.Kind == token.STRING {
						if s, err := strconv.Unquote(lit.Value); err == nil {
							consts[name.Name] = s
						}
					}
				}
			}
		}
	}
	return consts
}

func dfltResolveFlag(e ast.Expr, consts map[string]string) (string, bool) {
	switch v := e.(type) {
	case *ast.BasicLit:
		s, err := strconv.Unquote(v.Value)
		return s, err == nil
	case *ast.Ident:
		s, ok := consts[v.Name]
		return s, ok
	case *ast.SelectorExpr:
		s, ok := consts[v.Sel.Name]
		return s, ok
	}
	return "", false
}

// dfltDefaultViolations reports, for registered flags only: a bool literal that
// disagrees with the registry, a bool literal not in dfltKnownLiteralSites (a second
// declaration), and a plain GetFeatureFlag read of a default-on flag.
func dfltDefaultViolations(files []dfltFile, consts map[string]string) []string {
	var out []string
	for _, f := range files {
		ast.Inspect(f.src, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok || len(call.Args) == 0 {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok || (sel.Sel.Name != "GetFeatureFlag" && sel.Sel.Name != "GetFeatureFlagWithDefault") {
				return true
			}
			name, resolved := dfltResolveFlag(call.Args[0], consts)
			if !resolved {
				return true
			}
			registry, registered := dfltRegistered(name)
			if !registered {
				return true
			}
			pos := f.fset.Position(call.Pos()).String()
			key := f.path + "|" + name
			if sel.Sel.Name == "GetFeatureFlag" {
				if registry && !dfltKnownPlainReadDisagreements[key] {
					out = append(out, pos+": plain GetFeatureFlag reads "+name+" as off when unset, but its registry default is on")
				}
				return true
			}
			if len(call.Args) != 2 {
				return true
			}
			lit, ok := call.Args[1].(*ast.Ident)
			if !ok || (lit.Name != "true" && lit.Name != "false") {
				return true
			}
			switch {
			case (lit.Name == "true") != registry:
				out = append(out, pos+": literal "+lit.Name+" disagrees with the registry default of "+name)
			case !dfltKnownLiteralSites[key]:
				out = append(out, pos+": second declaration of the default of "+name+"; use featureFlagDefault or a config constant")
			}
			return true
		})
	}
	return out
}

func TestFlagDefaults_NoSecondDeclarationOrDisagreeingRead(t *testing.T) {
	t.Parallel()
	synth := func(src string) []dfltFile {
		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, "x.go", src, parser.SkipObjectResolution)
		require.NoError(t, err)
		return []dfltFile{{path: "x.go", src: f, fset: fset}}
	}
	// Scanner self-test: a disagreeing literal, a new agreeing literal and a plain
	// read of a default-on flag all fail.
	bad := synth(`package x
const a = "programs:cli-flag-probe"
const b = "terminal:resync-exec-gate-fast-lane"
func f(c *C) {
	c.GetFeatureFlagWithDefault(a, false)
	c.GetFeatureFlagWithDefault(a, true)
	c.GetFeatureFlag(b)
}`)
	require.Len(t, dfltDefaultViolations(bad, dfltStringConsts(bad)), 3)
	good := synth(`package x
const a = "programs:cli-flag-probe"
func f(c *C) { c.GetFeatureFlagWithDefault(a, featureFlagDefault(a)) }`)
	require.Empty(t, dfltDefaultViolations(good, dfltStringConsts(good)))

	files := dfltParseRepoSources(t)
	require.Empty(t, dfltDefaultViolations(files, dfltStringConsts(files)))
}

// mobileInputEnvReads returns the file:line of every os env read whose key mentions MOBILE_INPUT.
func mobileInputEnvReads(files []dfltFile) []string {
	var hits []string
	for _, f := range files {
		ast.Inspect(f.src, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok || (sel.Sel.Name != "Getenv" && sel.Sel.Name != "LookupEnv") {
				return true
			}
			for _, a := range call.Args {
				if lit, ok := a.(*ast.BasicLit); ok && strings.Contains(strings.ToUpper(lit.Value), "MOBILE_INPUT") {
					hits = append(hits, f.path+":"+strconv.Itoa(f.fset.Position(call.Pos()).Line))
				}
			}
			return true
		})
	}
	return hits
}

// The flags are live-settable and never env-driven; a source scan keeps this t.Parallel()-safe (no t.Setenv).
func TestMobileInputFlags_ShouldNotBeReadFromEnvironment_When_EnvVarSet(t *testing.T) {
	t.Parallel()
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "x.go", `package x
import "os"
func f() { _ = os.Getenv("STAPLER_SQUAD_MOBILE_INPUT_LAYER") }`, parser.SkipObjectResolution)
	require.NoError(t, err)
	require.Len(t, mobileInputEnvReads([]dfltFile{{path: "x.go", src: f, fset: fset}}), 1, "scanner catches a violation")

	require.Empty(t, mobileInputEnvReads(dfltParseRepoSources(t)))
}

func dfltRegistered(name string) (defaultValue, ok bool) {
	for _, kf := range testFlagRegistry().Specs() {
		if kf.Name == name {
			return kf.Default, true
		}
	}
	return false, false
}

// testFlagRegistry is immutable after construction, so parallel tests may share it.
var testFlagRegistry = sync.OnceValue(func() *featureflags.Registry { return flagsvc.FlagRegistry() })
