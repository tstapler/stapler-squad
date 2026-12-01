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

// launchInput reads the live fields the launch command is built from.
func (i *Instance) launchInput(claudeSessionID string) launch.Input {
	// One Snapshot() read: SetProgram mutates Program under i.mu, so two raw reads
	// could observe different values (.claude/rules/instance-lock-free-reads.md).
	snap := i.Snapshot()
	return launch.Input{
		Title:              i.Title,
		Program:            i.Program,
		ConfiguredProgram:  snap.Program,
		CLIFlags:           snap.CLIFlags,
		EnvVars:            snap.EnvVars,
		ExtraArgs:          i.ExtraArgs,
		SessionUUID:        i.UUID,
		PromptKey:          i.GetStableID(),
		Prompt:             i.Prompt,
		ResumeSessionID:    claudeSessionID,
		PiSessionID:        i.piState.SessionID(),
		PermissionMode:     i.PermissionMode,
		AppendSystemPrompt: i.AppendSystemPrompt,
		AllowedTools:       i.AllowedTools,
		AutoYes:            i.AutoYes,
		AutoApprove:        i.AutoApprove,
		OneShot:            i.OneShot,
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

// markWorkingDirTrusted pre-trusts the effective working directory for claude sessions.
func (i *Instance) markWorkingDirTrusted() {
	i.launchState.MarkWorkingDirTrusted(i.Title, i.Program, i.GetEffectiveRootDir)
}
