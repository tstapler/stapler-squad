package launch

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/tstapler/stapler-squad/config"
	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/session/launchcmd"
	"github.com/tstapler/stapler-squad/session/writelease"
)

// defaultPromptFileCleanupDelay is how long promptArg waits before removing a
// temp-file-backed prompt. The file only needs to survive long enough
// for the shell tmux spawns to evaluate the `$(cat ...)` command substitution,
// which happens as part of exec'ing the claude command -- effectively
// immediately after `tmux new-session` returns successfully. The delay is
// generous purely to tolerate a slow/loaded box; it is not a correctness
// requirement, so tests may shrink it (per State) to avoid a real sleep.
const defaultPromptFileCleanupDelay = 30 * time.Second

// promptChannel is how an agent kind accepts a prompt at process start.
type promptChannel int

const (
	// promptChannelNone: the builder never passes the prompt at launch.
	promptChannelNone promptChannel = iota
	// promptChannelArgv: the prompt is the trailing positional argument.
	promptChannelArgv
)

// promptMode is whether the agent runs an interactive TUI or a one-shot `-p` run.
type promptMode int

const (
	promptInteractive promptMode = iota
	promptNonInteractive
)

// PromptDelivery is how the prompt reaches the agent at launch. See ADR-031.
type PromptDelivery int

const (
	// PromptNone: nothing is passed.
	PromptNone PromptDelivery = iota
	// PromptInline: the prompt text is the argv entry.
	PromptInline
	// PromptFileBacked: the argv entry is the contents of a temp file (shell "$(cat f)").
	PromptFileBacked
	// PromptReferenceFile: the argv entry is a short instruction naming a file the agent reads.
	PromptReferenceFile
	// PromptStdin: the prompt file is the process's stdin (one-shot only).
	PromptStdin
)

// choosePromptDelivery is the only place prompt size is compared against a
// limit. size is len(Input.Prompt) in bytes.
func choosePromptDelivery(ch promptChannel, mode promptMode, size int) PromptDelivery {
	switch {
	case size == 0 || ch == promptChannelNone:
		return PromptNone
	case size < writelease.MaxInlinePromptBytes:
		return PromptInline
	case size < launchcmd.MaxArgBytes:
		return PromptFileBacked
	case mode == promptNonInteractive:
		return PromptStdin
	default:
		return PromptReferenceFile
	}
}

var (
	flagAddDir       = launchcmd.MustFlag("--add-dir")
	flagEndOfOptions = launchcmd.MustFlag("--")
)

// largePromptFile names one kind of large-prompt file on disk.
type largePromptFile struct{ kind, ext string }

var (
	referencePromptFile = largePromptFile{kind: "ref", ext: ".md"}
	stdinPromptFile     = largePromptFile{kind: "stdin", ext: ".txt"}
)

// appendPrompt adds in.Prompt to cmd by the delivery choosePromptDelivery
// picks. The "--" separator keeps a prompt starting with "--" from being parsed
// as flags; --add-dir must precede it.
func (s *State) appendPrompt(in Input, cmd launchcmd.ExecCommand, ch promptChannel, mode promptMode) launchcmd.ExecCommand {
	delivery := choosePromptDelivery(ch, mode, len(in.Prompt))
	switch delivery {
	case PromptNone:
		return cmd
	case PromptInline, PromptFileBacked:
		return cmd.With(flagEndOfOptions, s.promptArg(in.Prompt))
	case PromptReferenceFile:
		path, err := s.writeLargePromptFile(in, referencePromptFile)
		if err != nil {
			return loudInlineFallback(in, cmd, err)
		}
		return cmd.With(flagAddDir, launchcmd.Literal(filepath.Dir(path)), flagEndOfOptions, launchcmd.Literal(referenceInstruction(path)))
	case PromptStdin:
		path, err := s.writeLargePromptFile(in, stdinPromptFile)
		if err != nil {
			return loudInlineFallback(in, cmd, err)
		}
		cmd.StdinFile = path
		return cmd
	default:
		panic(fmt.Sprintf("session: unhandled PromptDelivery %d", delivery))
	}
}

// loudInlineFallback keeps the full prompt inline when its file cannot be
// written. At this size the backend rejects the launch, which is the intended
// outcome: a visible start error, never a truncated or dropped prompt.
func loudInlineFallback(in Input, cmd launchcmd.ExecCommand, err error) launchcmd.ExecCommand {
	log.Error("large prompt file could not be written; launch will be rejected rather than truncate the prompt", "session", in.Title, "promptBytes", len(in.Prompt), "err", err)
	return cmd.With(flagEndOfOptions, launchcmd.Literal(in.Prompt))
}

func referenceInstruction(path string) string {
	return "Your complete task instructions are in the file " + path +
		". Read the entire file (in several reads if it is long) and follow it exactly."
}

