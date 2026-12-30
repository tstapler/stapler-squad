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
	out := []string{}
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

func TestRegister_should_CapTheNumberOfDevices(t *testing.T) {
	t.Parallel()
	ps := NewPushService(t.TempDir())
	ps.SetChecks(flagOn)
	for i := range maxSubscriptions {
		_, err := ps.Register(sub(string(rune('a'+i))), Registration{SessionRef: "s"})
		require.NoError(t, err)
	}
	_, err := ps.Register(sub("one-more"), Registration{SessionRef: "s"})
	assert.ErrorIs(t, err, errTooManySubscriptions)
	_, err = ps.Register(sub("a"), Registration{SessionRef: "s2"})
	assert.NoError(t, err, "a known device can always re-register")
}
