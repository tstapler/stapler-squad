//go:build ignore

// stdio_probe measures a wrapper's "ssh --stdio" mode against the ADR-001 gate
// (G1-G6, host-key stability, exit-status round trip, orphan behavior, latency).
//
//	go run project_plans/remote-command-transport/spike/stdio_probe.go [flags] -- <argv>
//
// <argv> is the stdio command, e.g. `<wrapper> ssh --stdio <workspace>`. It
// prints one JSON object on stdout. Every gate is tri-state (pass, fail,
// unmeasured); a silent live process is unmeasured, never fail. Host keys,
// fingerprints and banner text are never printed; only the "SSH-2.0-" prefix
// is checked, and the output is scanned for observed key material before it
// is written. Host keys are accepted unconditionally: this is a measurement
// tool, not a client. Runbook: README-run.txt.
package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"math/rand"
	"net"
	"os"
	"os/exec"
	"os/user"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
)

const (
	pass       = "pass"
	fail       = "fail"
	unmeasured = "unmeasured"

	streamlocalProbePath = "/tmp/ssq-probe.sock"
	sshPrefix            = "SSH-2.0-"
)

type config struct {
	argv          []string
	execPrefix    []string
	user          string
	identityFile  string
	saveHostKey   string
	compareKey    string
	warmupTimeout time.Duration
	bannerTimeout time.Duration
	opTimeout     time.Duration
	orphanSettle  time.Duration
	orphanWait    time.Duration
}

type bannerResult struct {
	Result       string `json:"result"`
	TimeToBanner int64  `json:"time_to_banner_ms"`
	Detail       string `json:"detail,omitempty"`
}

type authResult struct {
	Result    string   `json:"result"`
	Method    string   `json:"method,omitempty"`
	Attempted []string `json:"attempted"`
}

type latencyResult struct {
	Result string `json:"result"`
	WallMs int64  `json:"wall_ms"`
	MaxMs  int64  `json:"max_ms"`
	Failed int    `json:"failed"`
}

type report struct {
	G1Banner            bannerResult  `json:"g1_banner"`
	G2Auth              authResult    `json:"g2_auth_method"`
	G3ExitStatus        string        `json:"g3_exit_status"`
	G4aHostKeySame      string        `json:"g4a_hostkey_same"`
	G4bHostKeySameAfter string        `json:"g4b_hostkey_same_after_restart"`
	G5Streamlocal       string        `json:"g5_streamlocal"`
	G6Socat             string        `json:"g6_socat"`
	G6Timeout           string        `json:"g6_timeout"`
	G6Sh                string        `json:"g6_sh"`
	G6Base64            string        `json:"g6_base64"`
	G6Mktemp            string        `json:"g6_mktemp"`
	Orphan              string        `json:"orphan"`
	OrphanStdio         string        `json:"orphan_stdio"`
	OrphanExec          string        `json:"orphan_exec"`
	LatencyN4           latencyResult `json:"latency_n4"`
	LatencyN16          latencyResult `json:"latency_n16"`
}

func newReport() *report {
	return &report{
		G1Banner:            bannerResult{Result: unmeasured},
		G2Auth:              authResult{Result: unmeasured, Attempted: []string{}},
		G3ExitStatus:        unmeasured,
		G4aHostKeySame:      unmeasured,
		G4bHostKeySameAfter: unmeasured,
		G5Streamlocal:       unmeasured,
		G6Socat:             unmeasured,
		G6Timeout:           unmeasured,
		G6Sh:                unmeasured,
		G6Base64:            unmeasured,
		G6Mktemp:            unmeasured,
		Orphan:              unmeasured,
		OrphanStdio:         unmeasured,
		OrphanExec:          unmeasured,
		LatencyN4:           latencyResult{Result: unmeasured},
		LatencyN16:          latencyResult{Result: unmeasured},
	}
}

// proc is a started child whose stdin/stdout carry the SSH stream. stderr is
// discarded: wrappers log banners and noise there.
type proc struct {
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	stdout io.ReadCloser
	done   chan struct{}
}

