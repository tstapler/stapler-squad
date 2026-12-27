package cmdtransport

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/tstapler/stapler-squad/session/domain/remotespec"
)

const (
	// SharedStepTimeout bounds one capability step.
	SharedStepTimeout = 30 * time.Second
	// SharedProbeTimeout bounds the whole set of capability steps.
	SharedProbeTimeout = 90 * time.Second
)

// ProbeRunner runs one command on the remote. Implementations must honor ctx
// (kill the process group on cancel); a runner that ignores it leaves the
// step's goroutine alive until the command returns.
type ProbeRunner interface {
	Run(ctx context.Context, dir, name string, args ...string) ([]byte, error)
}

// SharedProbeOptions configures RunSharedSteps.
type SharedProbeOptions struct {
	// BasePath is the remote directory sessions are created under; empty skips base_path.
	BasePath string
	// Clock drives the step and probe timeouts; nil means the real clock.
	Clock Clock
}

type sharedStep struct {
	id  remotespec.ProbeStepID
	run func(ctx context.Context) remotespec.ProbeStep
}

// RunSharedSteps runs tmux_git, base_path, shell_tools and approvals in order
// over any runner, so every transport reports the same causes. Each step is
// bounded by SharedStepTimeout and the whole run by SharedProbeTimeout. When
// ctx is cancelled no further step starts, the unrun steps are reported as
// skipped, and ctx.Err() is returned alongside the partial report.
func RunSharedSteps(ctx context.Context, r ProbeRunner, opts SharedProbeOptions) (remotespec.ProbeReport, error) {
	clock := opts.Clock
	if clock == nil {
		clock = realClock{}
	}
	whole := make(chan struct{})
	stopWhole := clock.AfterFunc(SharedProbeTimeout, func() { close(whole) })
	defer stopWhole()

	steps := sharedSteps(r, opts.BasePath)
	var report remotespec.ProbeReport
	for i, s := range steps {
		if err := ctx.Err(); err != nil {
			report.Steps = append(report.Steps, skippedFrom(steps[i:], "probe cancelled")...)
			return report, err
		}
		select {
		case <-whole:
			report.Steps = append(report.Steps, skippedFrom(steps[i:], "probe timed out after "+SharedProbeTimeout.String())...)
			return report, nil
		default:
		}
		report.Steps = append(report.Steps, runBounded(ctx, clock, whole, s))
	}
	return report, ctx.Err()
}

// runBounded runs one step in a goroutine so a step that never returns cannot
// hold the probe past its timeout, cancellation or the whole-probe deadline.
func runBounded(ctx context.Context, clock Clock, whole <-chan struct{}, s sharedStep) remotespec.ProbeStep {
	stepCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	timedOut := make(chan struct{})
	stop := clock.AfterFunc(SharedStepTimeout, func() { close(timedOut) })
	defer stop()

	done := make(chan remotespec.ProbeStep, 1)
	go func() { done <- s.run(stepCtx) }()

	select {
	case st := <-done:
		return st
	case <-ctx.Done():
		return remotespec.ProbeStep{ID: s.id, Outcome: remotespec.OutcomeSkipped, Cause: "probe cancelled"}
	case <-timedOut:
		return remotespec.ProbeStep{ID: s.id, Outcome: remotespec.OutcomeFail, Cause: "timed out after " + SharedStepTimeout.String()}
	case <-whole:
		return remotespec.ProbeStep{ID: s.id, Outcome: remotespec.OutcomeFail, Cause: "probe timed out after " + SharedProbeTimeout.String()}
	}
}

func skippedFrom(steps []sharedStep, cause string) []remotespec.ProbeStep {
	out := make([]remotespec.ProbeStep, 0, len(steps))
	for _, s := range steps {
		out = append(out, remotespec.ProbeStep{ID: s.id, Outcome: remotespec.OutcomeSkipped, Cause: cause})
	}
	return out
}

// cancelGuard refuses to start a command once ctx is done, so a step that
// issues several commands cannot run one after the cancel.
type cancelGuard struct{ ProbeRunner }

func (g cancelGuard) Run(ctx context.Context, dir, name string, args ...string) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return g.ProbeRunner.Run(ctx, dir, name, args...)
}

func sharedSteps(runner ProbeRunner, basePath string) []sharedStep {
	r := cancelGuard{runner}
	return []sharedStep{
		{remotespec.StepTmuxGit, func(ctx context.Context) remotespec.ProbeStep { return tmuxGitStep(ctx, r) }},
		{remotespec.StepBasePath, func(ctx context.Context) remotespec.ProbeStep { return basePathStep(ctx, r, basePath) }},
		{remotespec.StepShellTools, func(ctx context.Context) remotespec.ProbeStep { return shellToolsStep(ctx, r) }},
		{remotespec.StepApprovals, func(ctx context.Context) remotespec.ProbeStep { return approvalsStep(ctx, r) }},
	}
}

