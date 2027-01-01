package launch

import (
	"github.com/tstapler/stapler-squad/config"
	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/session/launchcmd"
	"github.com/tstapler/stapler-squad/session/programkind"
)

// PermissionMode constants for the --permission-mode Claude Code flag.
const (
	PermissionModeAuto              = "auto"
	PermissionModeBypassPermissions = "bypassPermissions"
	PermissionModeAcceptEdits       = "acceptEdits"
	PermissionModeManual            = "manual"
)

// buildClaudeCommand assembles the full claude invocation with all session flags.
// It is only called via claudeBuilder.Build, which already proved the
// program is claude (Matches), so no isClaude guard is needed here.
func (s *State) buildClaudeCommand(in Input, base string) launchcmd.ExecCommand {
	cmd := programCommand(base)
	if in.ResumeSessionID != "" {
		// ResumeSessionID traces back to the client-supplied resume_id RPC field
		// (CreateSessionRequest) with no format validation; as a Literal it is
		// quoted (shell) or passed untouched (exec), never interpreted.
		cmd = cmd.With(flagResume, launchcmd.Literal(in.ResumeSessionID))
	}
	// The caller loads the provider once into in.MCPURLProvider: a second Load() here would
	// race a concurrent SetMCPServerURLProvider call and could log a misleading "provider is
	// wired" message for a launch where it briefly wasn't.
	mcpURL := resolveMCPServerURL(in)
	if mcpURL != "" {
		flag, val := claudeMCPConfigArgs(in, mcpURL)
		cmd = cmd.With(flag, val)
	} else if in.MCPURLProvider != nil {
		// Provider is wired but resolved empty (and so did the snapshot
		// fallback) -- every session-scoped MCP tool call will hard-fail
		// until a later relaunch re-resolves a non-empty URL. A nil provider
		// (not yet wired, e.g. the narrow server-boot window before
		// WireInstanceCallbacks runs) is not logged: expected, not a failure.
		log.Error("claude launch: MCP server URL unresolved, session will not be able to call session-scoped MCP tools", "session", in.Title, "program", in.ConfiguredProgram)
	}
	// The pinned settings carry the env override: claude reads only one --settings.
	if flag, val, ok := claudeSettingsEnvOverrideArgs(in); ok && !pinsHook(in, config.LoadConfig()) {
		cmd = cmd.With(flag, val)
	}
	if in.AppendSystemPrompt != "" {
		cmd = cmd.With(launchcmd.MustFlag("--append-system-prompt"), launchcmd.Literal(in.AppendSystemPrompt))
	}
	if in.AllowedTools != "" {
		cmd = cmd.With(launchcmd.MustFlag("--allowedTools"), launchcmd.Literal(in.AllowedTools))
	}
	cmd = appendClaudePermissionFlags(in, cmd, base)
	return s.appendClaudeOutputAndPromptFlags(in, cmd)
}

// appendClaudePermissionFlags appends the PermissionMode/AutoYes/AutoApprove
// permission-bypass flags to cmd.
func appendClaudePermissionFlags(in Input, cmd launchcmd.ExecCommand, base string) launchcmd.ExecCommand {
	flagPermissionMode := launchcmd.MustFlag("--permission-mode")
	if in.PermissionMode != "" {
		cmd = cmd.With(flagPermissionMode, launchcmd.Literal(in.PermissionMode))
	}
	if in.AutoYes {
		cmd = cmd.With(flagPermissionMode, launchcmd.Word(PermissionModeBypassPermissions))
	}
	if in.AutoApprove {
		// Must be appended here, before the "--" prompt separator emitted by
		// appendClaudeOutputAndPromptFlags -- once "--" is emitted, claude
		// treats every subsequent token as positional, so appending this
		// after the separator (e.g. in State.Command, post-switch) would
		// be silently ignored as prompt text rather than parsed as a real
		// flag. Verified empirically that Claude CLI accepts this alongside
		// AutoYes's --permission-mode bypassPermissions on the same command
		// line without error (both bypass in the same direction; harmless if
		// both are set).
		if flag := programkind.YoloFlagFor(base); flag != "" {
			cmd = cmd.With(launchcmd.Word(flag))
			log.ForSession(in.Title).Debug("auto-approve flag injected", "program", in.ConfiguredProgram, "flag", flag)
		}
	}
	return cmd
}

// appendClaudeOutputAndPromptFlags appends OneShot's output-format flags and,
// when applicable, the trailing "-- <prompt>" positional argument.
func (s *State) appendClaudeOutputAndPromptFlags(in Input, cmd launchcmd.ExecCommand) launchcmd.ExecCommand {
	if in.OneShot {
		cmd = cmd.With(launchcmd.MustFlag("-p"), launchcmd.MustFlag("--output-format"), launchcmd.Word("json"))
	}
	if in.ResumeSessionID == "" || in.OneShot {
		mode := promptInteractive
		if in.OneShot {
			mode = promptNonInteractive
		}
		cmd = s.appendPrompt(in, cmd, (&claudeBuilder{}).PromptChannel(), mode)
	}
	return cmd
}