func startProc(argv []string) (*proc, error) {
	if len(argv) == 0 {
		return nil, errors.New("empty argv")
	}
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Stderr = io.Discard
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	p := &proc{cmd: cmd, stdin: in, stdout: out, done: make(chan struct{})}
	go func() {
		// Wait closes the stdout pipe, so reads must finish first; callers
		// read via procConn which tolerates that.
		_ = cmd.Wait()
		close(p.done)
	}()
	return p, nil
}

func (p *proc) signal(sig syscall.Signal) {
	if p.cmd.Process != nil {
		_ = syscall.Kill(-p.cmd.Process.Pid, sig)
	}
}

func (p *proc) kill() {
	p.signal(syscall.SIGKILL)
}

func (p *proc) exited() bool {
	select {
	case <-p.done:
		return true
	default:
		return false
	}
}

// procConn adapts a proc to net.Conn, replaying bytes already peeked.
type procConn struct {
	p      *proc
	r      io.Reader
	closed sync.Once
}

func (c *procConn) Read(b []byte) (int, error)  { return c.r.Read(b) }
func (c *procConn) Write(b []byte) (int, error) { return c.p.stdin.Write(b) }
func (c *procConn) Close() error {
	c.closed.Do(func() {
		_ = c.p.stdin.Close()
		c.p.kill()
	})
	return nil
}
func (c *procConn) LocalAddr() net.Addr              { return stdioAddr{} }
func (c *procConn) RemoteAddr() net.Addr             { return stdioAddr{} }
func (c *procConn) SetDeadline(time.Time) error      { return nil }
func (c *procConn) SetReadDeadline(time.Time) error  { return nil }
func (c *procConn) SetWriteDeadline(time.Time) error { return nil }

type stdioAddr struct{}

func (stdioAddr) Network() string { return "stdio" }
func (stdioAddr) String() string  { return "stdio" }

// waitBanner reads the first len(sshPrefix) bytes. It returns the G1 verdict
// and, on pass, a conn that replays them for the SSH handshake.
func waitBanner(p *proc, timeout time.Duration) (bannerResult, net.Conn) {
	start := time.Now()
	type readResult struct {
		buf []byte
		err error
	}
	ch := make(chan readResult, 1)
	go func() {
		buf := make([]byte, len(sshPrefix))
		n, err := io.ReadFull(p.stdout, buf)
		ch <- readResult{buf[:n], err}
	}()
	select {
	case r := <-ch:
		res := bannerResult{TimeToBanner: time.Since(start).Milliseconds()}
		switch {
		case r.err != nil:
			res.Result, res.Detail = fail, "process_exited_or_eof"
		case string(r.buf) != sshPrefix:
			res.Result, res.Detail = fail, "non_ssh_bytes"
		default:
			res.Result = pass
			return res, &procConn{p: p, r: io.MultiReader(bytes.NewReader(r.buf), p.stdout)}
		}
		p.kill()
		return res, nil
	case <-time.After(timeout):
		p.kill()
		res := bannerResult{Result: unmeasured, TimeToBanner: time.Since(start).Milliseconds(), Detail: "timeout_silent"}
		if p.exited() {
			res.Result, res.Detail = fail, "process_exited"
		}
		return res, nil
	}
}

// keyring records host-key material so the final output can be scanned for it.
type keyring struct {
	mu     sync.Mutex
	hashes [][32]byte
	secret []string
}

func (k *keyring) callback() ssh.HostKeyCallback {
	return func(_ string, _ net.Addr, key ssh.PublicKey) error {
		blob := key.Marshal()
		sum := sha256.Sum256(blob)
		k.mu.Lock()
		defer k.mu.Unlock()
		k.hashes = append(k.hashes, sum)
		k.secret = append(k.secret,
			ssh.FingerprintSHA256(key),
			ssh.FingerprintLegacyMD5(key),
			hex.EncodeToString(sum[:]),
			base64.StdEncoding.EncodeToString(sum[:]),
			base64.RawStdEncoding.EncodeToString(sum[:]),
			base64.StdEncoding.EncodeToString(blob),
		)
		return nil
	}
}

