package commands

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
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
}

func (e *enroller) step(format string, a ...any) { fmt.Fprintf(e.Out, "[enroll] "+format+"\n", a...) }

func (e *enroller) Enroll(ctx context.Context) error {
	e.step("installing the binary at ~/%s", remoteBinPath)
	install := "mkdir -p ~/.local/bin && cat > ~/" + remoteBinPath + ".new && chmod +x ~/" + remoteBinPath + ".new && mv ~/" + remoteBinPath + ".new ~/" + remoteBinPath
	if _, err := e.Runner.Run(ctx, []string{"sh", "-c", install}, e.Binary); err != nil {
		return fmt.Errorf("install binary: %w", err)
	}
	e.step("enabling session moves on the workspace")
	if _, err := e.Runner.Run(ctx, []string{"~/" + remoteBinPath, "peer", "enable-moves"}, nil); err != nil {
		return fmt.Errorf("enable moves on workspace: %w", err)
	}
	if !e.SkipStart {
		if err := e.requireFreePeerPort(ctx); err != nil {
			return err
		}
		e.step("starting stapler-squad on the workspace")
		if _, err := e.Runner.Run(ctx, []string{"sh", "-c", e.StartCmd}, nil); err != nil {
			return fmt.Errorf("start stapler-squad: %w", err)
		}
	}
	e.step("minting a one-time pairing code on the workspace")
	out, err := e.Runner.Run(ctx, []string{"~/" + remoteBinPath, "peer", "pair-offer"}, nil)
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
	out, err := e.Runner.Run(ctx, []string{"bash", "-c", probe}, nil)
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

// defaultStartCmd starts stapler-squad on the workspace with its peer listener on port.
func defaultStartCmd(port int) string {
	return fmt.Sprintf("nohup ~/%s --remote-access --remote-port %d --tmux-keep-server >~/stapler-squad.log 2>&1 &", remoteBinPath, port)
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
	var binary, startCmd string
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
				Out: cmd.OutOrStdout(),
			}
			return e.Enroll(cmd.Context())
		},
	}
	cmd.Flags().StringVar(&binary, "binary", "", "Path to a stapler-squad binary built for the workspace")
	cmd.Flags().StringVar(&startCmd, "start-cmd", "", "Shell command that starts stapler-squad on the workspace (default: nohup the installed binary with --remote-port <peer-port>)")
	cmd.Flags().IntVar(&peerPort, "peer-port", defaultPeerPort, "Port the workspace's peer listener uses; change it when 8444 is taken there")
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
