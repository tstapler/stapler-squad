package credfiles

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"testing"
	"time"
)

// secretEverywhere are secret in any directory.
func secretEverywhere() []string {
	return []string{
		".env", ".env.local", ".env.production.local", ".ENV", ".env~", ".env_local", ".env-local", "foo.env.bak", "prod.env",
		".env::$DATA", ".e\u200bnv", ".npmrc", ".npmrc.bak", ".NETRC ", "_netrc", ".git-credentials", "id_rsa", "id_rsa~",
		"id_rsa.bak", "id_rsa_work", "id_ed25519-old", "NPMRC~1", "ID_RSA~1", "ENV~1", "ENV~1.LOC", "server-private.pem",
	}
}

// secretInCredentialDirs are secret only under a credential dot-directory of home.
func secretInCredentialDirs() []string {
	return []string{
		".envrc", "credentials", "CREDENTIALS", "credentials.bak", "credentials~", "credentials.json", "kubeconfig",
		"kubeconfig-prod", "prod.kubeconfig", "server.pem", "tls.KEY", "bundle.p12", "CREDEN~1.JSO",
	}
}

func plainNames() []string {
	return []string{
		"README.md", "id_rsa.pub", "credential.go", "main.go", "environment.ts", "keys", "PROGRA~1", ".env.example", ".env.sample",
		".env.template", ".env.example.bak",
	}
}

