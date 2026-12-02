package launch

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/tstapler/stapler-squad/config"
	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/session/launchcmd"
	"github.com/tstapler/stapler-squad/session/programkind"
)

// commandBuilder builds the launch command for one recognized coding-agent program. A new
// program gets a new implementation appended to builders below, never a new case in
// State.Command itself.
type commandBuilder interface {
	// Matches reports whether program (whitespace-tokenized, basename-matched)
	// is handled by this builder.
	Matches(program string) bool
	// Build returns the full launch command; base is the resolved program text.
	Build(s *State, in Input, base string) launchcmd.ExecCommand
	// StderrLog returns the file this program's stderr is appended to so it
	// doesn't reach the visible pane, or "" to leave stderr alone. Must be a
	// real file, never /dev/null -- see piBuilder.StderrLog's doc comment.
	StderrLog(in Input) string
	// PromptChannel reports how this program accepts the prompt at launch.
	PromptChannel() promptChannel
}

// builders is the ordered, stateless set State.Command checks before falling back to the
// default (shell-quote-and-run-as-is) path.
var builders = []commandBuilder{
	&claudeBuilder{},
	&piBuilder{},
	&opencodeBuilder{},
	&agyBuilder{},
	&geminiBuilder{},
}

// claudeBuilder implements commandBuilder for the claude binary.
type claudeBuilder struct{}

func (b *claudeBuilder) Matches(program string) bool { return programkind.IsClaude(program) }

func (b *claudeBuilder) Build(s *State, in Input, base string) launchcmd.ExecCommand {
	// AutoApprove is injected inside buildClaudeCommand, before the trailing
	// "--" prompt separator -- see that function's comment for why appending
	// it here (after the separator) would be silently swallowed as inert
	// positional text instead of a real flag.
	return s.buildClaudeCommand(in, base)
}

func (b *claudeBuilder) StderrLog(Input) string { return "" }

func (b *claudeBuilder) PromptChannel() promptChannel { return promptChannelArgv }

// piBuilder implements commandBuilder for the pi binary.
type piBuilder struct{}

func (b *piBuilder) Matches(program string) bool { return programkind.IsPi(program) }

func (b *piBuilder) Build(_ *State, in Input, base string) launchcmd.ExecCommand {
	return buildPiCommand(base, in.PiSessionID)
}

// StderrLog keeps pi's stderr out of the visible pane -- pi writes a
// harmless per-project trust-gate diagnostic there on every launch (confirmed
// empirically: the session still reaches "Working..." right after) with
// nothing else in this pipeline able to distinguish it from pi's real TUI
// output. Redirects to a dedicated log file rather than /dev/null, so a
// genuine crash or "command not found" remains discoverable instead of
// silently vanishing. Returns "" (no redirect) if the log path can't be
// resolved, since a resolution failure here means the whole app's logging is
// already broken -- failing open to visibility, not silently to /dev/null.
func (b *piBuilder) StderrLog(in Input) string {
	path, err := PiStderrLogPath(in.Title)
	if err != nil {
		log.ForSession(in.Title).Warn("could not resolve pi stderr log path; leaving stderr unredirected", "err", err)
		return ""
	}
	return path
}

func (b *piBuilder) PromptChannel() promptChannel { return promptChannelNone }

// PiStderrLogPath returns the path to a plain-text file (distinct from the
// session_<id>.log the Logs tab reads, which is JSON-lines and would be
// corrupted by pi's raw stderr text) that captures pi's launch-time stderr.
func PiStderrLogPath(title string) (string, error) {
	logDir, err := log.GetLogDir(log.ConfigToLogConfig(config.LoadConfig()))
	if err != nil {
		return "", fmt.Errorf("failed to resolve log dir: %w", err)
	}
	safeTitle := strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			return r
		}
		return '-'
	}, title)
	return filepath.Join(logDir, fmt.Sprintf("pi-stderr_%s.log", safeTitle)), nil
}

// opencodeBuilder implements commandBuilder for OpenCode.
type opencodeBuilder struct{}

func (b *opencodeBuilder) Matches(program string) bool { return programkind.IsOpencode(program) }

func (b *opencodeBuilder) Build(_ *State, in Input, base string) launchcmd.ExecCommand {
	cmd := programCommand(base)
	if env, ok := opencodeMCPEnv(in); ok {
		cmd.Env = append([]launchcmd.EnvVar{env}, cmd.Env...)
	}
	if in.ResumeSessionID != "" {
		cmd = cmd.With(launchcmd.MustFlag("--session"), launchcmd.Literal(in.ResumeSessionID))
	}
	if in.AutoYes {
		cmd = cmd.With(flagAuto)
	}
	return cmd
}

func (b *opencodeBuilder) StderrLog(Input) string { return "" }

func (b *opencodeBuilder) PromptChannel() promptChannel { return promptChannelNone }

// agyBuilder implements commandBuilder for Antigravity (agy).
type agyBuilder struct{}

func (b *agyBuilder) Matches(program string) bool { return programkind.IsAgy(program) }

