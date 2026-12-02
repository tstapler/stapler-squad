package credfiles

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestSecretName_ShouldMatchCredentialNamesAndTheirVariants(t *testing.T) {
	t.Parallel()
	secret := []string{
		".npmrc", ".NPMRC", ".netrc ", ".envrc", "credentials", "credentials.json", "id_rsa", "id_rsa.bak", "id_rsa_work",
		"id_ed25519-old", "server.pem", "tls.KEY", "bundle.p12", "kubeconfig", "kubeconfig-prod", "prod.kubeconfig",
		".env", ".env.local", "prod.env", ".env::$DATA", ".e\u200bnv", "NPMRC~1", "ID_RSA~1", "ENV~1", "ENV~1.LOC",
		"CREDEN~1.JSO",
	}
	for _, name := range secret {
		if !SecretName([]string{"project", name}) {
			t.Errorf("SecretName(%q) = false, want true", name)
		}
	}
	plain := []string{"README.md", "id_rsa.pub", "credentials_test.go", "credential.go", "main.go", "environment.ts", "keys", "PROGRA~1"}
	for _, name := range plain {
		if SecretName([]string{"project", name}) {
			t.Errorf("SecretName(%q) = true, want false", name)
		}
	}
	if !SecretName([]string{".env", "inner.txt"}) {
		t.Error("an environment file anywhere along the path counts")
	}
	if SecretName([]string{"id_rsa", "inner.txt"}) {
		t.Error("a credential file name counts only at the end of the path")
	}
}

// One large directory must not use up the budget of the ones after it, and its shallow
// files come before its deep ones.
func TestWalk_ShouldGiveEachRootItsOwnBudgetAndReadShallowFilesFirst(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	big, small := filepath.Join(base, "big"), filepath.Join(base, "small")
	for _, d := range []string{filepath.Join(big, "profile", "cache"), small} {
		if err := os.MkdirAll(d, 0o750); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(big, "top.db"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 5200; i++ {
		if err := os.WriteFile(filepath.Join(big, "profile", "cache", fmt.Sprintf("f%d", i)), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(small, "keyring"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}

	got := Walk([]string{big, small}, DefaultWalk)
	has := func(path string) bool {
		want, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		for _, fi := range got {
			if os.SameFile(fi, want) {
				return true
			}
		}
		return false
	}
	if !has(filepath.Join(small, "keyring")) {
		t.Error("the file of the second directory was starved by the first")
	}
	if !has(filepath.Join(big, "top.db")) {
		t.Error("a shallow file of a large directory was left out for deep ones")
	}
	if len(got) > 2*DefaultWalk.PerDir {
		t.Errorf("walked %d files, want at most %d per directory", len(got), DefaultWalk.PerDir)
	}
}

func TestSet_ShouldRecogniseLocationsAndFilesBelowThemUnderAnyName(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	token := filepath.Join(home, ".aws", "sso", "cache", "t.json")
	if err := os.MkdirAll(filepath.Dir(token), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(token, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	hard := filepath.Join(home, "copy.json")
	if err := os.Link(token, hard); err != nil {
		t.Skip("hard links unavailable:", err)
	}
	other := filepath.Join(home, "other.json")
	if err := os.WriteFile(other, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	set := Load(home)
	for path, want := range map[string]bool{token: true, hard: true, other: false, filepath.Join(home, ".aws"): true} {
		fi, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if got := set.Has(fi); got != want {
			t.Errorf("Has(%s) = %v, want %v", path, got, want)
		}
	}
}
