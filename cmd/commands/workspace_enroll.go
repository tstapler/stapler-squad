package commands

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/tstapler/stapler-squad/session/peertunnel"
)

const (
	remoteBinPath   = ".local/bin/stapler-squad"
	defaultPeerPort = 8444
	pairingCodeLead = "Pairing code: "
	portBusyMarker  = "LISTENING"
)

// remoteRunner runs argv on the workspace and returns its stdout. stdin is streamed to the
// command; secrets travel only through stdin or stdout, never argv.
type remoteRunner interface {
	Run(ctx context.Context, argv []string, stdin io.Reader) (string, error)
}

// workSSHRunner reaches a workspace with `work ssh <ws> -- <argv...>`.
type workSSHRunner struct{ Workspace string }

// tunnelArgv quotes each argument because `work ssh` joins them with spaces into one remote shell
// command line.
func (r workSSHRunner) tunnelArgv(argv []string) []string {
	out := make([]string, 0, 4+len(argv))
	out = append(out, "work", "ssh", r.Workspace, "--")
	for _, a := range argv {
		out = append(out, shellQuote(a))
	}
	return out
}

var shellSafe = regexp.MustCompile(`^[A-Za-z0-9_@%+=:,./~-]+$`)

// shellQuote single-quotes a for a POSIX shell, keeping a leading "~/" unquoted so it still expands.
func shellQuote(a string) string {
	if shellSafe.MatchString(a) {
		return a
	}
	prefix := ""
	if rest, ok := strings.CutPrefix(a, "~/"); ok {
		prefix, a = "~/", rest
	}
	return prefix + "'" + strings.ReplaceAll(a, "'", `'\''`) + "'"
}

func (r workSSHRunner) Run(ctx context.Context, argv []string, stdin io.Reader) (string, error) {
	full := r.tunnelArgv(argv)
	cmd := exec.CommandContext(ctx, full[0], full[1:]...) //nolint:norawexec // #nosec G204 -- fixed `work ssh` prefix; cmd.Run reaps the child
	cmd.Stdin = stdin
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		return out.String(), fmt.Errorf("%s: %w: %s", strings.Join(argv[:min(len(argv), 3)], " "), err, strings.TrimSpace(errb.String()))
	}
	return out.String(), nil
}

// enroller holds the seams of `workspace enroll` so a fake transport can drive it.
type enroller struct {
	Runner    remoteRunner
	Env       *peerEnv
	Binary    io.Reader // the stapler-squad binary built for the workspace's OS and arch
	StartCmd  string
	ViaArgv   []string // tunnel command for the local pair step
	Out       io.Writer
	SkipStart bool
	PeerAddr  string                                       // workspace-local peer address; empty means the default port
	PeerPort  int                                          // port the started instance binds; 0 means the default
	Pair      func(ctx context.Context, code string) error // test seam; nil runs the real pairing
	// Instance, when set, runs every remote command (install, enable, start, pair-offer) under
	// STAPLER_SQUAD_INSTANCE=<name> with a derived tmux socket and PORT, so the enrolled instance
	// never shares state, tmux or ports with the workspace's own stapler-squad.
	Instance string
	// StartEnv is KEY=VAL pairs added to the start command only.
	StartEnv []string
}

var (
	instanceNameRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)
	envKeyRE       = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
)

// maxInstanceName leaves room for the "ssq-" prefix inside tmux's 64-character socket-name limit.
const maxInstanceName = 60

func validateInstanceName(name string) error {
	if name == "" || len(name) > maxInstanceName || !instanceNameRE.MatchString(name) {
		return fmt.Errorf("--instance %q must be 1-%d characters of letters, digits, '.', '_' or '-', not starting with '-'", name, maxInstanceName)
	}
	return nil
}

// instanceEnv is the environment that isolates a named instance: its state directory, its own
// tmux server and a web port from the repo's manual dev block (61000 + CRC32(name) mod 4525).
func instanceEnv(name string) []string {
	return []string{
		"STAPLER_SQUAD_INSTANCE=" + name,
		"STAPLER_SQUAD_TMUX_SOCKET=ssq-" + name,
		fmt.Sprintf("PORT=%d", 61000+crc32.ChecksumIEEE([]byte(name))%4525),
	}
}

// parseStartEnv validates repeatable --start-env KEY=VAL values.
func parseStartEnv(pairs []string) ([]string, error) {
	out := make([]string, 0, len(pairs))
	for _, p := range pairs {
		key, _, ok := strings.Cut(p, "=")
		if !ok || !envKeyRE.MatchString(key) {
			return nil, fmt.Errorf("--start-env %q must be KEY=VALUE with KEY made of letters, digits and '_'", p)
		}
		out = append(out, p)
	}
	return out, nil
}

// run executes argv on the workspace, under env when env is non-empty.
func (e *enroller) run(ctx context.Context, env, argv []string, stdin io.Reader) (string, error) {
	if len(env) > 0 {
		argv = append(append([]string{"env"}, env...), argv...)
	}
	return e.Runner.Run(ctx, argv, stdin)
}

