package commands

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type fakeRunner struct {
	calls   [][]string
	stdins  map[int]string
	outputs map[string]string
	failOn  string
}

func (f *fakeRunner) Run(_ context.Context, argv []string, stdin io.Reader) (string, error) {
	joined := strings.Join(argv, " ")
	f.calls = append(f.calls, argv)
	if stdin != nil {
		b, _ := io.ReadAll(stdin)
		if f.stdins == nil {
			f.stdins = map[int]string{}
		}
		f.stdins[len(f.calls)-1] = string(b)
	}
	if f.failOn != "" && strings.Contains(joined, f.failOn) {
		return "", errors.New("boom")
	}
	for k, v := range f.outputs {
		if strings.Contains(joined, k) {
			return v, nil
		}
	}
	return "", nil
}

func newTestEnroller(r *fakeRunner, paired *string, flags map[string]bool) *enroller {
	return &enroller{
		Runner:   r,
		Env:      &peerEnv{SetFlag: func(n string, v bool) error { flags[n] = v; return nil }},
		Binary:   strings.NewReader("BINARY-BYTES"),
		StartCmd: "start-it",
		Out:      &bytes.Buffer{},
		Pair:     func(_ context.Context, code string) error { *paired = code; return nil },
		ViaArgv:  []string{"work", "ssh", "ws", "--"},
	}
}

func TestEnroll_should_InstallEnableStartMintAndPair_When_AllStepsSucceed(t *testing.T) {
	t.Parallel()
	r := &fakeRunner{outputs: map[string]string{"pair-offer": "Pairing code: ABCD-1234\nGive it...\n"}}
	var paired string
	flags := map[string]bool{}
	if err := newTestEnroller(r, &paired, flags).Enroll(context.Background()); err != nil {
		t.Fatal(err)
	}
	if paired != "ABCD-1234" {
		t.Fatalf("paired with %q", paired)
	}
	if r.stdins[0] != "BINARY-BYTES" {
		t.Fatalf("binary not streamed on stdin: %v", r.stdins)
	}
	order := []string{"cat >", "enable-moves", "/dev/tcp/127.0.0.1/8444", "start-it", "pair-offer"}
	for i, want := range order {
		if !strings.Contains(strings.Join(r.calls[i], " "), want) {
			t.Fatalf("step %d = %v, want %q", i, r.calls[i], want)
		}
	}
	for _, c := range r.calls {
		if strings.Contains(strings.Join(c, " "), "ABCD-1234") {
			t.Fatalf("pairing code leaked into argv: %v", c)
		}
	}
	if !flags["session_move"] || !flags["peer_write_channel"] {
		t.Fatalf("local flags not set: %v", flags)
	}
}

func TestEnroll_should_StopBeforePairing_When_InstallOrMintFails(t *testing.T) {
	t.Parallel()
	for _, failOn := range []string{"cat >", "pair-offer", "start-it"} {
		r := &fakeRunner{failOn: failOn, outputs: map[string]string{"pair-offer": "Pairing code: X\n"}}
		var paired string
		flags := map[string]bool{}
		if err := newTestEnroller(r, &paired, flags).Enroll(context.Background()); err == nil {
			t.Fatalf("%s: want error", failOn)
		}
		if paired != "" || len(flags) != 0 {
			t.Fatalf("%s: must not pair or set local flags (paired=%q flags=%v)", failOn, paired, flags)
		}
	}
}

func TestEnroll_should_Fail_When_WorkspacePrintsNoCode(t *testing.T) {
	t.Parallel()
	var paired string
	if err := newTestEnroller(&fakeRunner{}, &paired, map[string]bool{}).Enroll(context.Background()); err == nil || paired != "" {
		t.Fatalf("want missing-code error, got %v paired=%q", err, paired)
	}
}

func TestEnroll_should_SkipStart_When_FlagSet(t *testing.T) {
	t.Parallel()
	r := &fakeRunner{outputs: map[string]string{"pair-offer": "Pairing code: Z\n"}}
	var paired string
	e := newTestEnroller(r, &paired, map[string]bool{})
	e.SkipStart = true
	if err := e.Enroll(context.Background()); err != nil {
		t.Fatal(err)
	}
	for _, c := range r.calls {
		if strings.Contains(strings.Join(c, " "), "start-it") {
			t.Fatal("start ran despite SkipStart")
		}
	}
}

