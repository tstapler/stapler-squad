package auth

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSessionManager_should_ReportRevocations_When_SessionsAreEnded(t *testing.T) {
	t.Parallel()
	sm := NewSessionManager(filepath.Join(t.TempDir(), "s.json"))
	t.Cleanup(sm.Close)
	first, err := sm.CreateAuthSession(SessionMethodPasskey)
	require.NoError(t, err)
	second, err := sm.CreateAuthSession(SessionMethodPasskey)
	require.NoError(t, err)
	firstRef, _, ok := sm.SessionRef(first)
	require.True(t, ok)
	secondRef, _, ok := sm.SessionRef(second)
	require.True(t, ok)
	live := map[string]bool{firstRef: true, secondRef: true}
	sm.OnRevoke(func(match func(ref, rpID string) bool) {
		for ref := range live {
			if match(ref, "") {
				delete(live, ref)
			}
		}
	})

	sm.RevokeAuthSession(first)
	assert.Equal(t, map[string]bool{secondRef: true}, live)

	sm.RevokeAllSessions()
	assert.Empty(t, live)
}