func (k *keyring) last() ([32]byte, bool) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if len(k.hashes) == 0 {
		return [32]byte{}, false
	}
	return k.hashes[len(k.hashes)-1], true
}

// authMethods names an attempt and builds its ssh auth; nil auth means "none".
type authAttempt struct {
	name  string
	build func(cfg *config) ([]ssh.AuthMethod, bool)
}

func authAttempts() []authAttempt {
	return []authAttempt{
		{"none", func(*config) ([]ssh.AuthMethod, bool) { return nil, true }},
		{"agent", func(*config) ([]ssh.AuthMethod, bool) {
			sock := os.Getenv("SSH_AUTH_SOCK")
			if sock == "" {
				return nil, false
			}
			conn, err := net.Dial("unix", sock)
			if err != nil {
				return nil, false
			}
			return []ssh.AuthMethod{ssh.PublicKeysCallback(agent.NewClient(conn).Signers)}, true
		}},
		{"identity_file", func(cfg *config) ([]ssh.AuthMethod, bool) {
			if cfg.identityFile == "" {
				return nil, false
			}
			pem, err := os.ReadFile(cfg.identityFile)
			if err != nil {
				return nil, false
			}
			signer, err := ssh.ParsePrivateKey(pem)
			if err != nil {
				return nil, false
			}
			return []ssh.AuthMethod{ssh.PublicKeys(signer)}, true
		}},
	}
}

type connectOutcome struct {
	client  *ssh.Client
	banner  bannerResult
	authErr bool // server rejected every method (G2 fail) rather than dropping
}

// connect spawns argv, checks the banner and runs the SSH handshake with auth.
func connect(cfg *config, kr *keyring, argv []string, auth []ssh.AuthMethod, bannerTimeout time.Duration) connectOutcome {
	p, err := startProc(argv)
	if err != nil {
		return connectOutcome{banner: bannerResult{Result: fail, Detail: "spawn_failed"}}
	}
	banner, conn := waitBanner(p, bannerTimeout)
	if conn == nil {
		return connectOutcome{banner: banner}
	}
	sc := &ssh.ClientConfig{
		User:            cfg.user,
		Auth:            auth,
		HostKeyCallback: kr.callback(),
		Timeout:         cfg.opTimeout,
	}
	type hs struct {
		c     ssh.Conn
		chans <-chan ssh.NewChannel
		reqs  <-chan *ssh.Request
		err   error
	}
	hch := make(chan hs, 1)
	go func() {
		c, chans, reqs, err := ssh.NewClientConn(conn, "stdio", sc)
		hch <- hs{c, chans, reqs, err}
	}()
	select {
	case h := <-hch:
		if h.err != nil {
			_ = conn.Close()
			return connectOutcome{banner: banner, authErr: strings.Contains(h.err.Error(), "unable to authenticate")}
		}
		return connectOutcome{client: ssh.NewClient(h.c, h.chans, h.reqs), banner: banner}
	case <-time.After(cfg.opTimeout):
		_ = conn.Close()
		return connectOutcome{banner: banner}
	}
}

func closeClient(c *ssh.Client) {
	if c != nil {
		_ = c.Close()
	}
}

// exitOf runs cmd on a fresh session and returns its exit status. ok is false
// when the result could not be determined (dropped connection, timeout).
func exitOf(c *ssh.Client, cmd string, timeout time.Duration, stdout io.Writer) (status int, ok bool) {
	s, err := c.NewSession()
	if err != nil {
		return 0, false
	}
	defer s.Close()
	s.Stdout = stdout
	errc := make(chan error, 1)
	go func() { errc <- s.Run(cmd) }()
	select {
	case err := <-errc:
		var ee *ssh.ExitError
		var miss *ssh.ExitMissingError
		switch {
		case err == nil:
			return 0, true
		case errors.As(err, &ee):
			return ee.ExitStatus(), true
		case errors.As(err, &miss):
			return -1, true
		default:
			return 0, false
		}
	case <-time.After(timeout):
		return 0, false
	}
}

