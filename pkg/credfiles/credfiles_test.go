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
	files := startFiles([]string{big, deep}, []string{state}, Options{})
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
	if files.hit(linked(t, worktreeFile, filepath.Join(base, "link-worktree"))) {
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
	single := mustStat(t, filepath.Join(dir, "f0"))

	over := startFiles([]string{dir}, nil, Options{MaxEntries: 10})
	if !over.HasWithin(multi, 5*time.Second) || over.complete {
		t.Error("a walk over its entry budget must refuse files with several names")
	}
	if _, known := over.Contains(single); known {
		t.Error("a walk over its budget knows nothing")
	}
	timed := startFiles([]string{dir}, nil, Options{MaxTime: -time.Second})
	if !timed.HasWithin(multi, 5*time.Second) || timed.complete {
		t.Error("a walk over its time budget must refuse files with several names")
	}
	whole := startFiles([]string{dir}, nil, Options{})
	if whole.HasWithin(multi, 5*time.Second) {
		t.Error("a finished walk must not refuse a file that is not below the directories")
	}
	// Once known the answer is exact whatever the link count: a name added or removed while a
	// file is being opened cannot hide it.
	if !whole.HasWithin(single, 5*time.Second) {
		t.Error("a file below the directories must be found even with one name")
	}
	gate := make(chan struct{})
	pending := startFiles([]string{dir}, nil, Options{Gate: gate})
	if !pending.HasWithin(multi, 0) {
		t.Error("before the walk is known a file with several names must be refused")
	}
	if pending.HasWithin(single, 0) {
		t.Error("before the walk is known a file with one name is not refused")
	}
	close(gate)
}

// A refresh never hides what the finished walk knew, and after a walk that ran out of budget
// the next one waits.
func TestNewFiles_ShouldKeepTheOldAnswerWhileRefreshingAndBackOffAfterAnExhaustedWalk(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "cred")
	treeWithFiles(t, dir, 20)
	file := mustStat(t, filepath.Join(dir, "f1"))
	first := cachedFor([]string{dir}, nil, Options{})
	<-first.done
	key := cacheKey([]string{dir}, nil)

	gate := make(chan struct{})
	filesMu.Lock()
	c := filesCache[key]
	c.startedAt = time.Now().Add(-2 * filesTTL)
	c.opts.Gate = gate
	filesMu.Unlock()
	during := cachedFor([]string{dir}, nil, Options{})
	if found, known := during.Contains(file); !found || !known {
		t.Error("a refresh in progress must not hide what was known")
	}
	close(gate)
	deadline := time.After(10 * time.Second)
	for tick := time.NewTicker(5 * time.Millisecond); ; <-tick.C {
		filesMu.Lock()
		running := c.refreshing
		filesMu.Unlock()
		if !running {
			tick.Stop()
			break
		}
		select {
		case <-deadline:
			t.Fatal("the refresh did not finish")
		default:
		}
	}

	small := t.TempDir()
	treeWithFiles(t, small, 20)
	exhausted := cachedFor([]string{small}, nil, Options{MaxEntries: 5})
	<-exhausted.done
	skey := cacheKey([]string{small}, nil)
	filesMu.Lock()
	sc := filesCache[skey]
	sc.startedAt = time.Now().Add(-filesTTL - time.Second) // old enough for a finished walk, not for a backoff
	filesMu.Unlock()
	cachedFor([]string{small}, nil, Options{})
	filesMu.Lock()
	started := sc.refreshing
	filesMu.Unlock()
	if started {
		t.Error("a walk that ran out of budget must not be repeated at the normal pace")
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
		startFiles([]string{filepath.Join(base, "profile")}, nil, Options{}).HasWithin(fi, time.Minute)
	}
}

// Each directory is published when it has been read: after a walk that ran out of budget, a hit
// in a directory that was read is still exact, and the others are unknown.
func TestFiles_ShouldAnswerFromTheDirectoriesReadBeforeTheBudgetRanOut(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	first, second := filepath.Join(base, ".ssh"), filepath.Join(base, ".aws")
	treeWithFiles(t, first, 3)
	treeWithFiles(t, second, 50)
	files := startFiles([]string{first, second}, nil, Options{MaxEntries: 10})
	<-files.done
	if files.complete {
		t.Fatal("the walk was meant to run out")
	}
	if found, known := files.Contains(mustStat(t, filepath.Join(first, "f1"))); !found || !known {
		t.Error("a file of a directory that was read must be found exactly")
	}
	if _, known := files.Contains(mustStat(t, filepath.Join(second, "f1"))); known {
		t.Error("a file of a directory that was not read is unknown")
	}
}

