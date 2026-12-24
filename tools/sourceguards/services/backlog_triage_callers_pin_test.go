package servicesguards

import (
	"go/ast"
	"testing"

	"github.com/stretchr/testify/assert"
)

// The triage leaf exports these for BacklogService (and, for the hook, for tests).
// BacklogService promotes them, so any package holding one could call them: a new
// production caller must be reviewed and added here.
func TestTriageLeafSideEffectingExports_should_HaveOnlyThePinnedCallers(t *testing.T) {
	t.Parallel()
	got := map[string]int{}
	walkModuleFuncs(t, moduleRoot(t), func(rel string, fd *ast.FuncDecl) {
		ast.Inspect(fd.Body, func(n ast.Node) bool {
			if call, ok := n.(*ast.CallExpr); ok {
				if name := calledName(call); name == "RecordTriageSkip" || name == "SetTriageCompleteHook" {
					got[rel+" "+fd.Name.Name+" -> "+name]++
				}
			}
			return true
		})
	})
	assert.Equal(t, map[string]int{
		// Appends an activity note to the item.
		"server/services/backlogsvc/backlog_service_triage.go respawnTriage -> RecordTriageSkip":        1,
		"server/services/backlogsvc/backlog_service_triage.go skipTriageForNewItem -> RecordTriageSkip": 1,
		// SetTriageCompleteHook is a test seam: no production caller.
	}, got)
}