func (b *agyBuilder) Build(_ *State, in Input, base string) launchcmd.ExecCommand {
	return resumeAutoCommand(in, base)
}

func (b *agyBuilder) StderrLog(Input) string { return "" }

func (b *agyBuilder) PromptChannel() promptChannel { return promptChannelNone }

// geminiBuilder implements commandBuilder for Gemini CLI.
type geminiBuilder struct{}

func (b *geminiBuilder) Matches(program string) bool { return programkind.IsGemini(program) }

func (b *geminiBuilder) Build(_ *State, in Input, base string) launchcmd.ExecCommand {
	return resumeAutoCommand(in, base)
}

func (b *geminiBuilder) StderrLog(Input) string { return "" }

func (b *geminiBuilder) PromptChannel() promptChannel { return promptChannelNone }

// resumeAutoCommand is the shape agy and gemini share: --resume <id> and --auto.
func resumeAutoCommand(in Input, base string) launchcmd.ExecCommand {
	cmd := programCommand(base)
	if in.ResumeSessionID != "" {
		cmd = cmd.With(flagResume, launchcmd.Literal(in.ResumeSessionID))
	}
	if in.AutoYes {
		cmd = cmd.With(flagAuto)
	}
	return cmd
}

// matchBuilder returns the first builders entry that recognizes program, or nil if none does.
func matchBuilder(program string) commandBuilder {
	for _, b := range builders {
		if b.Matches(program) {
			return b
		}
	}
	return nil
}

// baseCommand returns the program invocation before CLIFlags, ExtraArgs, and
// StderrRedirect are appended: matched.Build's output, or -- when no builder recognizes
// program -- the default shell-quote-and-run-as-is path with AutoApprove's yolo-flag lookup.
func (s *State) baseCommand(in Input, program string, matched commandBuilder) launchcmd.ExecCommand {
	if matched != nil {
		return matched.Build(s, in, program)
	}
	// Each whitespace-separated token is one literal argument (not one whole-string
	// Literal), preserving legitimate multi-word Program values like "sleep 300" while
	// still preventing a metacharacter-bearing token -- e.g. a preset's argv[0] of
	// "true; touch /tmp/pwned" -- from terminating the command and injecting a second one.
	cmd := launchcmd.ExecCommand{Argv: literalFields(program)}
	if in.AutoApprove {
		if flag := programkind.YoloFlagFor(program); flag != "" {
			cmd = cmd.With(launchcmd.Word(flag))
			log.ForSession(in.Title).Debug("auto-approve flag injected", "program", program, "flag", flag)
		}
	}
	return cmd
}

// appendExtras appends cliFlags and each extraArgs element to cmd.
func appendExtras(cmd launchcmd.ExecCommand, cliFlags string, extraArgs []string) launchcmd.ExecCommand {
	cmd = cmd.With(literalFields(cliFlags)...)
	// ExtraArgs elements are each one argument -- never whitespace-split -- so a
	// multi-word element (e.g. a remote-exec fragment like "cd ~/repo && exec claude")
	// survives intact instead of being re-split into several argv positions.
	for _, a := range extraArgs {
		cmd = cmd.With(launchcmd.Literal(a))
	}
	return cmd
}

// literalFields splits s on whitespace into one Literal per token.
func literalFields(s string) []launchcmd.Arg {
	fields := strings.Fields(s)
	args := make([]launchcmd.Arg, len(fields))
	for k, f := range fields {
		args[k] = launchcmd.Literal(f)
	}
	return args
}

// programCommand turns a configured program string into the command's program
// and leading arguments. Text that is more than plain words (an expansion, a
// glob) stays as one RawShell word so a shell still interprets it as before.
func programCommand(program string) launchcmd.ExecCommand {
	cmd, err := launchcmd.ParseProgram(program)
	if err != nil {
		return launchcmd.ExecCommand{Argv: []launchcmd.Arg{launchcmd.RawShell(program)}}
	}
	return cmd
}

var (
	flagResume = launchcmd.MustFlag("--resume")
	flagAuto   = launchcmd.MustFlag("--auto")
)

// buildPiCommand assembles the pi invocation. A session ID, which stapler-squad chooses and
// persists, is passed as --session-id: pi (0.84.x main.js createSessionManager) opens the
// current project's session with that exact ID, or creates one with it when none exists.
// So the first launch and every resume use the same flag, and the ID is known before pi
// writes a file (pi writes none until the first assistant message). --session <id> instead
// exits 1 for an ID without a file. When piSessionID is empty (pi support off) no flag is
// added.
func buildPiCommand(base, piSessionID string) launchcmd.ExecCommand {
	cmd := programCommand(base)
	if piSessionID != "" {
		// piSessionID traces back to persisted PiSessionData; as a Literal it is never
		// interpreted, like ResumeSessionID.
		cmd = cmd.With(launchcmd.MustFlag("--session-id"), launchcmd.Literal(piSessionID))
	}
	return cmd
}