func (e *enroller) instanceEnv() []string {
	if e.Instance == "" {
		return nil
	}
	return instanceEnv(e.Instance)
}

func (e *enroller) step(format string, a ...any) { fmt.Fprintf(e.Out, "[enroll] "+format+"\n", a...) }

func (e *enroller) Enroll(ctx context.Context) error {
	e.step("installing the binary at ~/%s", remoteBinPath)
	install := "mkdir -p ~/.local/bin && cat > ~/" + remoteBinPath + ".new && chmod +x ~/" + remoteBinPath + ".new && mv ~/" + remoteBinPath + ".new ~/" + remoteBinPath
	env := e.instanceEnv()
	if _, err := e.run(ctx, env, []string{"sh", "-c", install}, e.Binary); err != nil {
		return fmt.Errorf("install binary: %w", err)
	}
	e.step("enabling session moves on the workspace")
	if _, err := e.run(ctx, env, []string{"~/" + remoteBinPath, "peer", "enable-moves"}, nil); err != nil {
		return fmt.Errorf("enable moves on workspace: %w", err)
	}
	if !e.SkipStart {
		if err := e.requireFreePeerPort(ctx); err != nil {
			return err
		}
		e.step("starting stapler-squad on the workspace")
		startEnv := append(append([]string(nil), env...), e.StartEnv...)
		if _, err := e.run(ctx, startEnv, []string{"sh", "-c", e.StartCmd}, nil); err != nil {
			return fmt.Errorf("start stapler-squad: %w", err)
		}
	}
	e.step("minting a one-time pairing code on the workspace")
	out, err := e.run(ctx, env, []string{"~/" + remoteBinPath, "peer", "pair-offer"}, nil)
	if err != nil {
		return fmt.Errorf("mint pairing code: %w", err)
	}
	code, err := parsePairingCode(out)
	if err != nil {
		return err
	}
	e.step("pairing through the tunnel")
	if err := e.pair(ctx, code); err != nil {
		return fmt.Errorf("pair: %w", err)
	}
	e.step("enabling session moves on this host (restart stapler-squad here to apply)")
	set := e.Env.SetFlag
	if set == nil {
		set = defaultSetFlag
	}
	for _, name := range moveFlags {
		if err := set(name, true); err != nil {
			return fmt.Errorf("set %s: %w", name, err)
		}
	}
	e.step("done: both hosts trust each other; start a move with `ssq session-move start-session-move`")
	return nil
}

// requireFreePeerPort refuses to start (and then pair with) anything when a listener already holds
// the peer port on the workspace: it would most likely be the owner's own live stapler-squad.
func (e *enroller) requireFreePeerPort(ctx context.Context) error {
	port := e.PeerPort
	if port == 0 {
		port = defaultPeerPort
	}
	probe := fmt.Sprintf("if (exec 3<>/dev/tcp/127.0.0.1/%d) 2>/dev/null; then echo %s; else echo FREE; fi", port, portBusyMarker)
	out, err := e.run(ctx, e.instanceEnv(), []string{"bash", "-c", probe}, nil)
	if err != nil {
		return fmt.Errorf("probe peer port %d on the workspace: %w", port, err)
	}
	if strings.TrimSpace(out) == portBusyMarker {
		return fmt.Errorf("something already listens on port %d on the workspace (likely a live stapler-squad); "+
			"pick a free port with --peer-port, or pass --skip-start if that instance is the one to enrol", port)
	}
	return nil
}

func (e *enroller) pair(ctx context.Context, code string) error {
	if e.Pair != nil {
		return e.Pair(ctx, code)
	}
	e.Env.useVia(e.ViaArgv)
	c := &cobra.Command{}
	c.SetOut(e.Out)
	c.SetContext(ctx)
	addr := e.PeerAddr
	if addr == "" {
		addr = workspacePeerAddr(defaultPeerPort)
	}
	return runPair(c, e.Env, addr, code)
}

// workspacePeerAddr is the loopback address the workspace's peer listener binds.
func workspacePeerAddr(port int) string { return fmt.Sprintf("127.0.0.1:%d", port) }

// defaultStartCmd starts stapler-squad on the workspace with its peer listener on port. It appends
// to the log so a restart keeps the evidence of why the previous run stopped.
func defaultStartCmd(port int) string {
	return fmt.Sprintf("nohup ~/%s --remote-access --remote-port %d --tmux-keep-server >>~/stapler-squad.log 2>&1 &", remoteBinPath, port)
}

