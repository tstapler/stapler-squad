package auth

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func openSessions(t *testing.T, path string, opts ...SessionManagerOption) *SessionManager {
	t.Helper()
	sm := NewSessionManager(path, opts...)
	t.Cleanup(sm.Close)
	return sm
}

func newSessionIn(t *testing.T, sm *SessionManager) string {
	t.Helper()
	token, err := sm.CreateAuthSession(SessionMethodPasskey)
	require.NoError(t, err)
	return token
}

func readSessionsFile(t *testing.T, path string) (string, persistedSessions) {
	t.Helper()
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	var p persistedSessions
	require.NoError(t, json.Unmarshal(data, &p))
	return string(data), p
}

func TestSessionHashing_should_KeepTheTokenOffDisk_When_On(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "s.json")
	sm := openSessions(t, path, WithTokenHashing(true))
	token := newSessionIn(t, sm)

	raw, p := readSessionsFile(t, path)
	assert.NotContains(t, raw, token)
	assert.Empty(t, p.Sessions, "an older binary reads this key")
	require.Len(t, p.Hashed, 1)

	reloaded := openSessions(t, path, WithTokenHashing(true))
	assert.True(t, reloaded.ValidateAuthSession(token))
	assert.False(t, reloaded.ValidateAuthSession(p.Hashed[0].TokenHash), "the stored hash is not a credential")

	reloaded.RevokeAuthSession(token)
	assert.False(t, openSessions(t, path, WithTokenHashing(true)).ValidateAuthSession(token))
}

func TestSessionHashing_should_DropRawSessionsFromDisk_When_TurnedOn(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "s.json")
	token := newSessionIn(t, openSessions(t, path))
	raw, _ := readSessionsFile(t, path)
	require.Contains(t, raw, token, "off keeps the format older binaries read")

	sm := openSessions(t, path, WithTokenHashing(true))

	assert.False(t, sm.ValidateAuthSession(token))
	raw, _ = readSessionsFile(t, path)
	assert.NotContains(t, raw, token, "removed at load, not at the next sign-in")
}

func TestSessionHashing_should_KeepHashedSessions_When_TurnedOffAgain(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "s.json")
	hashed := newSessionIn(t, openSessions(t, path, WithTokenHashing(true)))

	off := openSessions(t, path)
	rawToken := newSessionIn(t, off)

	assert.True(t, off.ValidateAuthSession(hashed))
	raw, p := readSessionsFile(t, path)
	assert.NotContains(t, raw, hashed)
	require.Len(t, p.Sessions, 1)
	assert.Equal(t, rawToken, p.Sessions[0].Token)
	require.Len(t, p.Hashed, 1)
}

func TestSessionHashing_should_RefuseAnEmptyToken_When_ARecordHasNoKey(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "s.json")
	later := time.Now().Add(time.Hour).Format(time.RFC3339)
	require.NoError(t, os.WriteFile(path, []byte(`{"sessions":[{"expires_at":"`+later+
		`"}],"hashed_sessions":[{"expires_at":"`+later+`"}]}`), 0o600))

	sm := openSessions(t, path)

	assert.False(t, sm.ValidateAuthSession(""))
	assert.Empty(t, sm.authSessions)
}

func TestSessionHashing_should_RevokeDroppedSessions_When_AListenerRegisters(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "s.json")
	raw := newSessionIn(t, openSessions(t, path))
	kept := newSessionIn(t, openSessions(t, filepath.Join(t.TempDir(), "other.json")))

	var matched []bool
	openSessions(t, path, WithTokenHashing(true)).OnRevoke(func(match func(ref, rpID string) bool) {
		matched = append(matched, match(sessionRef(raw), ""), match(sessionRef(kept), ""))
	})

	assert.Equal(t, []bool{true, false}, matched)
}

func TestSessionHashing_should_ReportNothing_When_NothingWasDropped(t *testing.T) {
	t.Parallel()
	openSessions(t, filepath.Join(t.TempDir(), "s.json"), WithTokenHashing(true)).
		OnRevoke(func(func(ref, rpID string) bool) { t.Error("no session was dropped") })
}
