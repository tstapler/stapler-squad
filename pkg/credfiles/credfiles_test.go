package credfiles

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"testing"
)

var (
	// secret in any directory
	secretEverywhere = []string{
		".env", ".env.local", ".env.production.local", ".ENV", ".env~", ".env_local", ".env-local", "foo.env.bak", "prod.env",
		".env::$DATA", ".e\u200bnv", ".npmrc", ".npmrc.bak", ".NETRC ", "_netrc", ".git-credentials", "id_rsa", "id_rsa~",
		"id_rsa.bak", "id_rsa_work", "id_ed25519-old", "NPMRC~1", "ID_RSA~1", "ENV~1", "ENV~1.LOC", "server-private.pem",
	}
	// secret only under a dot-directory of home
	secretInHome = []string{
		".envrc", "credentials", "CREDENTIALS", "credentials.bak", "credentials~", "credentials.json", "kubeconfig",
		"kubeconfig-prod", "prod.kubeconfig", "server.pem", "tls.KEY", "bundle.p12", "CREDEN~1.JSO",
	}
	// ordinary names in a project
	plain = []string{
		"README.md", "id_rsa.pub", "credential.go", "main.go", "environment.ts", "keys", "PROGRA~1", ".env.example", ".env.sample",
		".env.template", ".env.example.bak", "ca.pem", "tls.key", "server.crt",
	}
)

func TestSecret_ShouldHideSecretsByNameAndNoOrdinaryProjectFiles(t *testing.T) {
	t.Parallel()
	for _, name := range secretEverywhere {
		for _, strict := range []bool{false, true} {
			if !Secret(name, strict) {
				t.Errorf("Secret(%q, strict=%v) = false, want true", name, strict)
			}
		}
	}
	for _, name := range secretInHome {
		if !Secret(name, true) {
			t.Errorf("Secret(%q, strict) = false, want true", name)
		}
		if Secret(name, false) && !Secret(name, true) {
			t.Errorf("Secret(%q) is secret in a project but not under home", name)
		}
	}
	for _, name := range []string{"credentials", ".envrc", "kubeconfig", "ca.pem", "tls.key", "credentials.json"} {
		if Secret(name, false) {
			t.Errorf("Secret(%q, project) = true, want false", name)
		}
	}
	for _, name := range plain {
		if Secret(name, true) && name != "ca.pem" && name != "tls.key" && name != "server.crt" {
			t.Errorf("Secret(%q, strict) = true, want false", name)
		}
		if Secret(name, false) {
			t.Errorf("Secret(%q, project) = true, want false", name)
		}
	}
}

// What a listing hides is what a path is refused for: both judge every component alike.
func TestSecretPath_ShouldJudgeEveryComponentLikeAListingDoes(t *testing.T) {
	t.Parallel()
	if !SecretPath([]string{"home", ".config", "credentials", "store.go"}, true) {
		t.Error("a file below a hidden directory must be refused")
	}
	if SecretPath([]string{"project", "pkg", "credentials", "store.go"}, false) {
		t.Error("a directory named credentials is ordinary in a project")
	}
	for _, name := range append(append([]string{}, secretEverywhere...), secretInHome...) {
		if Secret(name, true) != SecretPath([]string{"x", name, "f"}, true) {
			t.Errorf("%q: listing and path disagree", name)
		}
	}
}

func treeWithFiles(t *testing.T, root string, n int) {
	t.Helper()
	if err := os.MkdirAll(root, 0o750); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < n; i++ {
		if err := os.WriteFile(filepath.Join(root, "f"+strconv.Itoa(i)), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// Hard links are found whatever the size or depth of the directory they lead into.
func TestFiles_ShouldFindHardLinksToFilesWithoutALimit(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	big, deep := filepath.Join(base, "big"), filepath.Join(base, "deep")
	treeWithFiles(t, big, 5200)
	deepDir := filepath.Join(deep, "a", "b", "c", "d", "e", "f", "g", "h", "i")
	if err := os.MkdirAll(deepDir, 0o750); err != nil {
		t.Fatal(err)
	}
	for src, link := range map[string]string{
		filepath.Join(big, "f5199"):        filepath.Join(base, "link-last"),
		filepath.Join(deepDir, "deep.key"): filepath.Join(base, "link-deep"),
		filepath.Join(big, "f0"):           filepath.Join(base, "link-first"),
	} {
		if filepath.Base(src) == "deep.key" {
			if err := os.WriteFile(src, []byte("x"), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.Link(src, link); err != nil {
			t.Skip("hard links unavailable:", err)
		}
	}
	files := NewFiles([]string{big, deep})
	for _, name := range []string{"link-last", "link-deep", "link-first"} {
		fi, err := os.Stat(filepath.Join(base, name))
		if err != nil {
			t.Fatal(err)
		}
		if !files.Has(fi) {
			t.Errorf("%s: a hard link to a credential file was not found", name)
		}
	}
	other := filepath.Join(base, "other")
	if err := os.WriteFile(other, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	fi, _ := os.Stat(other)
	if files.Has(fi) {
		t.Error("an unrelated file was found")
	}
}

// Only a file with another name can be a hard link; the directories are not read for any other.
func TestFiles_ShouldNotReadTheDirectoriesForAFileWithOneName(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("link counts are not read on Windows")
	}
	dir := filepath.Join(t.TempDir(), "cred")
	treeWithFiles(t, dir, 3)
	files := NewFiles([]string{dir})
	fi, err := os.Stat(filepath.Join(dir, "f0"))
	if err != nil {
		t.Fatal(err)
	}
	if files.Has(fi) {
		t.Error("a file with one name is not a hard link to anything")
	}
	if files.walked.Load() {
		t.Error("the directories were read")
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
	state := filepath.Join(home, ".stapler-squad", "config.json")
	if err := os.MkdirAll(filepath.Dir(state), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(state, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	stateLink := filepath.Join(home, "state-copy.json")
	if err := os.Link(state, stateLink); err != nil {
		t.Skip("hard links unavailable:", err)
	}
	set := Load(home)
	for path, want := range map[string]bool{token: true, hard: true, other: false, filepath.Join(home, ".aws"): true, stateLink: true} {
		fi, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if got := set.Has(fi); got != want {
			t.Errorf("Has(%s) = %v, want %v", path, got, want)
		}
	}
	if !set.Covers(token) || set.Covers(other) || !set.Covers(state) {
		t.Error("Covers must say what lies below a credential location, and only that")
	}
}

func BenchmarkFiles_FirstHasOver20kFiles(b *testing.B) {
	base := b.TempDir()
	for d := 0; d < 20; d++ {
		dir := filepath.Join(base, "profile", fmt.Sprintf("d%d", d))
		if err := os.MkdirAll(dir, 0o750); err != nil {
			b.Fatal(err)
		}
		for i := 0; i < 1000; i++ {
			if err := os.WriteFile(filepath.Join(dir, "f"+strconv.Itoa(i)), nil, 0o600); err != nil {
				b.Fatal(err)
			}
		}
	}
	link := filepath.Join(base, "link")
	if err := os.Link(filepath.Join(base, "profile", "d0", "f0"), link); err != nil {
		b.Skip(err)
	}
	fi, _ := os.Stat(link)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		NewFiles([]string{filepath.Join(base, "profile")}).Has(fi)
	}
}
