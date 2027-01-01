// Package launch builds the command a session's program is started with: the per-program
// command builders, prompt delivery, the MCP credential config, the launch environment and
// claude's workspace-trust record. session/instance holds a State by value and builds an Input
// for each launch. It never imports session/instance or server.
package launch

import (
	"sync"
	"sync/atomic"
	"time"

	"github.com/tstapler/stapler-squad/config"
	"github.com/tstapler/stapler-squad/session/launchcmd"
)

// Input is one launch's view of the session.
type Input struct {
	// Title names the session in log lines and the pi stderr log file.
	Title string
	// ConfiguredProgram is the program to launch before custom-program resolution, and
	// CLIFlags and EnvVars the session's own additions to it. Callers fill the session
	// fields from one snapshot so a concurrent change cannot mix two states.
	ConfiguredProgram string
	CLIFlags          string
	EnvVars           map[string]string
	// ExtraArgs are appended after CLIFlags, one argument each.
	ExtraArgs []string

	SessionUUID string
	// PromptKey names the large-prompt files, so a relaunch reuses them.
	PromptKey string
	Prompt    string

	// ResumeSessionID resumes a claude, opencode, agy or gemini conversation;
	// PiSessionID is pi's session ID (passed as --session-id: opened if it exists, created if not).
	ResumeSessionID string
	PiSessionID     string

	PermissionMode     string
	AppendSystemPrompt string
	AllowedTools       string
	AutoYes            bool
	AutoApprove        bool
	OneShot            bool
	// Remote marks a session on another host, which cannot reach this hook socket.
	Remote bool

	// MCPURLProvider resolves the MCP server URL for this launch; MCPURLFallback is used
	// when it is nil or resolves empty.
	MCPURLProvider *func() string
	MCPURLFallback string
}

// State is what launching keeps for one session between launches: its claude trust store
// and the large-prompt file to remove. The zero value is ready to use.
type State struct {
	// trust backs trustStore()'s lazy default; guarded by trustMu.
	trustMu sync.Mutex
	trust   TrustStore

	// promptFile tracks the most recently created temp-file-backed launch prompt, so
	// CleanupPromptFile can remove it immediately instead of relying solely on the
	// background timer.
	promptFile atomic.Pointer[string]

	// promptCleanupDelay, when non-zero, replaces defaultPromptFileCleanupDelay.
	promptCleanupDelay time.Duration

	// hookTarget, when non-nil, replaces localHookTarget.
	hookTarget func() hookTarget
}

// SetPromptCleanupDelayForTest shrinks the prompt-file cleanup timer. Per State rather than a
// package var so parallel tests cannot race over it.
func (s *State) SetPromptCleanupDelayForTest(d time.Duration) { s.promptCleanupDelay = d }

// Command builds the launch command. It checks each registered commandBuilder in turn (see
// that type's doc comment); a program none of them recognizes is shell-quoted and run as-is,
// with AutoApprove's yolo-flag lookup as the only adjustment.
func (s *State) Command(in Input) launchcmd.ExecCommand {
	program := in.ConfiguredProgram
	cliFlags := in.CLIFlags

	cfg := config.LoadConfig()
	if res := config.ResolveProgramConfig(cfg, program); res.IsCustom {
		program = res.Command
		if res.CLIFlags != "" {
			if cliFlags != "" {
				cliFlags = res.CLIFlags + " " + cliFlags
			} else {
				cliFlags = res.CLIFlags
			}
		}
	}

	matched := matchBuilder(program)
	cmd := s.baseCommand(in, program, matched)
	cmd = appendExtras(cmd, cliFlags, in.ExtraArgs)
	if _, isClaude := matched.(*claudeBuilder); isClaude && pinsHook(in, cfg) {
		cmd = s.appendPinnedSettings(in, cmd)
	}
	if matched != nil {
		cmd.StderrAppend = matched.StderrLog(in)
	}
	return cmd
}
