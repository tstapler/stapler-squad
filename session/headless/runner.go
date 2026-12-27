// Package headless provides a subprocess-based interface for running claude -p
// headlessly. It manages session pools for prefix-cache reuse, streaming output,
// and clean subprocess lifecycle management.
package headless

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log"
	"os"
	"strings"

	"github.com/tstapler/stapler-squad/executor"
)

// StreamChunk is a single unit of output from a headless LLM call.
type StreamChunk struct {
	Text    string
	Err     error
	Done    bool
	CostUSD float64 // this call's cost, set on the final chunk
	Priced  bool    // whether CostUSD is this call's real cost
	// ConversationID is the Claude session_id of the call (its transcript's file
	// name); set only on the final chunk of a successful call.
	ConversationID string
}

// ClaudeRunner abstracts how claude -p subprocesses are started.
// Implementors: ProcessRunner (real), FakeRunner (tests).
type ClaudeRunner interface {
	// Run starts claude -p with the given args. stdin provides the user prompt so
	// it does not appear in /proc/<pid>/cmdline. Returns a ReadCloser for stdout,
	// a stop function to kill the process, and an error if the process fails to start.
	// The caller must call stop() to release resources even when the ReadCloser is drained.
	Run(ctx context.Context, args []string, stdin io.Reader) (stdout io.ReadCloser, stop func() error, err error)
}

// Error sentinels returned in StreamChunk.Err or from CallBlocking.
var (
	// ErrClaudeNotFound is returned when the claude binary is not in PATH.
	ErrClaudeNotFound = errors.New("claude binary not found in PATH")
	// ErrSubprocessStart is wrapped around the error returned when ClaudeRunner.Run
	// itself fails to start the subprocess — os.Pipe() failing under fd exhaustion,
	// or cmd.Start() failing under ENOMEM/ENOENT/EACCES — as opposed to the
	// subprocess starting and later exiting non-zero. This happens before any
	// StreamChunk is ever produced, so CallBlocking's raw return is always "" for
	// this failure mode (there is nothing to capture). classifyHeadlessCallError
	// (server/services/backlog_service_triage.go) matches this sentinel so the
	// failure is bucketed as "subprocess_start_error" in logs instead of falling
	// through to an undiagnosable "other".
	ErrSubprocessStart = errors.New("headless subprocess failed to start")
	// ErrPoolSaturated is returned when a call never got a shot at running the LLM
	// subprocess: it waited for a concurrency-pool slot until maxQueueWait
	// (caller.go) elapsed, without the caller's own ctx expiring first. Distinct
	// from a genuine subprocess timeout so classifyHeadlessCallError
	// (server/services/backlog_service_triage.go) can bucket "starved behind
	// other concurrent calls" separately from "ran and hung" — see BUG-093.
	ErrPoolSaturated = errors.New("headless pool: timed out waiting for a concurrency slot")
	// ErrIdleTimeout is returned when a stream-json subprocess produced no new
	// output line for idleTimeout (pool.go) — a real progress signal, distinct
	// from the caller's own ctx deadline, so classifyHeadlessCallError can bucket
	// "genuinely stalled" separately from "hit the ceiling while still active."
	ErrIdleTimeout = errors.New("headless pool: no output for the idle timeout window")
	// ErrOutputCapExceeded is returned when a subprocess's cumulative
	// stream-json output exceeds maxCallOutputBytes (pool.go) — a memory
	// safeguard independent of idleTimeout for a long-running, non-idle stream.
	ErrOutputCapExceeded = errors.New("headless pool: cumulative output exceeded the byte cap")
)

// ProcessRunner implements ClaudeRunner using executor.StartProcess.
type ProcessRunner struct {
	claudeBin       string
	workDir         string // optional working directory; empty = inherit from parent
	allowedTools    string // optional --allowedTools value; empty = not passed
	permissionMode  string // optional --permission-mode value; empty = not passed
	disallowedTools string // optional --disallowedTools value; empty = not passed
	// mcpConfig, when set, is the call's only MCP configuration — see WithMCPConfig.
	mcpConfig string
	// noTools strips every built-in tool, MCP server, and skill from the call — see WithNoTools.
	noTools bool
	// interpreter, when non-empty, is exec'd instead of claudeBin, with claudeBin
	// prepended to argv. Opt-in, test-only — see NewShellWrappedProcessRunnerForTesting
	// in fake_runner.go. Zero value for every production ProcessRunner.
	interpreter string
	// extraEnv is appended to the filtered environment (later entries win), e.g.
	// ANTHROPIC_BASE_URL for the consolette backend. Empty for the claude backend.
	extraEnv []string
}

