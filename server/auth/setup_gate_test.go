package auth

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSetupManager_should_RefuseAFileToken_When_TheGateSaysNo(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "setup-token.json")
	token, err := NewSetupManager().GenerateToFile(path)
	require.NoError(t, err)

	allowed := false
	s := NewSetupManager()
	s.SetFileTokenGate(func() bool { return allowed })
	require.NoError(t, s.LoadFromFile(path))

	assert.False(t, s.IsValid(token))
	assert.False(t, s.IsActive())
	assert.False(t, s.Consume(token))

	allowed = true
	assert.True(t, s.IsActive())
	assert.True(t, s.IsValid(token), "a refused Consume must not burn the token")
	assert.True(t, s.Consume(token))
}

func TestSetupManager_should_HonourAServerToken_When_TheFileGateSaysNo(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "setup-token.json")
	_, err := NewSetupManager().GenerateToFile(path)
	require.NoError(t, err)
	s := NewSetupManager()
	s.SetFileTokenGate(func() bool { return false })
	require.NoError(t, s.LoadFromFile(path))

	token, err := s.Init()
	require.NoError(t, err)

	assert.True(t, s.IsValid(token))
	assert.True(t, s.Consume(token))
}

func TestCredentialStore_should_LoadEmpty_When_ItsDirectoryIsMissing(t *testing.T) {
	t.Parallel()
	store, err := NewCredentialStoreAt(filepath.Join(t.TempDir(), "absent", "passkeys.json"))
	require.NoError(t, err)
	assert.False(t, store.HasCredentials())
}

func TestSetupManager_should_NotAskTheGate_When_TheTokenHasExpired(t *testing.T) {
	t.Parallel()
	s := NewSetupManager()
	asked := 0
	s.SetFileTokenGate(func() bool { asked++; return true })
	s.loadRecord(setupTokenRecord{Token: "tok", ExpiresAt: time.Now().Add(-time.Minute)})

	assert.False(t, s.IsActive())
	assert.False(t, s.IsValid("tok"))
	assert.False(t, s.Consume("tok"))
	assert.Zero(t, asked)
}

func TestBeginRegistration_should_Return401_When_TheFileTokenIsRefused(t *testing.T) {
	t.Parallel()
	sessions := openSessions(t, "")
	store, err := NewCredentialStoreAt(filepath.Join(t.TempDir(), "passkeys.json"))
	require.NoError(t, err)
	wa, err := NewHandler([]string{"localhost"}, []string{"https://localhost:8444"}, store, sessions, nil)
	require.NoError(t, err)
	allowed := false
	setup := NewSetupManager()
	setup.SetFileTokenGate(func() bool { return allowed })
	setup.loadRecord(setupTokenRecord{Token: "tok", ExpiresAt: time.Now().Add(time.Hour)})
	mux := http.NewServeMux()
	RegisterRoutes(mux, wa, sessions, store, setup, nil, "", "", 0)

	begin := func() int {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "https://localhost:8444/auth/register/begin?setup_token=tok", nil)
		mux.ServeHTTP(rec, req)
		return rec.Code
	}

	assert.Equal(t, http.StatusUnauthorized, begin())
	allowed = true
	assert.Equal(t, http.StatusOK, begin())
}
