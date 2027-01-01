package push

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type revokerStub struct {
	fn func(match func(ref, rpID string) bool)
}

func (r *revokerStub) SessionRef(string) (string, string, bool) { return "", "", false }
func (r *revokerStub) OnRevoke(fn func(match func(ref, rpID string) bool)) {
	r.fn = fn
}

func sub(endpoint string) PushSubscription {
	s := PushSubscription{Endpoint: "https://fcm.googleapis.com/" + endpoint}
	s.Keys.P256dh, s.Keys.Auth = "k", "a"
	return s
}

func endpoints(subs []PushSubscription) []string {
	out := make([]string, 0, len(subs))
	for _, s := range subs {
		out = append(out, s.Endpoint[len("https://fcm.googleapis.com/"):])
	}
	return out
}

func TestRecipients_should_DropASubscription_When_ItsSignInIsRevoked(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	ps := NewPushService(dir)
	ps.SetChecks(flagOn)
	reg := &revokerStub{}
	ps.BindSessions(reg)
	for name, from := range map[string]Registration{
		"phone":   {SessionRef: "s1"},
		"laptop":  {SessionRef: "s2"},
		"desktop": {Local: true},
	} {
		_, err := ps.Register(sub(name), from)
		require.NoError(t, err)
	}

	reg.fn(func(ref, _ string) bool { return ref == "s1" })

	assert.ElementsMatch(t, []string{"laptop", "desktop"}, endpoints(ps.recipients()))
	reloaded := NewPushService(dir)
	reloaded.SetChecks(flagOn)
	assert.ElementsMatch(t, []string{"laptop", "desktop"}, endpoints(reloaded.recipients()), "removal is persisted")
}

func TestRecipients_should_SkipUnboundRows_When_AListenerRequiresSignIn(t *testing.T) {
	t.Parallel()
	ps := NewPushService(t.TempDir())
	ps.SetChecks(flagOn)
	_, err := ps.Register(sub("old"), Registration{})
	require.NoError(t, err)
	_, err = ps.Register(sub("bound"), Registration{SessionRef: "s1"})
	require.NoError(t, err)
	assert.ElementsMatch(t, []string{"old", "bound"}, endpoints(ps.recipients()))

	ps.RequireSignedInSubscriptions()

	assert.Equal(t, []string{"bound"}, endpoints(ps.recipients()))
}

func fillDevices(t *testing.T, ps *PushService, from Registration) {
	t.Helper()
	for i := range maxSubscriptions {
		_, err := ps.Register(sub(string(rune('a'+i))), from)
		require.NoError(t, err)
	}
}

func TestRegister_should_CapTheNumberOfDevices(t *testing.T) {
	t.Parallel()
	ps := NewPushService(t.TempDir())
	ps.SetChecks(flagOn)
	fillDevices(t, ps, Registration{SessionRef: "s"})

	for name, from := range map[string]Registration{"local": {Local: true}, "unbound": {}} {
		_, err := ps.Register(sub(name), from)
		assert.ErrorIs(t, err, errTooManySubscriptions, "an unsigned %s caller cannot push out a signed-in device", name)
	}
	_, err := ps.Register(sub("a"), Registration{SessionRef: "s2"})
	assert.NoError(t, err, "a known device can always re-register")
}

func TestRegister_should_ReplaceTheOldestDevice_When_TheCapIsFullAndTheNewOneIsSignedIn(t *testing.T) {
	t.Parallel()
	ps := NewPushService(t.TempDir())
	ps.SetChecks(flagOn)
	fillDevices(t, ps, Registration{SessionRef: "s"})

	_, err := ps.Register(sub("new-phone"), Registration{SessionRef: "s2"})

	require.NoError(t, err)
	got := endpoints(ps.recipients())
	assert.Len(t, got, maxSubscriptions)
	assert.Contains(t, got, "new-phone")
	assert.NotContains(t, got, "a", "the oldest registration makes room")
}

func TestRegister_should_NotReviveASubscription_When_ARevokedDeviceResubscribesUnsigned(t *testing.T) {
	t.Parallel()
	ps := NewPushService(t.TempDir())
	ps.SetChecks(flagOn)
	reg := &revokerStub{}
	ps.BindSessions(reg)
	_, err := ps.Register(sub("phone"), Registration{SessionRef: "s1"})
	require.NoError(t, err)
	reg.fn(func(ref, _ string) bool { return ref == "s1" })

	_, err = ps.Register(sub("phone"), Registration{Local: true})
	require.NoError(t, err)
	assert.Empty(t, ps.recipients())

	_, err = ps.Register(sub("phone"), Registration{SessionRef: "s2"})
	require.NoError(t, err)
	assert.Equal(t, []string{"phone"}, endpoints(ps.recipients()), "signing in again restores it")
}

func TestRegister_should_KeepTheSignInBinding_When_ADeviceResubscribesUnsigned(t *testing.T) {
	t.Parallel()
	ps := NewPushService(t.TempDir())
	ps.SetChecks(flagOn)
	reg := &revokerStub{}
	ps.BindSessions(reg)
	_, err := ps.Register(sub("phone"), Registration{SessionRef: "s1"})
	require.NoError(t, err)
	_, err = ps.Register(sub("phone"), Registration{Local: true})
	require.NoError(t, err)

	reg.fn(func(ref, _ string) bool { return ref == "s1" })

	assert.Empty(t, ps.recipients())
}

// A sign-in can end between reading the cookie and storing the row.
func TestRegister_should_RefuseASubscription_When_ItsSignInEndedMeanwhile(t *testing.T) {
	t.Parallel()
	ps := NewPushService(t.TempDir())
	ps.SetChecks(flagOn)
	_, err := ps.Register(sub("late"), Registration{SessionRef: "gone", StillSignedIn: func() bool { return false }})
	require.Error(t, err)
	assert.Empty(t, ps.recipients())

	off := NewPushService(t.TempDir())
	_, err = off.Register(sub("late"), Registration{SessionRef: "gone", StillSignedIn: func() bool { return false }})
	require.NoError(t, err)
	off.SetChecks(flagOn)
	assert.Empty(t, off.recipients(), "kept as revoked for when the checks come on")
}