// A directory made after a complete walk is the only unknown: the ones already read are not read again.
func TestFiles_ShouldKeepWhatWasReadWhenADirectoryIsAddedLater(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	old, added := filepath.Join(base, ".ssh"), filepath.Join(base, ".aws")
	treeWithFiles(t, old, 3)
	treeWithFiles(t, added, 3)
	before := startFiles([]string{old}, nil, Options{})
	<-before.done
	gate := make(chan struct{})
	after := startFiles([]string{old, added}, nil, Options{Seed: before, Gate: gate})
	if found, known := after.Contains(mustStat(t, filepath.Join(old, "f1"))); !found || !known {
		t.Error("what the earlier walk read must answer while the new directory is read")
	}
	if _, known := after.Contains(mustStat(t, filepath.Join(added, "f1"))); known {
		t.Error("the new directory is unknown until it has been read")
	}
	close(gate)
	if !after.Ready(10*time.Second) || after.sets[0] != before.sets[0] {
		t.Error("the directory that was read must not be read again")
	}
}

// After walks that run out of budget the wait doubles up to its cap.
func TestCachedFiles_ShouldDoubleTheWaitAfterEachExhaustedWalkUpToTheCap(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "cred")
	treeWithFiles(t, dir, 20)
	cachedFor([]string{dir}, nil, Options{MaxEntries: 5})
	filesMu.Lock()
	c := filesCache[cacheKey([]string{dir}, nil)]
	filesMu.Unlock()
	<-c.cur.done
	var got []time.Duration
	for i := 0; i < 5; i++ {
		c.refresh()
		filesMu.Lock()
		got = append(got, c.backoff)
		filesMu.Unlock()
	}
	want := []time.Duration{2 * time.Minute, 4 * time.Minute, 8 * time.Minute, 10 * time.Minute, 10 * time.Minute}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("backoff after walk %d = %v, want %v (all: %v)", i+1, got[i], want[i], got)
		}
	}
}

// Only the first caller waits for a walk that is not done; and a finished walk answers at once.
func TestFiles_WaitOnceShouldLetOnlyTheFirstCallerWait(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "cred")
	treeWithFiles(t, dir, 3)
	gate := make(chan struct{})
	files := startFiles([]string{dir}, nil, Options{Gate: gate})

	start := time.Now()
	files.WaitOnce(300 * time.Millisecond)
	first := time.Since(start)
	start = time.Now()
	files.WaitOnce(300 * time.Millisecond)
	second := time.Since(start)
	close(gate)

	if first < 250*time.Millisecond || second > 100*time.Millisecond {
		t.Errorf("first waited %v, second %v; want about 300ms and about none", first, second)
	}
	if !files.Ready(10*time.Second) || !files.WaitOnce(time.Second) {
		t.Error("a finished walk must answer at once with its result")
	}
}

// A finished walk stands in for a directory that has not changed identity only for a limited time.
func TestFiles_ShouldNotReuseAWalkOlderThanTheSeedAge(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "cred")
	treeWithFiles(t, dir, 3)
	before := startFiles([]string{dir}, nil, Options{})
	<-before.done
	fresh := startFiles([]string{dir}, nil, Options{Seed: before})
	<-fresh.done
	if fresh.sets[0] != before.sets[0] {
		t.Fatal("a recent walk should be reused")
	}

	before.finishedAt = time.Now().Add(-seedMaxAge - time.Minute)
	stale := startFiles([]string{dir}, nil, Options{Seed: before})
	<-stale.done
	if stale.sets[0] == before.sets[0] {
		t.Error("a walk older than the seed age must be read again")
	}
}

func TestStopAll_ShouldEndWalksInFlightAndLeaveNothingRunning(t *testing.T) {
	dir := t.TempDir()
	gate := make(chan struct{}) // never opened: the walk is parked before reading anything
	held := startFiles([]string{dir}, nil, Options{Gate: gate})

	stopped := make(chan struct{})
	go func() { StopAll(); close(stopped) }()
	select {
	case <-stopped:
	case <-time.After(5 * time.Second):
		t.Fatal("StopAll did not return: a walk goroutine outlives it")
	}
	select {
	case <-held.done:
	default:
		t.Fatal("the held walk was not finished by StopAll")
	}
	if held.complete {
		t.Error("a walk that was stopped must not claim to be complete")
	}

	after := startFiles([]string{dir}, nil, Options{})
	if !after.Ready(5 * time.Second) {
		t.Error("a walk started after StopAll did not complete")
	}
}