func probeG3(c *ssh.Client, timeout time.Duration) string {
	st, ok := exitOf(c, "exit 7", timeout, io.Discard)
	switch {
	case !ok:
		return unmeasured
	case st == 7:
		return pass
	default:
		return fail
	}
}

// classifyStreamlocal maps the channel-open reason code to the ADR-001 value.
func classifyStreamlocal(err error) string {
	if err == nil {
		return "accepted"
	}
	var oce *ssh.OpenChannelError
	if !errors.As(err, &oce) {
		return unmeasured
	}
	switch oce.Reason {
	case ssh.ConnectionFailed:
		return "no_path"
	case ssh.Prohibited, ssh.UnknownChannelType:
		return "refused"
	default:
		return unmeasured
	}
}

func probeG5(c *ssh.Client) string {
	conn, err := c.Dial("unix", streamlocalProbePath)
	if err == nil {
		_ = conn.Close()
	}
	return classifyStreamlocal(err)
}

func probeTool(c *ssh.Client, tool string, timeout time.Duration) string {
	st, ok := exitOf(c, "command -v "+tool+" >/dev/null 2>&1", timeout, io.Discard)
	switch {
	case !ok:
		return unmeasured
	case st == 0:
		return pass
	default:
		return fail
	}
}

func hostKeyFileCompare(path string, h [32]byte) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return unmeasured
	}
	if strings.TrimSpace(string(b)) == hex.EncodeToString(h[:]) {
		return pass
	}
	return fail
}

// countMarker returns how many remote processes look like "sleep <marker>".
func countMarker(c *ssh.Client, marker int, timeout time.Duration) (int, bool) {
	var out bytes.Buffer
	cmd := fmt.Sprintf("ps -eo args | grep -c '^sleep %d'", marker)
	_, ok := exitOf(c, cmd, timeout, &out) // grep -c exits 1 on count 0
	if !ok {
		return 0, false
	}
	n, err := strconv.Atoi(strings.TrimSpace(out.String()))
	return n, err == nil
}

// orphanTest starts `exec sleep <marker>` through victimArgv(+cmd), SIGTERMs
// the local wrapper, and counts surviving remote markers via the control client.
func orphanTest(cfg *config, ctl *ssh.Client, victim func(marker int) *proc) string {
	marker := 1000 + rand.Intn(9000)
	p := victim(marker)
	if p == nil {
		return unmeasured
	}
	defer p.kill()
	time.Sleep(cfg.orphanSettle)
	if n, ok := countMarker(ctl, marker, cfg.opTimeout); !ok || n < 1 {
		return unmeasured // the sleep never started, so a zero later proves nothing
	}
	p.signal(syscall.SIGTERM)
	select {
	case <-p.done:
	case <-time.After(10 * time.Second):
		p.kill()
	}
	time.Sleep(cfg.orphanWait)
	n, ok := countMarker(ctl, marker, cfg.opTimeout)
	// Best-effort cleanup so a surviving sleep does not linger.
	_, _ = exitOf(ctl, fmt.Sprintf(
		"kill $(ps -eo pid=,args= | awk -v m=%d '$2==\"sleep\"&&$3==m{print $1}') 2>/dev/null; true", marker),
		cfg.opTimeout, io.Discard)
	switch {
	case !ok:
		return unmeasured
	case n > 0:
		return "survives"
	default:
		return "dies"
	}
}

// stdioVictim runs `exec sleep <marker>` in a second stdio SSH connection and
// returns the wrapper process so the caller can SIGTERM it.
func stdioVictim(cfg *config, kr *keyring, auth []ssh.AuthMethod) func(int) *proc {
	return func(marker int) *proc {
		p, err := startProc(cfg.argv)
		if err != nil {
			return nil
		}
		banner, conn := waitBanner(p, cfg.bannerTimeout)
		if conn == nil || banner.Result != pass {
			return nil
		}
		sc := &ssh.ClientConfig{User: cfg.user, Auth: auth, HostKeyCallback: kr.callback(), Timeout: cfg.opTimeout}
		c, chans, reqs, err := ssh.NewClientConn(conn, "stdio", sc)
		if err != nil {
			p.kill()
			return nil
		}
		client := ssh.NewClient(c, chans, reqs)
		s, err := client.NewSession()
		if err != nil {
			p.kill()
			return nil
		}
		if err := s.Start(fmt.Sprintf("exec sleep %d", marker)); err != nil {
			p.kill()
			return nil
		}
		return p
	}
}