func TestEnrollPeerPort_should_FlowIntoStartCmdAndPeerAddr_When_NotDefault(t *testing.T) {
	t.Parallel()
	if got := workspacePeerAddr(9555); got != "127.0.0.1:9555" {
		t.Fatalf("peer addr = %q", got)
	}
	if got := defaultStartCmd(9555); !strings.Contains(got, "--remote-port 9555") {
		t.Fatalf("start cmd = %q", got)
	}
	cmd := newWorkspaceEnrollCmd(&peerEnv{})
	if cmd.Flags().Lookup("peer-port") == nil {
		t.Fatal("enroll has no --peer-port flag")
	}
}

// `work ssh <ws> -- argv...` joins argv with spaces into one remote shell command, so an argument
// holding spaces (the `sh -c` script) must arrive pre-quoted or the remote shell splits it.
func TestWorkSSHTunnelArgv_should_QuoteArgsForTheRemoteShell(t *testing.T) {
	t.Parallel()
	r := workSSHRunner{Workspace: "ws"}
	got := r.tunnelArgv([]string{"sh", "-c", "mkdir -p ~/a && cat > ~/a/b", "~/.local/bin/x", "it's"})
	want := []string{"work", "ssh", "ws", "--", "sh", "-c", "'mkdir -p ~/a && cat > ~/a/b'", "~/.local/bin/x", `'it'\''s'`}
	if strings.Join(got, "\x00") != strings.Join(want, "\x00") {
		t.Fatalf("tunnelArgv = %q, want %q", got, want)
	}
}

func TestEnroll_should_RefuseBeforeStarting_When_APeerPortListenerAlreadyExists(t *testing.T) {
	t.Parallel()
	r := &fakeRunner{outputs: map[string]string{"/dev/tcp/127.0.0.1/9555": "LISTENING\n", "pair-offer": "Pairing code: ABCD-1234\n"}}
	var paired string
	e := newTestEnroller(r, &paired, map[string]bool{})
	e.PeerPort = 9555

	err := e.Enroll(context.Background())

	if err == nil || !strings.Contains(err.Error(), "9555") || !strings.Contains(err.Error(), "--peer-port") {
		t.Fatalf("want a busy-port error naming the port and the flag, got %v", err)
	}
	for _, c := range r.calls {
		joined := strings.Join(c, " ")
		if strings.Contains(joined, "start-it") || strings.Contains(joined, "pair-offer") {
			t.Fatalf("enrol must stop before starting or pairing, ran %v", c)
		}
	}
	if paired != "" {
		t.Fatalf("paired with %q despite a busy port", paired)
	}
}

func TestEnroll_should_NotProbe_When_SkipStartIsSet(t *testing.T) {
	t.Parallel()
	r := &fakeRunner{outputs: map[string]string{"pair-offer": "Pairing code: ABCD-1234\n"}}
	var paired string
	e := newTestEnroller(r, &paired, map[string]bool{})
	e.SkipStart = true

	if err := e.Enroll(context.Background()); err != nil {
		t.Fatal(err)
	}
	for _, c := range r.calls {
		if strings.Contains(strings.Join(c, " "), "/dev/tcp") {
			t.Fatalf("an already-running instance is expected with --skip-start, probed %v", c)
		}
	}
}

func TestEnroll_should_PutInstanceEnvOnEveryRemoteCommand_When_InstanceIsSet(t *testing.T) {
	t.Parallel()
	r := &fakeRunner{outputs: map[string]string{"pair-offer": "Pairing code: ABCD-1234\n"}}
	var paired string
	e := newTestEnroller(r, &paired, map[string]bool{})
	e.Instance = "claude-ws"

	if err := e.Enroll(context.Background()); err != nil {
		t.Fatal(err)
	}

	want := instanceEnv("claude-ws")
	if len(want) != 3 {
		t.Fatalf("instanceEnv = %v, want instance, tmux socket and PORT", want)
	}
	for i, c := range r.calls {
		if c[0] != "env" {
			t.Fatalf("call %d = %v, want it wrapped in env", i, c)
		}
		for j, kv := range want {
			if c[1+j] != kv {
				t.Fatalf("call %d env[%d] = %q, want %q (%v)", i, j, c[1+j], kv, c)
			}
		}
	}
	if r.stdins[0] != "BINARY-BYTES" {
		t.Fatalf("binary still streams on stdin through the env wrapper: %v", r.stdins)
	}
}

