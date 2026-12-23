package remoteregistry

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"golang.org/x/crypto/ssh"

	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/session/cmdtransport"
	"github.com/tstapler/stapler-squad/session/domain/remotespec"
	"github.com/tstapler/stapler-squad/session/sshremote"
	"github.com/tstapler/stapler-squad/session/sshtransport"
)

// exitProbeStatus is the status the exit_roundtrip step asks the remote shell to return.
const exitProbeStatus = 7

// streamlocalProbePath names a socket that cannot exist: the step only needs to learn whether the
// server would try to open it (permitted) or refuses the channel type (prohibited).
const streamlocalProbePath = "/nonexistent/stapler-squad-streamlocal-probe.sock"

// Prober is an optional Transport capability: Probe runs the kind's ordered connection checks
// without trusting or saving anything. A Registry transport always has the method (the lease
// wrapper forwards it); ErrNoProber says the wrapped kind has no implementation.
type Prober interface {
	Probe(ctx context.Context, basePath string) (remotespec.ProbeReport, error)
}

// ErrNoProber is returned by a leased Transport whose kind cannot probe.
var ErrNoProber = errors.New("remote transport cannot probe")

// Probe runs the stdio checks in order: wrapper_found, ssh_banner, host_key, ssh_auth, command_ran,
// exit_roundtrip, then the shared base_path, tmux_git and shell_tools steps and a streamlocal
// approvals check. A step that cannot run because an earlier one failed is skipped with that cause.
func (t *stdioTransport) Probe(ctx context.Context, basePath string) (remotespec.ProbeReport, error) {
	report, err := t.probe(ctx, basePath)
	t.recordProbe(report)
	return report, err
}

// recordProbe counts every step and logs the outcome: step names only, never wrapper output, argv
// or environment. The first fully passing probe is the remote's "connected" log line.
func (t *stdioTransport) recordProbe(report remotespec.ProbeReport) {
	var failed []string
	for _, s := range report.Steps {
		RecordProbeStep(remotespec.KindStdio, s.ID, s.Outcome)
		if s.Outcome == remotespec.OutcomeFail {
			failed = append(failed, string(s.ID))
		}
	}
	switch {
	case len(failed) > 0:
		log.Warn("remote probe failed", "remote", t.captured.Name, "kind", remotespec.KindStdio, "steps", strings.Join(failed, ","))
	case len(report.Steps) > 0:
		t.connectedOnce.Do(func() { log.Info("remote connected", "remote", t.captured.Name, "kind", remotespec.KindStdio) })
	}
}

func (t *stdioTransport) probe(ctx context.Context, basePath string) (remotespec.ProbeReport, error) {
	rc, err := t.f.current(t.captured)
	if err != nil {
		return remotespec.ProbeReport{}, err
	}
	argv, err := expandArgv(&rc)
	if err != nil {
		return remotespec.ProbeReport{}, err
	}
	report := remotespec.ProbeReport{ArgvPreview: argv}
	bin, err := t.f.resolveBinary(argv[0])
	if err != nil {
		report.Steps = append(report.Steps, remotespec.FailStep(remotespec.StepWrapperFound, err.Error()))
		report.Steps = append(report.Steps, skipFrom(remotespec.StepSSHBanner, "wrapper not found")...)
		return report, nil
	}
	report.ResolvedPath = bin
	report.Steps = append(report.Steps, remotespec.PassStep(remotespec.StepWrapperFound))

	var banner remotespec.ProbeStep
	obs := &bannerObserver{result: &banner}
	target, cfg, err := t.f.dialResolver(rc, t.knownHosts, obs)(ctx)
	if err != nil {
		return report, err
	}
	client, dialErr := sshtransport.DialFresh(ctx, target, cfg)
	if obs.stderrTail != nil {
		report.StderrTail = string(obs.stderrTail())
	}
	if dialErr != nil {
		report.Steps = append(report.Steps, t.handshakeFailure(&report, banner, dialErr, rc.Name)...)
		return report, ctx.Err()
	}
	defer func() { _ = client.Close() }()
	// The ssh client has no context support: closing it is what unblocks a stalled session or channel.
	defer context.AfterFunc(ctx, func() { _ = client.Close() })()
	report.Steps = append(report.Steps, banner, remotespec.PassStep(remotespec.StepHostKey), remotespec.PassStep(remotespec.StepSSHAuth))
	report.Steps = append(report.Steps, exitSteps(client)...)
	if ctx.Err() != nil {
		return report, ctx.Err()
	}

	shared, err := cmdtransport.RunSharedSteps(ctx, t.runner, cmdtransport.SharedProbeOptions{BasePath: basePath})
	for _, s := range shared.Steps {
		if s.ID == remotespec.StepApprovals {
			s = mergeApprovalsStep(s, streamlocalStep(client))
		}
		report.Steps = append(report.Steps, s)
	}
	return report, err
}

// skipFrom skips every stdio step from first onward, in plan order.
func skipFrom(first remotespec.ProbeStepID, cause string) []remotespec.ProbeStep {
	order := []remotespec.ProbeStepID{
		remotespec.StepSSHBanner, remotespec.StepHostKey, remotespec.StepSSHAuth,
		remotespec.StepCommandRan, remotespec.StepExitRoundtrip,
	}
	var out []remotespec.ProbeStep
	started := false
	for _, id := range order {
		started = started || id == first
		if started {
			out = append(out, remotespec.SkipStep(id, cause))
		}
	}
	return out
}

// isAuthFailure matches the x/crypto/ssh text for a rejected authentication; the library exposes no typed error.
func isAuthFailure(err error) bool { return strings.Contains(err.Error(), "unable to authenticate") }