func execVictim(cfg *config) func(int) *proc {
	return func(marker int) *proc {
		argv := append(append([]string{}, cfg.execPrefix...), "exec", "sleep", strconv.Itoa(marker))
		p, err := startProc(argv)
		if err != nil {
			return nil
		}
		return p
	}
}

// probeLatency runs n parallel `true` commands through the exec form.
func probeLatency(cfg *config, n int) latencyResult {
	if len(cfg.execPrefix) == 0 {
		return latencyResult{Result: unmeasured}
	}
	var wg sync.WaitGroup
	durs := make([]time.Duration, n)
	errs := make([]bool, n)
	start := time.Now()
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			t0 := time.Now()
			ctx, cancel := context.WithTimeout(context.Background(), 5*cfg.opTimeout)
			defer cancel()
			argv := append(append([]string{}, cfg.execPrefix...), "true")
			cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
			cmd.Stdout, cmd.Stderr, cmd.Stdin = io.Discard, io.Discard, nil
			errs[i] = cmd.Run() != nil
			durs[i] = time.Since(t0)
		}(i)
	}
	wg.Wait()
	res := latencyResult{Result: pass, WallMs: time.Since(start).Milliseconds()}
	sort.Slice(durs, func(a, b int) bool { return durs[a] < durs[b] })
	res.MaxMs = durs[len(durs)-1].Milliseconds()
	for _, e := range errs {
		if e {
			res.Failed++
		}
	}
	if res.Failed > 0 {
		res.Result = fail
	}
	return res
}

// run executes the whole probe. It is the unit a scratch test drives.
func run(cfg *config, kr *keyring) *report {
	r := newReport()

	// Warm-up: spawn, wait for a banner or exit, discard. Absorbs launcher
	// self-updates and workspace autostart so they do not pollute G1.
	if p, err := startProc(cfg.argv); err == nil {
		waitBanner(p, cfg.warmupTimeout)
		p.kill()
	}

	// Measured run: the first connection carries G1, G2, G3, G5 and G6.
	var ctl *ssh.Client
	var ctlAuth []ssh.AuthMethod
	var firstHash [32]byte
	haveFirst := false
	for i, at := range authAttempts() {
		auth, ok := at.build(cfg)
		if !ok {
			continue
		}
		out := connect(cfg, kr, cfg.argv, auth, cfg.bannerTimeout)
		if i == 0 || r.G1Banner.Result != pass {
			r.G1Banner = out.banner // G1 stays the first measured banner
		}
		r.G2Auth.Attempted = append(r.G2Auth.Attempted, at.name)
		if out.client != nil {
			ctl, ctlAuth = out.client, auth
			r.G2Auth.Result, r.G2Auth.Method = pass, at.name
			firstHash, haveFirst = kr.last()
			break
		}
		if out.banner.Result != pass {
			break // nothing to authenticate against
		}
		if out.authErr {
			r.G2Auth.Result = fail
			continue
		}
		r.G2Auth.Result = unmeasured
	}
	defer closeClient(ctl)

	if ctl != nil {
		r.G3ExitStatus = probeG3(ctl, cfg.opTimeout)
		r.G5Streamlocal = probeG5(ctl)
		r.G6Socat = probeTool(ctl, "socat", cfg.opTimeout)
		r.G6Timeout = probeTool(ctl, "timeout", cfg.opTimeout)
		r.G6Sh = probeTool(ctl, "sh", cfg.opTimeout)
		r.G6Base64 = probeTool(ctl, "base64", cfg.opTimeout)
		r.G6Mktemp = probeTool(ctl, "mktemp", cfg.opTimeout)

		// G4a: a second back-to-back connection must present the same key.
		if second := connect(cfg, kr, cfg.argv, ctlAuth, cfg.bannerTimeout); second.client != nil {
			closeClient(second.client)
			if h2, ok := kr.last(); ok && haveFirst {
				if h2 == firstHash {
					r.G4aHostKeySame = pass
				} else {
					r.G4aHostKeySame = fail
				}
			}
		}
		if cfg.saveHostKey != "" && haveFirst {
			_ = os.WriteFile(cfg.saveHostKey, []byte(hex.EncodeToString(firstHash[:])+"\n"), 0o600)
		}
		if cfg.compareKey != "" && haveFirst {
			r.G4bHostKeySameAfter = hostKeyFileCompare(cfg.compareKey, firstHash)
		}

		r.OrphanStdio = orphanTest(cfg, ctl, stdioVictim(cfg, kr, ctlAuth))
		if len(cfg.execPrefix) > 0 {
			r.OrphanExec = orphanTest(cfg, ctl, execVictim(cfg))
		}
		r.Orphan = combineOrphan(r.OrphanStdio, r.OrphanExec)
	}

	r.LatencyN4 = probeLatency(cfg, 4)
	r.LatencyN16 = probeLatency(cfg, 16)
	return r
}

