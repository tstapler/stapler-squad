package github

import (
	"errors"
	"testing"

	"github.com/zalando/go-keyring"
)

func TestKeychain_should_FallBackToFile_When_KeyringUnavailable(t *testing.T) {
	keyring.MockInitWithError(errors.New("org.freedesktop.secrets was not provided by any .service files"))
	t.Cleanup(keyring.MockInit)
	t.Setenv("STAPLER_SQUAD_TEST_DIR", t.TempDir())

	if err := SetKeychainTokenForAccount("git.netflix.net", "octocat", GHCLIToken); err != nil {
		t.Fatalf("set with no keyring: %v", err)
	}
	if got := GetKeychainTokenForAccount("git.netflix.net", "octocat"); got != GHCLIToken {
		t.Fatalf("get = %q, want stored token", got)
	}
	if accts := ListKeychainAccounts(); len(accts) != 1 || accts[0].Username != "octocat" {
		t.Fatalf("accounts = %v", accts)
	}
	if err := DeleteKeychainTokenForAccount("git.netflix.net", "octocat"); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if got := GetKeychainTokenForAccount("git.netflix.net", "octocat"); got != "" {
		t.Fatalf("token survived delete: %q", got)
	}
}