// writeLargePromptFile writes in.Prompt to a file named from the prompt key and
// the prompt, so repeated Command calls (restore, relaunch) reuse it. It
// lives until CleanupPromptFile, not on a timer, because a relaunch needs it.
func (s *State) writeLargePromptFile(in Input, f largePromptFile) (string, error) {
	sum := sha256.Sum256([]byte(in.PromptKey + "\x00" + in.Prompt))
	dir := promptFileDir()
	if dir == "" {
		dir = os.TempDir()
	}
	path := filepath.Join(dir, "prompt-"+f.kind+"-"+hex.EncodeToString(sum[:8])+f.ext)
	if st, err := os.Stat(path); err == nil && st.Size() == int64(len(in.Prompt)) {
		s.promptFile.Store(&path)
		return path, nil
	}
	if err := os.WriteFile(path, []byte(in.Prompt), 0o600); err != nil {
		return "", fmt.Errorf("write prompt file: %w", err)
	}
	s.promptFile.Store(&path)
	return path, nil
}

// promptFileDir resolves config.Config.PromptCacheDirOrDefault()
// (~/.stapler-squad/prompt-cache) and ensures it exists. Falls back to "" (the
// OS default temp dir, via os.CreateTemp's own behavior) if resolution or
// creation fails, mirroring promptArg's existing degrade-to-inline pattern of
// never letting a filesystem hiccup here block session launch.
func promptFileDir() string {
	dir, err := config.LoadConfig().PromptCacheDirOrDefault()
	if err != nil {
		log.Warn("promptFileDir: failed to resolve prompt cache dir, using OS temp dir", "err", err)
		return ""
	}
	if err := os.MkdirAll(dir, 0o750); err != nil {
		log.Warn("promptFileDir: failed to create prompt cache dir, using OS temp dir", "dir", dir, "err", err)
		return ""
	}
	return dir
}

// promptArg returns the shell syntax used to supply prompt as the trailing
// positional argument to claude. Short prompts are shell-quoted inline;
// prompts at or above maxInlinePromptBytes are written to a temp file and
// referenced via `"$(cat '<path>')"` instead, because tmux's new-session
// command-length limit applies to the literal command string before any
// shell runs -- a large inline prompt blows that budget regardless of
// quoting, while the substitution (and the real content) only expands later,
// in the shell tmux spawns. Falls back to the inline form on temp-file
// failure. Note: command substitution strips trailing newlines from the
// prompt, which is semantically inert for an LLM prompt and accepted as-is.
func (s *State) promptArg(prompt string) launchcmd.Arg {
	if len(prompt) < writelease.MaxInlinePromptBytes {
		return launchcmd.Literal(prompt)
	}
	f, err := os.CreateTemp(promptFileDir(), "prompt-*.txt")
	if err != nil {
		log.Warn("promptArg: failed to create temp file for large prompt, embedding inline", "err", err, "promptBytes", len(prompt))
		return launchcmd.Literal(prompt)
	}
	path := f.Name()
	if _, writeErr := f.WriteString(prompt); writeErr != nil {
		_ = f.Close()
		_ = os.Remove(path)
		log.Warn("promptArg: failed to write temp prompt file, embedding inline", "err", writeErr, "promptBytes", len(prompt))
		return launchcmd.Literal(prompt)
	}
	if closeErr := f.Close(); closeErr != nil {
		_ = os.Remove(path)
		log.Warn("promptArg: failed to close temp prompt file, embedding inline", "err", closeErr, "promptBytes", len(prompt))
		return launchcmd.Literal(prompt)
	}
	s.promptFile.Store(&path)
	// This timer is a fallback safety net, not the primary cleanup path:
	// the session's Destroy removes the file immediately via CleanupPromptFile.
	// The timer still exists for cases Destroy never runs (process crash,
	// or a session that's replaced by a later promptArg call before it is
	// ever destroyed).
	delay := defaultPromptFileCleanupDelay
	if s.promptCleanupDelay > 0 {
		delay = s.promptCleanupDelay
	}
	go func() {
		time.Sleep(delay)
		if rmErr := os.Remove(path); rmErr != nil && !os.IsNotExist(rmErr) {
			log.Warn("promptArg: failed to clean up temp prompt file", "path", path, "err", rmErr)
		}
	}()
	return launchcmd.FileContents(path)
}

// CleanupPromptFile removes the most recently created temp-file-backed prompt,
// if any. Called at session teardown so the file is removed promptly rather
// than relying solely on the background timer.
func (s *State) CleanupPromptFile() {
	pathPtr := s.promptFile.Swap(nil)
	if pathPtr == nil {
		return
	}
	if rmErr := os.Remove(*pathPtr); rmErr != nil && !os.IsNotExist(rmErr) {
		log.Warn("cleanupPromptFile: failed to remove temp prompt file", "path", *pathPtr, "err", rmErr)
	}
}
