package main

import (
	_ "embed"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-webauthn/webauthn/webauthn"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tstapler/stapler-squad/config"
	serverauth "github.com/tstapler/stapler-squad/server/auth"
	"github.com/tstapler/stapler-squad/testutil/srctext"
)

//go:embed main.go
var mainSource string

// The remote-auth setup and print-qr-codes have no test seam, so this holds their gate calls.
func TestMain_should_KeepItsSetupTokenGateWiring(t *testing.T) {
	t.Parallel()
	for _, call := range []string{
		"setupMgr := newRemoteSetupManager(store)",
		"checkSetupTokenUsable(store, passkeyProxyEnabled(config.LoadConfig()))",
	} {
		assert.Equal(t, 1, strings.Count(srctext.Uncommented(mainSource), call), call)
	}
}

func setFlag(t *testing.T, name string, on bool) {
	t.Helper()
	cfg := config.LoadConfig()
	cfg.FeatureFlags = map[string]bool{name: on}
	require.NoError(t, config.SaveConfig(cfg))
}

func TestSharedAuthSessions_should_HashTokens_When_TheFlagIsOn(t *testing.T) {
	t.Setenv("STAPLER_SQUAD_TEST_DIR", t.TempDir())
	for name, on := range map[string]bool{"off": false, "on": true} {
		setFlag(t, config.FlagSessionTokenHashing, on)
		dir := t.TempDir()
		sm := newAuthSessions(dir)
		t.Cleanup(sm.Close)

		token, err := sm.CreateAuthSession(serverauth.SessionMethodPasskey)
		require.NoError(t, err)

		data, err := os.ReadFile(filepath.Join(dir, "auth-sessions.json"))
		require.NoError(t, err)
		if on {
			assert.NotContains(t, string(data), token, name)
		} else {
			assert.Contains(t, string(data), token, name)
		}
	}
}

func TestSetupTokenGate_should_RefuseAFileToken_When_TheFlagIsOnAndAPasskeyExists(t *testing.T) {
	t.Setenv("STAPLER_SQUAD_TEST_DIR", t.TempDir())
	store, err := serverauth.NewCredentialStoreAt(filepath.Join(t.TempDir(), "passkeys.json"))
	require.NoError(t, err)
	path := filepath.Join(t.TempDir(), "setup-token.json")
	token, err := serverauth.NewSetupManager().GenerateToFile(path)
	require.NoError(t, err)
	mgr := newRemoteSetupManager(store)
	require.NoError(t, mgr.LoadFromFile(path))

	setFlag(t, config.FlagSetupTokenBootstrap, true)
	assert.True(t, mgr.IsValid(token), "no passkey yet")
	assert.NoError(t, checkSetupTokenUsable(store, false))

	require.NoError(t, store.AddCredential(webauthn.Credential{ID: []byte("k")}, "laptop", ""))
	assert.False(t, mgr.IsValid(token))
	assert.Error(t, checkSetupTokenUsable(store, false))

	setFlag(t, config.FlagSetupTokenBootstrap, false)
	assert.True(t, mgr.IsValid(token))
	assert.NoError(t, checkSetupTokenUsable(store, false))
}