func TestInstanceEnv_should_DeriveValidDeterministicSocketAndPort(t *testing.T) {
	t.Parallel()
	got := instanceEnv("claude-ws")
	if got[0] != "STAPLER_SQUAD_INSTANCE=claude-ws" || got[1] != "STAPLER_SQUAD_TMUX_SOCKET=ssq-claude-ws" {
		t.Fatalf("instanceEnv = %v", got)
	}
	port, ok := strings.CutPrefix(got[2], "PORT=")
	if !ok {
		t.Fatalf("no PORT in %v", got)
	}
	n := 0
	for _, ch := range port {
		n = n*10 + int(ch-'0')
	}
	if n < 61000 || n >= 61000+4525 {
		t.Fatalf("derived PORT %d outside the manual dev block", n)
	}
	if again := instanceEnv("claude-ws"); strings.Join(again, " ") != strings.Join(got, " ") {
		t.Fatalf("not deterministic: %v vs %v", again, got)
	}
	if other := instanceEnv("other"); other[2] == got[2] {
		t.Fatalf("two instances share PORT %s", got[2])
	}
}

func TestValidateInstanceName_should_RejectNamesTheTmuxSocketCannotCarry(t *testing.T) {
	t.Parallel()
	for _, bad := range []string{"", "-x", "a b", "a/b", strings.Repeat("a", 61)} {
		if err := validateInstanceName(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
	for _, ok := range []string{"ws", "claude-ws", "a.b_c", strings.Repeat("a", 60)} {
		if err := validateInstanceName(ok); err != nil {
			t.Errorf("%q rejected: %v", ok, err)
		}
	}
}

func TestEnroll_should_PutStartEnvOnlyOnTheStartCommand(t *testing.T) {
	t.Parallel()
	r := &fakeRunner{outputs: map[string]string{"pair-offer": "Pairing code: ABCD-1234\n"}}
	var paired string
	e := newTestEnroller(r, &paired, map[string]bool{})
	e.StartEnv = []string{"FOO=bar", "GH_HOST=github.example.com"}

	if err := e.Enroll(context.Background()); err != nil {
		t.Fatal(err)
	}

	for _, c := range r.calls {
		joined := strings.Join(c, " ")
		hasStartEnv := strings.Contains(joined, "FOO=bar") && strings.Contains(joined, "GH_HOST=github.example.com")
		isStart := strings.Contains(joined, "start-it")
		if hasStartEnv != isStart {
			t.Fatalf("start env on %v: hasStartEnv=%v isStart=%v", c, hasStartEnv, isStart)
		}
	}
}

func TestParseStartEnv_should_RejectMalformedAssignments(t *testing.T) {
	t.Parallel()
	for _, bad := range []string{"NOEQUALS", "=v", "1A=b", "A-B=c", "A B=c"} {
		if _, err := parseStartEnv([]string{bad}); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
	got, err := parseStartEnv([]string{"A=b", "EMPTY=", "URL=http://x?a=b"})
	if err != nil || len(got) != 3 || got[2] != "URL=http://x?a=b" {
		t.Fatalf("parseStartEnv = %v, %v", got, err)
	}
}

func TestDefaultStartCmd_should_AppendToTheLogInsteadOfTruncatingIt(t *testing.T) {
	t.Parallel()
	got := defaultStartCmd(8444)
	if !strings.Contains(got, ">>~/stapler-squad.log") || strings.Contains(got, " >~/stapler-squad.log") {
		t.Fatalf("start cmd must append: %q", got)
	}
}

func TestEnrollCmd_should_HaveInstanceAndStartEnvFlags(t *testing.T) {
	t.Parallel()
	cmd := newWorkspaceEnrollCmd(&peerEnv{})
	for _, name := range []string{"instance", "start-env"} {
		if cmd.Flags().Lookup(name) == nil {
			t.Fatalf("enroll has no --%s flag", name)
		}
	}
}

func TestResolveViaArgv_should_ExpandTildeAndRejectRelativePaths(t *testing.T) {
	t.Parallel()
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skip("no home dir")
	}
	got, err := resolveViaArgv("~/bin/tunnel ws --")
	if err != nil || got[0] != filepath.Join(home, "bin/tunnel") || got[1] != "ws" {
		t.Fatalf("tilde: %v, %v", got, err)
	}
	if got, err = resolveViaArgv("work ssh ws -- ~/.local/bin/x peer-bridge"); err != nil || got[0] != "work" || got[4] != "~/.local/bin/x" {
		t.Fatalf("a bare command and remote ~ arguments are untouched: %v, %v", got, err)
	}
	if got, err = resolveViaArgv("/usr/local/bin/tunnel a"); err != nil || got[0] != "/usr/local/bin/tunnel" {
		t.Fatalf("absolute: %v, %v", got, err)
	}
	for _, bad := range []string{"./tunnel ws", "bin/tunnel ws", "../tunnel", "   "} {
		_, err := resolveViaArgv(bad)
		if err == nil {
			t.Errorf("%q accepted", bad)
			continue
		}
		if !strings.Contains(err.Error(), "--via") {
			t.Errorf("%q: error %q does not name the flag", bad, err)
		}
	}
}
