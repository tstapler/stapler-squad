package remotespec

// ProbeStepID names one check in a connection probe.
type ProbeStepID string

const (
	StepSSHConfig     ProbeStepID = "ssh_config"
	StepWrapperFound  ProbeStepID = "wrapper_found"
	StepSSHBanner     ProbeStepID = "ssh_banner"
	StepSSHAuth       ProbeStepID = "ssh_auth"
	StepHostKey       ProbeStepID = "host_key"
	StepCommandRan    ProbeStepID = "command_ran"
	StepStdoutClean   ProbeStepID = "stdout_clean"
	StepExitRoundtrip ProbeStepID = "exit_roundtrip"
	StepShellTools    ProbeStepID = "shell_tools"
	StepBasePath      ProbeStepID = "base_path"
	StepTmuxGit       ProbeStepID = "tmux_git"
	StepApprovals     ProbeStepID = "approvals"
)

// ProbeOutcome is a step's result.
type ProbeOutcome string

const (
	OutcomePass    ProbeOutcome = "pass"
	OutcomeFail    ProbeOutcome = "fail"
	OutcomeWarn    ProbeOutcome = "warn"
	OutcomeSkipped ProbeOutcome = "skipped"
)

// ProbeStep is one ordered check with a named cause on fail or warn.
type ProbeStep struct {
	ID      ProbeStepID
	Outcome ProbeOutcome
	Cause   string
}

// PassStep is a passing step.
func PassStep(id ProbeStepID) ProbeStep { return ProbeStep{ID: id, Outcome: OutcomePass} }

// FailStep is a failing step with its named cause.
func FailStep(id ProbeStepID, cause string) ProbeStep {
	return ProbeStep{ID: id, Outcome: OutcomeFail, Cause: cause}
}

// SkipStep is a step that did not run, with the reason.
func SkipStep(id ProbeStepID, cause string) ProbeStep {
	return ProbeStep{ID: id, Outcome: OutcomeSkipped, Cause: cause}
}

// WarnStep is a step that passed with a caveat.
func WarnStep(id ProbeStepID, cause string) ProbeStep {
	return ProbeStep{ID: id, Outcome: OutcomeWarn, Cause: cause}
}

// ProbeReport is the structured test-connection result. Stdout is never
// carried; StderrTail is the bounded tail of the wrapper's stderr.
type ProbeReport struct {
	Steps        []ProbeStep
	ResolvedPath string
	ArgvPreview  []string
	StderrTail   string
	// HostKeyFingerprint is the SHA256 fingerprint of an untrusted host key the probe saw, so the
	// caller can offer to trust it. Empty when the host key was trusted or never presented.
	HostKeyFingerprint string
}

// Failed reports whether any step failed (warnings do not fail a probe).
func (r ProbeReport) Failed() bool {
	for _, s := range r.Steps {
		if s.Outcome == OutcomeFail {
			return true
		}
	}
	return false
}

// Step returns the step with the given id.
func (r ProbeReport) Step(id ProbeStepID) (ProbeStep, bool) {
	for _, s := range r.Steps {
		if s.ID == id {
			return s, true
		}
	}
	return ProbeStep{}, false
}