func TestSecret_ShouldHideSecretsByNameAndNoOrdinaryProjectFiles(t *testing.T) {
	t.Parallel()
	for _, name := range secretEverywhere() {
		for _, strict := range []bool{false, true} {
			if !Secret(name, strict) {
				t.Errorf("Secret(%q, strict=%v) = false, want true", name, strict)
			}
		}
	}
	for _, name := range secretInCredentialDirs() {
		if !Secret(name, true) {
			t.Errorf("Secret(%q, strict) = false, want true", name)
		}
		if Secret(name, false) {
			t.Errorf("Secret(%q, project) = true, want false", name)
		}
	}
	for _, name := range append(plainNames(), "ca.pem", "tls.key", "server.crt") {
		if Secret(name, false) {
			t.Errorf("Secret(%q, project) = true, want false", name)
		}
	}
	for _, name := range plainNames() {
		if Secret(name, true) {
			t.Errorf("Secret(%q, strict) = true, want false", name)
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
	for _, name := range append(secretEverywhere(), secretInCredentialDirs()...) {
		if Secret(name, true) != SecretPath([]string{"x", name, "f"}, true) {
			t.Errorf("%q: listing and path disagree", name)
		}
	}
}

func TestInCredentialPath_ShouldFindCredentialDirectoriesAtAnyDepthOfADotfilesRepository(t *testing.T) {
	t.Parallel()
	for rel, want := range map[string]bool{
		".config/gh/hosts.yml": true, "gh/.config/gh/hosts.yml": true, ".docker/config.json": true,
		".config/op/config": true, ".AWS/credentials": true, "shell/.zshrc": false,
		".config/nvim/init.lua": false, "notes/ssh.md": false,
	} {
		if got := InCredentialPath(rel); got != want {
			t.Errorf("InCredentialPath(%q) = %v, want %v", rel, got, want)
		}
	}
}

func TestInCredentialPath_ShouldLetTheCallerSkipItsOwnDotfiles(t *testing.T) {
	t.Parallel()
	if !InCredentialPath(".claude/CLAUDE.md") || InCredentialPath(".claude/CLAUDE.md", ".claude") {
		t.Error("the skipped entry must not count, and only it")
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

func linked(t *testing.T, src, dst string) os.FileInfo {
	t.Helper()
	if err := os.Link(src, dst); err != nil {
		t.Skip("hard links unavailable:", err)
	}
	fi, err := os.Stat(dst)
	if err != nil {
		t.Fatal(err)
	}
	return fi
}

// Hard links are found whatever the size or depth of the directory they lead into, and the
// user-content directories of the state directory are left out.
func TestFiles_ShouldFindHardLinksToFilesWithoutALimitOnSizeOrDepth(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	big, deep, state := filepath.Join(base, "big"), filepath.Join(base, "deep"), filepath.Join(base, "state")
	treeWithFiles(t, big, 5200)
	deepFile := filepath.Join(deep, "a", "b", "c", "d", "e", "f", "g", "h", "i", "key")
	stateFile := filepath.Join(state, "instances", "x", "workspaces", "h", "logs", "l.log")
	worktreeFile := filepath.Join(state, "worktrees", "s1", "main.go")
	for _, p := range []string{deepFile, stateFile, worktreeFile} {
		if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	files := newFiles([]string{big, deep}, []string{state})
	for name, src := range map[string]string{
		"last": filepath.Join(big, "f5199"), "deep": deepFile, "state": stateFile,
	} {
		if !files.HasWithin(linked(t, src, filepath.Join(base, "link-"+name)), 10*time.Second) {
			t.Errorf("%s: a hard link to a credential file was not found", name)
		}
	}
	if !files.complete {
		t.Fatal("the walk did not complete")
	}
	// Worktrees are user content, but a file with several names is still not found there.
	if files.ids.has(linked(t, worktreeFile, filepath.Join(base, "link-worktree"))) {
		t.Error("a session worktree was read")
	}
	other := filepath.Join(base, "other")
	if err := os.WriteFile(other, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	fi, _ := os.Stat(other)
	if files.HasWithin(fi, time.Second) {
		t.Error("a file with one name was found")
	}
}

// When the walk cannot finish within its budget, a file with several names counts as a
// credential file: the answer fails closed rather than open.
func TestFiles_ShouldFailClosedWhenTheWalkIsOverBudgetOrNotDoneYet(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("link counts are not read on Windows")
	}
	base := t.TempDir()
	dir := filepath.Join(base, "cred")
	treeWithFiles(t, dir, 50)
	unrelated := filepath.Join(base, "unrelated")
	if err := os.WriteFile(unrelated, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	multi := linked(t, unrelated, filepath.Join(base, "unrelated-copy"))

	over := newFiles([]string{dir}, nil)
	over.maxEntries = 10
	if !over.HasWithin(multi, 5*time.Second) || over.complete {
		t.Error("a walk over its entry budget must refuse files with several names")
	}
	timed := newFiles([]string{dir}, nil)
	timed.maxTime = -time.Second
	if !timed.HasWithin(multi, 5*time.Second) || timed.complete {
		t.Error("a walk over its time budget must refuse files with several names")
	}
	whole := newFiles([]string{dir}, nil)
	if whole.HasWithin(multi, 5*time.Second) {
		t.Error("a finished walk must not refuse a file that is not below the directories")
	}
	// A caller that does not wait gets the safe answer until the walk is done.
	fresh := newFiles([]string{dir}, nil)
	if !fresh.HasWithin(multi, 0) {
		t.Error("before the walk is known the answer must be refusal")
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
	files := newFiles([]string{dir}, nil)
	fi, err := os.Stat(filepath.Join(dir, "f0"))
	if err != nil {
		t.Fatal(err)
	}
	if files.HasWithin(fi, time.Second) {
		t.Error("a file with one name is not a hard link to anything")
	}
	select {
	case <-files.done:
		t.Error("the directories were read")
	default:
	}
}

func TestSet_ShouldRecogniseLocationsAndFilesBelowThemUnderAnyName(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	token := filepath.Join(home, ".aws", "sso", "cache", "t.json")
	state := filepath.Join(home, ".stapler-squad", "a", "b", "c", "d", "e", "config.json")
	other := filepath.Join(home, "other.json")
	for _, p := range []string{token, state, other} {
		if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	hard, stateLink := filepath.Join(home, "copy.json"), filepath.Join(home, "state-copy.json")
	linked(t, token, hard)
	linked(t, state, stateLink)
	set := Load(home)
	set.files.HasWithin(mustStat(t, hard), 10*time.Second) // let the walk finish
	for path, want := range map[string]bool{token: true, hard: true, other: false, filepath.Join(home, ".aws"): true, stateLink: true} {
		if got := set.Has(mustStat(t, path)); got != want {
			t.Errorf("Has(%s) = %v, want %v", path, got, want)
		}
	}
	if !set.Covers(token) || set.Covers(other) || !set.Covers(state) {
		t.Error("Covers must say what lies below a credential location, and only that")
	}
}

func mustStat(t *testing.T, path string) os.FileInfo {
	t.Helper()
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	return fi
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
		newFiles([]string{filepath.Join(base, "profile")}, nil).HasWithin(fi, time.Minute)
	}
}
