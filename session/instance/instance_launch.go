package instance

// instance_launch.go feeds session/launch, which builds the launch command, from this
// session's fields.

import (
	"github.com/tstapler/stapler-squad/session/launch"
	"github.com/tstapler/stapler-squad/session/launchcmd"
)

// currentLaunchCommand rebuilds the launch command from the CURRENT
// conversation UUID, read fresh via the thread-safe GetConversationUUID
// rather than whatever was current when this instance's *tmux.TmuxSession
// was constructed. Passed as tmux.WithProgramProvider so RestoreWithWorkDir
// uses this -- not the frozen command captured at construction time -- when
// it must actually relaunch a confirmed-missing session (see that function's
// doc comment; BUG matching #791, a different call site).
func (i *Instance) currentLaunchCommand() launchcmd.LaunchCommand {
	return i.launchCommand(i.GetConversationUUID())
}

// buildLaunchCommand constructs the final command string used to launch the program
// in tmux.
func (i *Instance) buildLaunchCommand(claudeSessionID string) string {
	return i.launchCommand(claudeSessionID).ShellString()
}

// BuildLaunchCommandForTest exposes buildLaunchCommand to cross-package
// spawn-path tests (server/mcp).
func (i *Instance) BuildLaunchCommandForTest(resumeSessionID string) string {
	return i.buildLaunchCommand(resumeSessionID)
}

// launchCommand is buildLaunchCommand's typed form: the same command as data,
// so a backend that can exec directly never has to re-parse a quoted string.
func (i *Instance) launchCommand(claudeSessionID string) launchcmd.ExecCommand {
	return i.launchState.Command(i.launchInput(claudeSessionID))
}

// launchInput copies what the launch command is built from. Every launch (first, cold restore,
// resume, restart) passes through it, so pi's --session-id is gated here on pi support being on.
// The stored ID is never hidden or rewritten; with support off none is chosen.
func (i *Instance) launchInput(claudeSessionID string) launch.Input {
	// Session fields come from one Snapshot(): setters write them concurrently
	// (.claude/rules/instance-lock-free-reads.md).
	snap := i.Snapshot()
	piSessionID := ""
	if i.piState.Supported(snap.Program) {
		piSessionID = i.ensurePiSessionID()
	}
	promptKey := snap.UUID
	if promptKey == "" {
		promptKey = snap.Title // as GetStableID does
	}
	return launch.Input{
		Title:              snap.Title,
		ConfiguredProgram:  snap.Program,
		CLIFlags:           snap.CLIFlags,
		EnvVars:            snap.EnvVars,
		ExtraArgs:          snap.ExtraArgs,
		SessionUUID:        snap.UUID,
		PromptKey:          promptKey,
		Prompt:             snap.Prompt,
		ResumeSessionID:    claudeSessionID,
		PiSessionID:        piSessionID,
		PermissionMode:     snap.PermissionMode,
		AppendSystemPrompt: snap.AppendSystemPrompt,
		AllowedTools:       snap.AllowedTools,
		AutoYes:            snap.AutoYes,
		AutoApprove:        snap.AutoApprove,
		OneShot:            snap.OneShot,
		// Loaded once, so a concurrent SetMCPServerURLProvider cannot split one launch.
		MCPURLProvider: i.mcpServerURLProvider.Load(),
		MCPURLFallback: snap.MCPServerURL,
	}
}

// GetMCPServerURL returns the instance's last known-good MCP server URL via
// the lock-free published Snapshot() rather than the bare MCPServerURL
// field.
func (i *Instance) GetMCPServerURL() string {
	return i.Snapshot().MCPServerURL
}

// buildExtraEnv returns the KEY=VALUE environment variable pairs to inject via
// tmux new-session -e flags.
func (i *Instance) buildExtraEnv() []string {
	snap := i.Snapshot()
	return launch.ExtraEnv(snap.UUID, snap.Program, snap.EnvVars)
}

// recordLaunchCommand stores and publishes the command the session was last launched with.
func (i *Instance) recordLaunchCommand(command string) {
	i.mu().Lock()
	defer i.mu().Unlock()
	i.LaunchCommand = command
	i.snapshot().Store(BuildSnapshot(i))
}

// markWorkingDirTrusted pre-trusts the effective working directory for claude sessions.
func (i *Instance) markWorkingDirTrusted() {
	snap := i.Snapshot()
	i.launchState.MarkWorkingDirTrusted(snap.Title, snap.Program, i.GetEffectiveRootDir)
}

// markLaunchDirTrusted pre-trusts dir, the directory a relaunch resolved and will start in.
func (i *Instance) markLaunchDirTrusted(dir string) {
	i.launchState.MarkWorkingDirTrusted(i.Title, i.Program, func() string { return dir })
}
