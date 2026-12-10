package github

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/zalando/go-keyring"
)

func stubGHAuthToken(t *testing.T, tok string, err error) {
	t.Helper()
	prev := ghAuthTokenFn
	ghAuthTokenFn = func(context.Context, string) (string, error) { return tok, err }
	t.Cleanup(func() { ghAuthTokenFn = prev })
}

func TestGetKeychainToken_should_ResolveRealToken_When_AccountIsDelegated(t *testing.T) {
	keyring.MockInit()
	if err := SetKeychainTokenForAccount("github.com", "octocat", GHCLIToken); err != nil {
		t.Fatal(err)
	}
	stubGHAuthToken(t, "gho_real", nil)

	if got := GetKeychainTokenForHost("github.com"); got != "gho_real" {
		t.Errorf("GetKeychainTokenForHost = %q, want resolved real token", got)
	}
	if got := GetKeychainToken(); got != "gho_real" {
		t.Errorf("GetKeychainToken = %q, want resolved real token", got)
	}
	if got := rawKeychainTokenForHost("github.com"); got != GHCLIToken {
		t.Errorf("rawKeychainTokenForHost = %q, ghHTTPClient path must still see the marker", got)
	}
}

func TestGetKeychainToken_should_NeverReturnMarker_When_GHCannotProvideToken(t *testing.T) {
	keyring.MockInit()
	if err := SetKeychainTokenForAccount("github.com", "octocat", GHCLIToken); err != nil {
		t.Fatal(err)
	}
	stubGHAuthToken(t, "", errors.New("managed gh build"))

	if got := GetKeychainTokenForHost("github.com"); got != "" {
		t.Errorf("GetKeychainTokenForHost = %q, want empty", got)
	}
	if got := GetKeychainToken(); got != "" {
		t.Errorf("GetKeychainToken = %q, want empty", got)
	}
}

func TestKeyringGet_should_PreferFresherFileEntry_When_KeyringHoldsOldValue(t *testing.T) {
	keyring.MockInit()
	t.Setenv("STAPLER_SQUAD_TEST_DIR", t.TempDir())
	if err := keyring.Set("svc", "k", "old"); err != nil {
		t.Fatal(err)
	}
	if err := fileStoreSet("svc", "k", "new"); err != nil {
		t.Fatal(err)
	}
	if got, _ := keyringGet("svc", "k"); got != "new" {
		t.Fatalf("got %q, want fresher file value", got)
	}
	if err := keyringSet("svc", "k", "newest"); err != nil {
		t.Fatal(err)
	}
	if got, _ := keyringGet("svc", "k"); got != "newest" {
		t.Fatalf("got %q, want keyring value after successful set cleared the file", got)
	}
}

func TestKeyringSet_should_NotWritePlaintext_When_KeyringFailsForOtherReason(t *testing.T) {
	keyring.MockInitWithError(errors.New("keychain is locked"))
	t.Cleanup(keyring.MockInit)
	t.Setenv("STAPLER_SQUAD_TEST_DIR", t.TempDir())
	if err := keyringSet("svc", "k", "secret"); err == nil {
		t.Fatal("want error, got silent success")
	}
	if _, err := fileStoreGet("svc", "k"); err == nil {
		t.Fatal("secret was written to the plaintext file")
	}
}

func TestGetAllKeychainTokens_should_KeepEveryDelegatedAccount(t *testing.T) {
	keyring.MockInit()
	for _, u := range []string{"alice", "bob"} {
		if err := SetKeychainTokenForAccount("ghe.example.com", u, GHCLIToken); err != nil {
			t.Fatal(err)
		}
	}
	if err := SetKeychainTokenForAccount("github.com", "carol", GHCLIToken); err != nil {
		t.Fatal(err)
	}
	if got := len(GetAllKeychainTokens()); got != 3 {
		t.Fatalf("GetAllKeychainTokens = %d accounts, want 3", got)
	}
	if got := len(collectAllTokens()); got != 3 {
		t.Fatalf("collectAllTokens = %d accounts, want 3", got)
	}
}

func TestKeyringDelete_should_Succeed_When_FileEntryRemovedButKeyringFails(t *testing.T) {
	keyring.MockInitWithError(errors.New("no secret service"))
	t.Cleanup(keyring.MockInit)
	t.Setenv("STAPLER_SQUAD_TEST_DIR", t.TempDir())
	if err := fileStoreSet("svc", "k", "v"); err != nil {
		t.Fatal(err)
	}
	if err := keyringDelete("svc", "k"); err != nil {
		t.Fatalf("keyringDelete = %v, want nil after file delete", err)
	}
}

func TestWriteKeychainFile_should_TightenLoosePermissions_When_FileExists(t *testing.T) {
	t.Setenv("STAPLER_SQUAD_TEST_DIR", t.TempDir())
	if err := writeKeychainFile(map[string]string{"a": "b"}); err != nil {
		t.Fatal(err)
	}
	path, _ := keychainFilePath()
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := writeKeychainFile(map[string]string{"a": "c"}); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o600 {
		t.Errorf("mode = %v, want 0600", fi.Mode().Perm())
	}
}
