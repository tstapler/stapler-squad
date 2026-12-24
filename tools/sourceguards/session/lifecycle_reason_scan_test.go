package sessionguards

import (
	"go/ast"
	"go/parser"
	"go/printer"
	"go/token"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/session/domain"
)

// exitReasonSinks maps each function that carries a raw exit reason to the
// index of that argument.
var exitReasonSinks = map[string]int{
	"FireLifecycleEvent":         1,
	"onExit":                     0,
	"deliverExit":                0,
	"endControlModeGenerationV2": 2,
	"KillSessionAs":              0,
	"announceExit":               0,
}

// forwardedExitReasons are the non-literal expressions allowed at a sink: each
// forwards a string produced at another scanned site or a domain constant.
var forwardedExitReasons = map[string]bool{
	"reason":                      true,
	"message":                     true,
	"exit.message":                true,
	"exitReason(p.Exited)":        true,
	"domain.ExitReasonPaneKilled": true,
	"domain.ExitReasonIdleStop":   true,
	"domain.ExitReasonHibernated": true,
}

// A new raw exit reason fails here until domain.LookupLifecycleExitReason knows it.
func TestLifecycleExitReasons_ShouldAllBeMapped(t *testing.T) {
	t.Parallel()
	fset := token.NewFileSet()
	found := map[string]string{}
	var unreadable []string
	text := func(e ast.Expr) string {
		var b strings.Builder
		require.NoError(t, printer.Fprint(&b, fset, e))
		return b.String()
	}
	record := func(path string, e ast.Expr) {
		if sample, ok := reasonSample(e); ok {
			found[sample] = path
		} else if s := text(e); !forwardedExitReasons[s] {
			unreadable = append(unreadable, path+": "+s)
		}
	}
	err := filepath.WalkDir(".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if d.Name() == "ent" || d.Name() == "testdata" {
				return fs.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		f, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			return err
		}
		ast.Inspect(f, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.CallExpr:
				name := calleeName(n)
				i, ok := exitReasonSinks[name]
				if !ok || i >= len(n.Args) {
					return true
				}
				// Start events carry revive outcomes, not exit reasons.
				if name == "FireLifecycleEvent" && !strings.HasSuffix(text(n.Args[0]), "EventExited") && !strings.HasSuffix(text(n.Args[0]), "EventStopped") {
					return true
				}
				record(path, n.Args[i])
			case *ast.CompositeLit:
				if n.Type == nil || text(n.Type) != "controlModeExitSignal" {
					return true
				}
				for _, el := range n.Elts {
					if kv, ok := el.(*ast.KeyValueExpr); ok && text(kv.Key) == "message" {
						record(path, kv.Value)
					}
				}
			case *ast.FuncDecl:
				if n.Name.Name == "exitReason" && strings.Contains(path, "tymux") {
					ast.Inspect(n.Body, func(b ast.Node) bool {
						if ret, ok := b.(*ast.ReturnStmt); ok && len(ret.Results) == 1 {
							record(path, ret.Results[0])
						}
						return true
					})
				}
			}
			return true
		})
		return nil
	})
	require.NoError(t, err)
	assert.Empty(t, unreadable, "pass a literal, or add a forwarding expression to forwardedExitReasons")
	for _, producer := range []string{"pty-eof", "operator-destroy", "reconcile-session-missing", "control-mode-%exit", "session-closed", "exited: code=7", "crash: process exited unexpectedly"} {
		assert.Contains(t, found, producer, "the scan no longer sees this producer")
	}
	for sample, path := range found {
		_, known := domain.LookupLifecycleExitReason(sample)
		assert.Truef(t, known, "raw exit reason %q (%s) is not mapped", sample, path)
	}
}

func calleeName(call *ast.CallExpr) string {
	switch fn := call.Fun.(type) {
	case *ast.SelectorExpr:
		return fn.Sel.Name
	case *ast.Ident:
		return fn.Name
	}
	return ""
}

// reasonSample turns a literal, "literal"+x or fmt.Sprintf("literal", ...) into
// an example of the string it produces.
func reasonSample(e ast.Expr) (string, bool) {
	switch e := e.(type) {
	case *ast.BasicLit:
		if e.Kind != token.STRING {
			return "", false
		}
		v, err := strconv.Unquote(e.Value)
		return v, err == nil
	case *ast.BinaryExpr:
		v, ok := reasonSample(e.X)
		return v + "x", ok
	case *ast.CallExpr:
		if calleeName(e) != "Sprintf" || len(e.Args) == 0 {
			return "", false
		}
		v, ok := reasonSample(e.Args[0])
		return strings.NewReplacer("%d", "7", "%s", "x", "%v", "x").Replace(v), ok
	}
	return "", false
}
