package daemon

import (
	_ "embed"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/tstapler/stapler-squad/testutil/srctext"
)

//go:embed daemon.go
var daemonSource string

// RunDaemon has no test seam, so this holds the calls its behaviour depends on.
func TestRunDaemon_should_KeepItsWriteGateWiring(t *testing.T) {
	t.Parallel()
	for call, times := range map[string]int{
		"assumeAutoYes(instance, config.FlagOn(config.FlagPaneWriteGate))": 2,
		"autoAccept(instance, autoYesPolicy{":                              1,
		"gateOn: config.FlagOn(config.FlagPaneWriteGate)":                  1,
		"autoYesEnabled(repo, instance.Title":                              1,
		"approvalWaiting(pendingApprovalsPath()":                           1,
	} {
		assert.Equal(t, times, strings.Count(srctext.Uncommented(daemonSource), call), call)
	}
}