// WithWorkDir returns a copy of this ProcessRunner that sets the subprocess working
// directory to workDir, preserving any existing allowedTools/permissionMode/
// disallowedTools. Used by CallBlocking for per-call directory override.
func (r *ProcessRunner) WithWorkDir(workDir string) *ProcessRunner {
	cp := *r
	cp.workDir = workDir
	return &cp
}

// WithToolAccess returns a copy of this ProcessRunner with allowedTools/permissionMode/
// disallowedTools set, preserving any existing workDir.
func (r *ProcessRunner) WithToolAccess(allowedTools, permissionMode, disallowedTools string) *ProcessRunner {
	cp := *r
	cp.allowedTools = allowedTools
	cp.permissionMode = permissionMode
	cp.disallowedTools = disallowedTools
	return &cp
}

// WithMCPConfig returns a copy of this ProcessRunner whose calls load MCP servers from config
// only (a file path or inline JSON).
func (r *ProcessRunner) WithMCPConfig(config string) *ProcessRunner {
	cp := *r
	cp.mcpConfig = config
	return &cp
}

// WithNoTools returns a copy of this ProcessRunner whose calls can only emit text: all
// built-in tools are disabled (--tools ""), only MCP servers named by --mcp-config are
// loaded (none are passed, --strict-mcp-config), and skills are off. Unlike
// allowedTools/disallowedTools this does not rely on permission-mode semantics — there is
// no tool to grant or deny. It overrides any allowedTools/disallowedTools already set.
func (r *ProcessRunner) WithNoTools() *ProcessRunner {
	cp := *r
	cp.noTools = true
	cp.allowedTools, cp.disallowedTools = "", ""
	return &cp
}

// toolAccessArgs returns the --allowedTools/--permission-mode/--disallowedTools flag
// pairs for r's configured values, in that order.
func (r *ProcessRunner) toolAccessArgs() []string {
	if r.noTools {
		return []string{"--tools", "", "--strict-mcp-config", "--disable-slash-commands"}
	}
	var extra []string
	if r.mcpConfig != "" {
		extra = append(extra, "--mcp-config", r.mcpConfig, "--strict-mcp-config")
	}
	if r.allowedTools != "" {
		extra = append(extra, "--allowedTools", r.allowedTools)
	}
	if r.permissionMode != "" {
		extra = append(extra, "--permission-mode", r.permissionMode)
	}
	if r.disallowedTools != "" {
		extra = append(extra, "--disallowedTools", r.disallowedTools)
	}
	return extra
}

// claudeAllowedEnvPrefixes lists the env-var prefixes that are forwarded to the
// claude subprocess. Everything else is stripped to avoid leaking credentials,
// database URLs, or other secrets from the parent process.
var claudeAllowedEnvPrefixes = []string{
	"HOME=", "PATH=", "USER=", "LOGNAME=", "SHELL=",
	"TMPDIR=", "TEMP=", "TMP=",
	"XDG_", "CLAUDE_", "ANTHROPIC_",
	"LANG=", "LANGUAGE=", "LC_",
}

// filteredEnv returns os.Environ() with only the vars that match claudeAllowedEnvPrefixes.
func filteredEnv() []string {
	all := os.Environ()
	out := make([]string, 0, len(all))
	for _, kv := range all {
		for _, prefix := range claudeAllowedEnvPrefixes {
			if strings.HasPrefix(kv, prefix) {
				out = append(out, kv)
				break
			}
		}
	}
	return out
}

// Run starts the claude binary with args and returns a ReadCloser for stdout.
// stdin provides the user prompt to the subprocess so it does not appear in
// /proc/<pid>/cmdline. The stop function terminates the subprocess and must
// always be called.
func (r *ProcessRunner) Run(ctx context.Context, args []string, stdin io.Reader) (io.ReadCloser, func() error, error) {
	args = append(args, r.toolAccessArgs()...)
	var stderrBuf bytes.Buffer
	opts := []executor.ProcessOption{
		executor.WithNewSession(),
		executor.WithProcessReplaceEnv(append(filteredEnv(), r.extraEnv...)),
		executor.WithConsumeStderr(&stderrBuf),
	}
	if r.workDir != "" {
		opts = append(opts, executor.WithProcessDir(r.workDir))
	}
	if stdin != nil {
		opts = append(opts, executor.WithProcessStdin(stdin))
	}
	name := r.claudeBin
	if r.interpreter != "" {
		name = r.interpreter
		args = append([]string{r.claudeBin}, args...)
	}
	proc, err := executor.StartProcess(ctx, name, args, opts...)
	if err != nil {
		return nil, nil, err
	}

	stdout := proc.Stdout()
	stop := func() error {
		stopErr := proc.Stop()
		if s := strings.TrimSpace(stderrBuf.String()); s != "" {
			log.Printf("ERROR: claude headless stderr: %s", s)
		}
		return stopErr
	}
	return io.NopCloser(stdout), stop, nil
}