func tmuxGitStep(ctx context.Context, r ProbeRunner) remotespec.ProbeStep {
	var missing []string
	if _, err := r.Run(ctx, "", "git", "--version"); err != nil {
		missing = append(missing, "git")
	}
	if _, err := r.Run(ctx, "", "tmux", "-V"); err != nil {
		missing = append(missing, "tmux")
	}
	if len(missing) > 0 {
		return remotespec.ProbeStep{ID: remotespec.StepTmuxGit, Outcome: remotespec.OutcomeFail,
			Cause: "not found on the remote: " + strings.Join(missing, ", ")}
	}
	return remotespec.ProbeStep{ID: remotespec.StepTmuxGit, Outcome: remotespec.OutcomePass}
}

func basePathStep(ctx context.Context, r ProbeRunner, basePath string) remotespec.ProbeStep {
	if basePath == "" {
		return remotespec.ProbeStep{ID: remotespec.StepBasePath, Outcome: remotespec.OutcomeSkipped, Cause: "no base path configured"}
	}
	if _, err := r.Run(ctx, "", "test", "-d", basePath); err != nil {
		return remotespec.ProbeStep{ID: remotespec.StepBasePath, Outcome: remotespec.OutcomeFail,
			Cause: fmt.Sprintf("base path %q is not a directory on the remote", basePath)}
	}
	return remotespec.ProbeStep{ID: remotespec.StepBasePath, Outcome: remotespec.OutcomePass}
}

func hasShell(ctx context.Context, r ProbeRunner) bool {
	_, err := r.Run(ctx, "", "sh", "-c", "exit 0")
	return err == nil
}

// hasTool reports whether tool is on the remote's PATH, resolved by sh.
func hasTool(ctx context.Context, r ProbeRunner, tool string) bool {
	_, err := r.Run(ctx, "", "sh", "-c", `command -v "$1"`, "_", tool)
	return err == nil
}

func missingTools(ctx context.Context, r ProbeRunner, tools ...string) []string {
	var missing []string
	for _, t := range tools {
		if !hasTool(ctx, r, t) {
			missing = append(missing, t)
		}
	}
	return missing
}

func shellToolsStep(ctx context.Context, r ProbeRunner) remotespec.ProbeStep {
	if !hasShell(ctx, r) {
		return remotespec.ProbeStep{ID: remotespec.StepShellTools, Outcome: remotespec.OutcomeFail, Cause: "sh not found on the remote"}
	}
	if missing := missingTools(ctx, r, "base64", "mktemp"); len(missing) > 0 {
		return remotespec.ProbeStep{ID: remotespec.StepShellTools, Outcome: remotespec.OutcomeWarn,
			Cause: "not found on the remote: " + strings.Join(missing, ", ")}
	}
	return remotespec.ProbeStep{ID: remotespec.StepShellTools, Outcome: remotespec.OutcomePass}
}

// ncUnixProbeScript succeeds when the remote has an nc whose usage line lists -U (OpenBSD and
// macOS nc), the fallback the approval hook uses when socat is absent.
const ncUnixProbeScript = `command -v nc >/dev/null 2>&1 && nc -h 2>&1 | grep -q -e '-[0-9A-Za-z]*U'`

func approvalsStep(ctx context.Context, r ProbeRunner) remotespec.ProbeStep {
	if !hasShell(ctx, r) {
		return remotespec.ProbeStep{ID: remotespec.StepApprovals, Outcome: remotespec.OutcomeSkipped, Cause: "sh unavailable, cannot check socat, nc and timeout"}
	}
	var missing []string
	if !hasTool(ctx, r, "socat") {
		if _, err := r.Run(ctx, "", "sh", "-c", ncUnixProbeScript); err != nil {
			missing = append(missing, "socat (or an nc that supports -U)")
		}
	}
	if !hasTool(ctx, r, "timeout") {
		missing = append(missing, "timeout")
	}
	if len(missing) > 0 {
		return remotespec.ProbeStep{ID: remotespec.StepApprovals, Outcome: remotespec.OutcomeWarn,
			Cause: "approvals unavailable, not found on the remote: " + strings.Join(missing, ", ")}
	}
	return remotespec.ProbeStep{ID: remotespec.StepApprovals, Outcome: remotespec.OutcomePass}
}