// combineOrphan is conservative: any survivor wins, then any measured dies.
func combineOrphan(vals ...string) string {
	out := unmeasured
	for _, v := range vals {
		switch v {
		case "survives":
			return v
		case "dies":
			out = v
		}
	}
	return out
}

// render marshals the report and refuses to emit it if it contains any
// observed host-key material.
func render(r *report, kr *keyring) ([]byte, error) {
	b, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return nil, err
	}
	kr.mu.Lock()
	defer kr.mu.Unlock()
	for _, s := range kr.secret {
		if s != "" && bytes.Contains(b, []byte(s)) {
			return nil, errors.New("refusing to print: output contains host key material")
		}
	}
	return b, nil
}

func parseConfig(args []string) (*config, error) {
	fs := flag.NewFlagSet("stdio_probe", flag.ContinueOnError)
	cfg := &config{}
	var execPrefix string
	defUser := os.Getenv("USER")
	if u, err := user.Current(); err == nil && defUser == "" {
		defUser = u.Username
	}
	fs.StringVar(&cfg.user, "user", defUser, "SSH username (never printed)")
	fs.StringVar(&cfg.identityFile, "i", "", "identity file path (unencrypted key) for the identity_file auth attempt")
	fs.StringVar(&execPrefix, "exec-prefix", "", `exec-form argv prefix, e.g. "<wrapper> ssh <workspace> --" (enables latency and orphan_exec)`)
	fs.StringVar(&cfg.saveHostKey, "save-hostkey", "", "write a host-key hash to this file (0600) for a later -compare-hostkey")
	fs.StringVar(&cfg.compareKey, "compare-hostkey", "", "compare this run's host key to a file from -save-hostkey (G4b, run after a workspace restart)")
	fs.DurationVar(&cfg.warmupTimeout, "warmup-timeout", 60*time.Second, "warm-up banner wait")
	fs.DurationVar(&cfg.bannerTimeout, "banner-timeout", 30*time.Second, "measured-run banner wait")
	fs.DurationVar(&cfg.opTimeout, "op-timeout", 30*time.Second, "timeout per SSH operation")
	fs.DurationVar(&cfg.orphanSettle, "orphan-settle", 2*time.Second, "wait for the remote sleep to start")
	fs.DurationVar(&cfg.orphanWait, "orphan-wait", 5*time.Second, "wait after SIGTERM before counting survivors")
	if err := fs.Parse(args); err != nil {
		return nil, err
	}
	cfg.argv = fs.Args()
	if len(cfg.argv) == 0 {
		return nil, errors.New("usage: stdio_probe [flags] -- <argv...>")
	}
	cfg.execPrefix = strings.Fields(execPrefix)
	return cfg, nil
}

func main() {
	cfg, err := parseConfig(os.Args[1:])
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	kr := &keyring{}
	out, err := render(run(cfg, kr), kr)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Println(string(out))
}
