package services

import (
	"context"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/server/middleware"
	"github.com/tstapler/stapler-squad/server/services/internal/svctest"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/instance/fields"
	"github.com/tstapler/stapler-squad/session/writelease"
)

func gateOn(i *instance.Instance) { i.SetDialogGate(func() bool { return true }) }

// A listener without sign-in carries nothing that tells a browser from an agent.
func TestWriteToSession_should_HoldBackAnUnsignedCaller_When_ADialogMayBeWaiting(t *testing.T) {
	e := newSteerEnv(t)
	tgt := e.addSession("typed-visible", false, "", gateOn)
	write := func(ctx context.Context) error {
		_, err := e.fix.svc.WriteToSession(ctx, connect.NewRequest(&sessionv1.WriteToSessionRequest{
			SessionId: tgt.inst.Title, Input: "1", PressEnter: true,
		}))
		return err
	}

	require.ErrorIs(t, write(e.localCtx()), writelease.ErrDialogPending)
	assert.Empty(t, tgt.pm.writes())

	require.NoError(t, write(middleware.ContextWithOwnerSession(e.localCtx())))
	assert.NotEmpty(t, tgt.pm.writes())
}

func TestUpdateSessionSteer_should_HoldBackAnUnsignedCaller_When_ADialogMayBeWaiting(t *testing.T) {
	e := newSteerEnv(t)
	tgt := e.addSession("typed-backlog", true, instance.SessionRoleReview, gateOn)

	require.ErrorContains(t, e.steer(e.localCtx(), tgt.inst.Title, "1"), writelease.ErrDialogPending.Error())
	assert.Empty(t, tgt.pm.writes())

	require.NoError(t, e.steer(middleware.ContextWithOwnerSession(e.localCtx()), tgt.inst.Title, "1"))
	assert.NotEmpty(t, tgt.pm.writes())
}

func TestUpdateSessionSteer_should_HoldBackAnUnsignedCaller_When_TheAutonomousSessionMayHaveADialog(t *testing.T) {
	e := newSteerEnv(t)
	inst := instance.NewWithData(fields.Data{
		Title: "typed-autonomous", Path: "/tmp/test", Status: domain.Active, Program: "claude",
		Permissions: domain.GetManagedPermissions(), AutonomousMode: true,
		CreatedAt: time.Now(), UpdatedAt: time.Now(),
	})
	gateOn(inst)
	inst.SetControllerForTest(newRealControllerForTest(t, "typed-autonomous", true))
	svctest.AddInstanceToPoller(e.fix.poller, inst)

	require.ErrorIs(t, e.steer(e.localCtx(), inst.Title, "1"), writelease.ErrDialogPending)
	err := e.steer(middleware.ContextWithOwnerSession(e.localCtx()), inst.Title, "1")
	assert.NotErrorIs(t, err, writelease.ErrDialogPending)
}