// handshakeFailure maps a failed dial to the step that explains it and skips the steps after it.
func (t *stdioTransport) handshakeFailure(report *remotespec.ProbeReport, banner remotespec.ProbeStep, err error, name string) []remotespec.ProbeStep {
	var skipped []string
	if auth, aerr := t.f.authMethods(""); aerr == nil {
		skipped = auth.skipped
	}
	return handshakeSteps(report, banner, err, name, "", skipped)
}

// handshakeSteps is the kind-independent mapping of a failed handshake onto probe steps. hostLabel,
// when set, prefixes the host-key causes so a trust decision names the host it vouches for;
// authSkipped lists credential sources that were not offered, appended to an authentication failure.
func handshakeSteps(report *remotespec.ProbeReport, banner remotespec.ProbeStep, err error, name, hostLabel string, authSkipped []string) []remotespec.ProbeStep {
	var we *wrapperError
	var unknown *sshtransport.ErrUnknownHostKey
	label := ""
	if hostLabel != "" {
		label = hostLabel + ": "
	}
	switch {
	case errors.As(err, &we) && we.step == remotespec.StepWrapperFound:
		return append([]remotespec.ProbeStep{remotespec.FailStep(remotespec.StepWrapperFound, we.Error())}, skipFrom(remotespec.StepSSHBanner, "wrapper did not start")...)
	case errors.As(err, &we):
		return append([]remotespec.ProbeStep{banner}, skipFrom(remotespec.StepHostKey, "no SSH banner")...)
	case errors.As(err, &unknown):
		report.HostKeyFingerprint = unknown.Fingerprint
		cause := fmt.Sprintf("%shost key %s is not trusted yet: trust it in Settings or run `stapler-squad remote trust %s`", label, unknown.Fingerprint, name)
		return append([]remotespec.ProbeStep{banner, remotespec.FailStep(remotespec.StepHostKey, cause)}, skipFrom(remotespec.StepSSHAuth, "host key not trusted")...)
	case sshremote.IsHostKeyMismatch(err):
		cause := label + "the host key changed since it was trusted; verify the workspace, then re-trust it"
		return append([]remotespec.ProbeStep{banner, remotespec.FailStep(remotespec.StepHostKey, cause)}, skipFrom(remotespec.StepSSHAuth, "host key mismatch")...)
	default:
		cause := "SSH handshake failed: " + err.Error()
		if len(authSkipped) > 0 && isAuthFailure(err) {
			cause += "; " + strings.Join(authSkipped, "; ")
		}
		steps := []remotespec.ProbeStep{banner}
		if isAuthFailure(err) {
			steps = append(steps, remotespec.PassStep(remotespec.StepHostKey))
		}
		return append(steps, remotespec.FailStep(remotespec.StepSSHAuth, cause))
	}
}

// exitSteps runs a command that exits with a known status and reads the status back over the SSH
// session, proving real exit codes survive the wrapper.
func exitSteps(client *ssh.Client) []remotespec.ProbeStep {
	session, err := client.NewSession()
	if err != nil {
		return []remotespec.ProbeStep{
			remotespec.FailStep(remotespec.StepCommandRan, "could not open an SSH session: "+err.Error()),
			remotespec.SkipStep(remotespec.StepExitRoundtrip, "no session"),
		}
	}
	defer func() { _ = session.Close() }()
	runErr := session.Run(fmt.Sprintf("exit %d", exitProbeStatus))
	var exitErr *ssh.ExitError
	switch {
	case errors.As(runErr, &exitErr) && exitErr.ExitStatus() == exitProbeStatus:
		return []remotespec.ProbeStep{remotespec.PassStep(remotespec.StepCommandRan), remotespec.PassStep(remotespec.StepExitRoundtrip)}
	case errors.As(runErr, &exitErr):
		return []remotespec.ProbeStep{remotespec.PassStep(remotespec.StepCommandRan),
			remotespec.FailStep(remotespec.StepExitRoundtrip, fmt.Sprintf("remote exited %d but status %d was read back", exitProbeStatus, exitErr.ExitStatus()))}
	case runErr == nil:
		return []remotespec.ProbeStep{remotespec.PassStep(remotespec.StepCommandRan),
			remotespec.FailStep(remotespec.StepExitRoundtrip, fmt.Sprintf("remote exited %d but success was read back", exitProbeStatus))}
	default:
		return []remotespec.ProbeStep{remotespec.FailStep(remotespec.StepCommandRan, "remote command failed: "+runErr.Error()),
			remotespec.SkipStep(remotespec.StepExitRoundtrip, "command did not run")}
	}
}

// mergeApprovalsStep keeps the hook-prerequisite result (socat or nc, timeout) when it is not a
// pass, so a permitted streamlocal channel cannot mask a remote that cannot run the hook.
func mergeApprovalsStep(prereq, streamlocal remotespec.ProbeStep) remotespec.ProbeStep {
	if prereq.Outcome != remotespec.OutcomePass {
		return prereq
	}
	return streamlocal
}

// streamlocalStep reports whether the server permits direct-streamlocal channels, which the
// approval relay uses. A refusal of the channel type warns; a failure to reach the socket is the
// expected answer for a path that does not exist.
func streamlocalStep(client *ssh.Client) remotespec.ProbeStep {
	conn, err := client.Dial("unix", streamlocalProbePath)
	if err == nil {
		_ = conn.Close()
		return remotespec.PassStep(remotespec.StepApprovals)
	}
	var open *ssh.OpenChannelError
	if errors.As(err, &open) && open.Reason == ssh.Prohibited {
		return remotespec.WarnStep(remotespec.StepApprovals, "approvals unavailable: the server does not allow streamlocal forwarding")
	}
	return remotespec.PassStep(remotespec.StepApprovals)
}
