package servicesguards

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// T-MX-08: every producer that can emit a FAILURE for a hidden session is
// enumerated here with the test that proves its delivery through the gate. A
// named test that no longer exists fails the guard.
func TestHiddenFailureProducers_ShouldEachHaveTest_WhenTableEnumerated(t *testing.T) {
	producers := []struct {
		name string
		test string // proves delivery
	}{
		{name: "hook Stop task_failed (main agent)",
			test: "TestHookEvents_ShouldYieldZeroRowsForHiddenPostToolErrorAndOneFailureForMainStop_WhenGateOn"},
		{name: "autonomous driver 'Autonomous fix stuck'",
			test: "TestAutonomous_ShouldDeliverStuckFailureAndDropCompleteInfo_WhenHiddenAndGateOn"},
		{name: "rate-limit recovery failure",
			test: "TestHiddenSessionEvents_ShouldDeliverOnlyRecoveryFailure_WhenGateOn"},
		{name: "capacity guardrail hard stop",
			test: "TestCapacityGuardrailStop_ShouldDeliverForHiddenSession_WhenGateOn"},
		{name: "PermanentlyFailed ERROR",
			test: "TestPermanentlyFailed_ShouldDeliverOneErrorAndResolveHidden_WhenItemIDEqualsUUID"},
		{name: "session crash FAILURE",
			test: "TestHiddenCrash_ShouldDeliverFailureThroughTheGate_WhenGateOn"},
	}

	have := map[string]bool{}
	fset := token.NewFileSet()
	require.NoError(t, filepath.WalkDir(".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, "_test.go") {
			return err
		}
		f, perr := parser.ParseFile(fset, path, nil, 0)
		if perr != nil {
			return perr
		}
		for _, decl := range f.Decls {
			if fn, ok := decl.(*ast.FuncDecl); ok && fn.Recv == nil && strings.HasPrefix(fn.Name.Name, "Test") {
				have[fn.Name.Name] = true
			}
		}
		return nil
	}))

	for _, p := range producers {
		assert.True(t, have[p.test], "%s: test %q not found in server/services", p.name, p.test)
	}
}
