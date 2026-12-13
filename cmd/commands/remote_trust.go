package commands

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"golang.org/x/term"

	"github.com/tstapler/stapler-squad/config"
	"github.com/tstapler/stapler-squad/server/services/remote"
	"github.com/tstapler/stapler-squad/server/services/remoteregistry"
	"github.com/tstapler/stapler-squad/session/cmdtransport"
	"github.com/tstapler/stapler-squad/session/domain/remotespec"
	"github.com/tstapler/stapler-squad/session/tmux"
)

// remoteTrustEnv is what the trust command needs from its host; tests substitute all of it.
type remoteTrustEnv struct {
	// build loads config and constructs the registry and stores. It runs only when the command executes,
	// so --help and flag errors never touch config or the known-hosts file.
	build      func() (remote.TrustDeps, error)
	probe      remote.TransportProbe
	isTerminal func(io.Reader) bool
}

// NewRemoteCmd is the `remote` command group.
func NewRemoteCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "remote", Short: "Manage saved remotes from this machine"}
	cmd.AddCommand(NewRemoteTrustCmd())
	return cmd
}

// NewRemoteTrustCmd is `remote trust <name>` wired to the real config, registry and known-hosts store.
func NewRemoteTrustCmd() *cobra.Command {
	return newRemoteTrustCmd(remoteTrustEnv{build: defaultTrustDeps, probe: defaultTrustProbe(), isTerminal: stdinIsTerminal})
}

func defaultTrustProbe() remote.TransportProbe {
	return remote.PreferTransportProbe(remote.SharedStepsProbe(func(ctx context.Context, r tmux.CommandRunner, basePath string) (remotespec.ProbeReport, error) {
		return cmdtransport.RunSharedSteps(ctx, r, cmdtransport.SharedProbeOptions{BasePath: basePath})
	}))
}

// defaultTrustDeps builds the registry the way the server does: the same Wiring constructor, so the
// built-in factories, config-backed lookup and feature-flag reader are identical.
func defaultTrustDeps() (remote.TrustDeps, error) {
	w, err := remote.OpenWiring(nil)
	if err != nil {
		return remote.TrustDeps{}, err
	}
	return remote.TrustDeps{Registry: w.Registry, Lookup: remoteregistry.LookupFromConfig(config.LoadConfig), KnownHosts: w.KnownHosts}, nil
}

func stdinIsTerminal(in io.Reader) bool {
	f, ok := in.(*os.File)
	return ok && term.IsTerminal(int(f.Fd()))
}

func newRemoteTrustCmd(env remoteTrustEnv) *cobra.Command {
	var pin string
	cmd := &cobra.Command{
		Use:   "trust <name>",
		Short: "Trust the host key of a saved remote from this terminal",
		Long: `Spawn the saved remote's wrapper, show the SHA256 fingerprint of the host key it
presents and the known-hosts identity, and record the key after you type "yes".
With --fingerprint SHA256:<value> the key is trusted without a prompt only if it
matches. Afterwards the connection probe runs and its steps are printed; the exit
status is non-zero if a step failed.

This is the owner's channel for a remote added by editing config.json: the
terminal on this machine is trusted the same way the file edit is. It refuses
when the feature flag is off, the name is unknown, or the remote's kind does not
use a pinned host key, and spawns nothing in those cases. Re-trusting a remote
whose key is already recorded replaces that key only after the same confirmation.`,
		Args:         cobra.ExactArgs(1),
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runRemoteTrust(cmd, env, args[0], pin)
		},
	}
	cmd.Flags().StringVar(&pin, "fingerprint", "", "trust without a prompt if the presented key has this fingerprint (SHA256:<value>)")
	return cmd
}

func runRemoteTrust(cmd *cobra.Command, env remoteTrustEnv, name, pin string) error {
	if pin != "" && !strings.HasPrefix(pin, "SHA256:") {
		return fmt.Errorf("--fingerprint must look like SHA256:<value>, got %q", pin)
	}
	in := cmd.InOrStdin()
	if pin == "" && !env.isTerminal(in) {
		return errors.New("stdin is not a terminal: run this on a terminal to confirm, or pass --fingerprint SHA256:<value>")
	}
	deps, err := env.build()
	if err != nil {
		return err
	}
	defer closeTrustRegistry(deps.Registry)
	out := cmd.OutOrStdout()
	reader := bufio.NewReader(in)
	deps.Confirm = func(p remote.PresentedKey) (bool, error) { return promptYes(reader, out, p) }
	deps.Probe = env.probe

	ctx, stop := signal.NotifyContext(commandContext(cmd), os.Interrupt)
	defer stop()
	res, err := remote.TrustSavedRemote(ctx, deps, remote.TrustOptions{
		Name: name, Fingerprint: pin, OnPresented: func(p remote.PresentedKey) { printPresented(out, p) },
	})
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "Trusted %s as %s.\n", res.Remote, res.Identity)
	if res.Report == nil {
		return nil
	}
	printProbeReport(out, *res.Report)
	if res.Report.Failed() {
		return errors.New("host key trusted, but the connection probe failed")
	}
	return nil
}

func commandContext(cmd *cobra.Command) context.Context {
	if ctx := cmd.Context(); ctx != nil {
		return ctx
	}
	return context.Background()
}

// closeTrustRegistry drains the transport the command built so the wrapper process does not outlive it.
func closeTrustRegistry(reg *remoteregistry.Registry) {
	if reg == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), remoteregistry.DefaultCloseAllTimeout+time.Second)
	defer cancel()
	_ = reg.CloseAll(ctx)
}

// printPresented shows the decision inputs. Only the SHA256 fingerprint is ever printed, never the key.
func printPresented(out io.Writer, p remote.PresentedKey) {
	fmt.Fprintf(out, "Remote:      %s\nIdentity:    %s\nFingerprint: %s\n", p.Remote, p.Identity, p.Fingerprint)
	if p.Replacing {
		fmt.Fprintln(out, "A different key is already trusted for this identity; trusting this one REPLACES it.")
	}
}

// promptYes asks once and accepts only "yes"; anything else, including EOF, declines.
func promptYes(in *bufio.Reader, out io.Writer, p remote.PresentedKey) (bool, error) {
	fmt.Fprintf(out, "Trust this host key for %s? Type \"yes\" to confirm: ", p.Identity)
	line, err := in.ReadString('\n')
	if err != nil && line == "" {
		fmt.Fprintln(out)
		return false, err
	}
	return strings.EqualFold(strings.TrimSpace(line), "yes"), nil
}

func printProbeReport(out io.Writer, r remotespec.ProbeReport) {
	fmt.Fprintln(out, "Connection probe:")
	for _, s := range r.Steps {
		if s.Cause == "" {
			fmt.Fprintf(out, "  %-14s %s\n", s.ID, s.Outcome)
			continue
		}
		fmt.Fprintf(out, "  %-14s %-7s %s\n", s.ID, s.Outcome, s.Cause)
	}
}