// resolveViaArgv splits a --via command. A leading "~/" is expanded locally (exec does not), and a
// relative path such as ./tunnel is refused: it would resolve against whatever directory the
// operator happens to be in. Arguments after the program are left alone, since a "~" there is
// meant for the remote shell.
func resolveViaArgv(via string) ([]string, error) {
	argv := strings.Fields(via)
	if len(argv) == 0 {
		return nil, errors.New("--via needs a command, for example \"work ssh WS -- ~/.local/bin/stapler-squad peer-bridge\"")
	}
	prog := argv[0]
	switch {
	case prog == "~" || strings.HasPrefix(prog, "~/"):
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, fmt.Errorf("--via: expand ~ in %q: %w", prog, err)
		}
		argv[0] = filepath.Join(home, strings.TrimPrefix(prog, "~"))
	case strings.Contains(prog, "/") && !filepath.IsAbs(prog):
		return nil, fmt.Errorf("--via program %q is a relative path; use an absolute path, ~/..., or a command name on PATH", prog)
	}
	return argv, nil
}

func parsePairingCode(out string) (string, error) {
	for _, line := range strings.Split(out, "\n") {
		if rest, ok := strings.CutPrefix(strings.TrimSpace(line), pairingCodeLead); ok && rest != "" {
			return strings.TrimSpace(rest), nil
		}
	}
	return "", errors.New("workspace did not print a pairing code")
}

func newWorkspaceCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "workspace", Short: "Dev workspace helpers"}
	cmd.AddCommand(newWorkspaceEnrollCmd(defaultPeerEnv()))
	return cmd
}

// NewWorkspaceCmd is the `workspace` command group (enrol a dev workspace as a federation peer).
func NewWorkspaceCmd() *cobra.Command { return newWorkspaceCmd() }

func newWorkspaceEnrollCmd(env *peerEnv) *cobra.Command {
	var binary, startCmd, instance string
	var startEnv []string
	var skipStart bool
	var peerPort int
	cmd := &cobra.Command{
		Use:   "enroll <workspace>",
		Short: "Install stapler-squad on a dev workspace over `work ssh` and pair it as a move target",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if binary == "" {
				return errors.New("--binary is required: a stapler-squad build for the workspace's OS and arch")
			}
			if instance != "" {
				if err := validateInstanceName(instance); err != nil {
					return err
				}
			}
			parsedStartEnv, err := parseStartEnv(startEnv)
			if err != nil {
				return err
			}
			f, err := os.Open(binary) // #nosec G304 -- operator-supplied path
			if err != nil {
				return err
			}
			defer func() { _ = f.Close() }()
			r := workSSHRunner{Workspace: args[0]}
			addr := workspacePeerAddr(peerPort)
			if startCmd == "" {
				startCmd = defaultStartCmd(peerPort)
			}
			e := &enroller{
				Runner: r, Env: env, Binary: f, StartCmd: startCmd, SkipStart: skipStart,
				ViaArgv: r.tunnelArgv([]string{"~/" + remoteBinPath, "peer-bridge", addr}), PeerAddr: addr, PeerPort: peerPort,
				Out: cmd.OutOrStdout(), Instance: instance, StartEnv: parsedStartEnv,
			}
			return e.Enroll(cmd.Context())
		},
	}
	cmd.Flags().StringVar(&binary, "binary", "", "Path to a stapler-squad binary built for the workspace")
	cmd.Flags().StringVar(&startCmd, "start-cmd", "", "Shell command that starts stapler-squad on the workspace (default: nohup the installed binary with --remote-port <peer-port>)")
	cmd.Flags().IntVar(&peerPort, "peer-port", defaultPeerPort, "Port the workspace's peer listener uses; change it when 8444 is taken there")
	cmd.Flags().StringVar(&instance, "instance", "", "Run the workspace's stapler-squad as this named instance (own state dir, tmux socket and PORT) so it does not touch the workspace's own one")
	cmd.Flags().StringArrayVar(&startEnv, "start-env", nil, "KEY=VALUE added to the environment of the start command only (repeatable)")
	cmd.Flags().BoolVar(&skipStart, "skip-start", false, "Do not start stapler-squad (it is already running)")
	return cmd
}

// NewPeerBridgeCmd is the workspace half of the --via tunnel: it splices stdin and stdout onto
// a local TCP port. It carries opaque TLS bytes and holds no credentials.
func NewPeerBridgeCmd() *cobra.Command {
	return &cobra.Command{
		Use:    "peer-bridge [host:port]",
		Short:  "Splice stdin/stdout onto the local peer port (run by `peer --via` on the other host)",
		Args:   cobra.MaximumNArgs(1),
		Hidden: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			target := workspacePeerAddr(defaultPeerPort)
			if len(args) == 1 {
				target = args[0]
			}
			rw := struct {
				io.Reader
				io.Writer
			}{cmd.InOrStdin(), cmd.OutOrStdout()}
			ctx, cancel := context.WithCancel(cmd.Context())
			defer cancel()
			go peertunnel.CancelWhenOrphaned(ctx, cancel, os.Getppid, time.Second)
			return peertunnel.Bridge(ctx, rw, target, (&net.Dialer{KeepAlive: 15 * time.Second}).DialContext)
		},
	}
}
