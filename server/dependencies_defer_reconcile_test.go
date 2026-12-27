package server

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/instance/fields"
)

func TestDeferToReconcile_should_BeTrueOnlyForStatusesWithNoActiveEdge(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		status domain.Status
		want   bool
	}{
		{domain.PermanentlyFailed, true},
		{domain.Failed, true},
		{domain.Stopped, false},
		{domain.Active, false},
		{domain.Paused, false},
	} {
		inst, err := instance.NewInstance(instance.InstanceOptions{Title: "t", Path: t.TempDir(), Program: "claude"})
		if err != nil {
			t.Fatal(err)
		}
		inst.ForceStatus(tc.status)
		assert.Equal(t, tc.want, deferToReconcile(inst), tc.status.String())
	}
}

func TestShouldBootStart(t *testing.T) {
	t.Parallel()
	now := time.Now()
	started := instance.NewStartedInstanceForTest(t, "boot-started", nil)

	assert.True(t, shouldBootStart(instance.NewWithData(fields.Data{Status: domain.Active})), "unstarted active instance boots")
	assert.False(t, shouldBootStart(nil))
	assert.False(t, shouldBootStart(started), "a client's lazy restore may have started it during the boot stagger")
	assert.False(t, shouldBootStart(instance.NewWithData(fields.Data{Status: domain.Active, ArchivedAt: &now})), "archived is never auto-started")
	assert.False(t, shouldBootStart(instance.NewWithData(fields.Data{Status: domain.Failed})), "failed is left to reconcile")
}
