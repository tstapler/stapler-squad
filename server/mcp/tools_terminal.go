package mcp

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	mcpgo "github.com/mark3labs/mcp-go/mcp"
	mcpserver "github.com/mark3labs/mcp-go/server"
	"github.com/tstapler/stapler-squad/server/mcp/mcpkit"
	"github.com/tstapler/stapler-squad/session"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/launch"
	"github.com/tstapler/stapler-squad/session/writelease"
)

const (
	maxOutputLines = 200
	maxOutputBytes = 10 * 1024 // 10 KB
	maxInputBytes  = 4096

	writeRateLimitPerSec = 1.0
)

// liveInstanceFinder resolves a session ID to its live, already-started
// in-memory Instance — the one with real PTY handles and controller state,
// as opposed to a freshly-reconstructed Instance from Storage.LoadInstances(),
// which always defers Start() (see LoadInstances' doc comment: "so a bulk
// load (server startup) doesn't block") and is therefore never actually
// started when called ad hoc, outside that one-time startup path. See
// BUG-035: every MCP tool that mutates a session's terminal (write_to_session,
// send_control, run_command, steer_session) went through findInstance, which
// called LoadInstances() on every single invocation — meaning any Active
// session's SendKeys call deterministically failed with "instance has not
// been started" regardless of how long the server had been running, because
// the Instance object handed back was never the live one at all.
// services.SessionService.FindLiveInstance already exists and is already the
// documented "use this instead of LoadInstances()" answer; nil-safe (the mcp
// package degrades to LoadInstances() if not wired, matching the pre-fix
// behavior rather than breaking outright).
type liveInstanceFinder interface {
	FindLiveInstance(id string) *instance.Instance
}

// terminalHandlers implements terminal I/O and VCS MCP tools.
type terminalHandlers struct {
	store      session.InstanceStore
	live       liveInstanceFinder // may be nil; see findInstance
	scrollback TerminalScrollback
	writeLim   *tokenBucket // per-session rate limiter for write_to_session
	// capturePane reads the live tmux pane; nil means inst.CapturePaneContent.
	// A seam so tests can supply pane content without a real tmux session.
	capturePane func(inst *instance.Instance) (string, error)
	// diagnoseCheck gates write_to_session/send_control/run_command/
	// steer_session away from a dispatched Diagnose & Nudge session — see
	// diagnose_role_gate.go's denyIfDiagnoseCaller. May be nil (no
	// restriction applied; matches pre-fix behavior).
	diagnoseCheck diagnoseCallerCheck
}

// ReadSessionOutputResult is the response type for read_session_output.
type ReadSessionOutputResult struct {
	mcpkit.MCPResult
	Output     string `json:"output,omitempty"`
	TotalLines int    `json:"total_lines"`
	Truncated  bool   `json:"truncated"`
}

func registerTerminalTools(s *mcpserver.MCPServer, th *terminalHandlers) {
	s.AddTool(
		mcpgo.NewTool("read_session_output",
			mcpgo.WithDescription("Read recent terminal output from a Stapler Squad session. Returns the last N lines of scrollback, ANSI codes stripped by default. Always check the 'truncated' field — if true, there is earlier output not shown. Use the 'lines' parameter (max 200) to retrieve more context."),
			mcpgo.WithString("session_id",
				mcpgo.Description("Session ID (title) of the session"),
				mcpgo.Required(),
			),
			mcpgo.WithNumber("lines",
				mcpgo.Description("Number of lines to return from the end of scrollback (default 50, max 200)"),
				mcpgo.DefaultNumber(50),
				mcpgo.Min(1),
				mcpgo.Max(200),
			),
			mcpgo.WithBoolean("strip_ansi",
				mcpgo.Description("Strip ANSI escape sequences (default true)"),
				mcpgo.DefaultBool(true),
			),
		),
		th.readSessionOutput,
	)

	s.AddTool(
		mcpgo.NewTool("write_to_session",
			mcpgo.WithDescription("Send text input to a running session's terminal. Input is written directly to the session's PTY and reaches the running program (claude, shell, etc.) unfiltered. This tool is fire-and-forget: it returns immediately without waiting for the input to be processed. Use run_command for most cases; use this only when you need to send input without waiting. Rate limited to 1 call per second per session."),
			mcpgo.WithString("session_id",
				mcpgo.Description("Session ID (title) of the session"),
				mcpgo.Required(),
			),
			mcpgo.WithString("input",
				mcpgo.Description("Text to send to the terminal (max 4096 bytes)"),
				mcpgo.Required(),
			),
			mcpgo.WithBoolean("press_enter",
				mcpgo.Description("Append newline after input (default true)"),
				mcpgo.DefaultBool(true),
			),
		),
		withDiagnoseGate(th.diagnoseCheck, "write_to_session", th.writeToSession),
	)

	s.AddTool(
		mcpgo.NewTool("send_control",
			mcpgo.WithDescription("Send a control character to a running session. Use key=\"C\" to interrupt (Ctrl+C) a hung or running process, key=\"D\" for EOF/exit, key=\"Z\" to suspend, key=\"L\" to clear screen. Returns immediately. Follow with read_session_output to confirm effect."),
			mcpgo.WithString("session_id",
				mcpgo.Description("Session ID (title) of the session"),
				mcpgo.Required(),
			),
			mcpgo.WithString("key",
				mcpgo.Description("Control key to send: C (Ctrl+C interrupt), D (Ctrl+D EOF), Z (Ctrl+Z suspend), L (Ctrl+L clear screen)"),
				mcpgo.Required(),
				mcpgo.Enum("C", "D", "Z", "L"),
			),
		),
		withDiagnoseGate(th.diagnoseCheck, "send_control", th.sendControl),
	)

	s.AddTool(
		mcpgo.NewTool("wait_for_output",
			mcpgo.WithDescription("Wait until a pattern appears in the session's terminal output, or until timeout. Returns the matched line and recent output. On timeout, returns matched=false with the last-seen output — this is an expected outcome, not an error. Use run_command for most command execution."),
			mcpgo.WithString("session_id",
				mcpgo.Description("Session ID (title) of the session"),
				mcpgo.Required(),
			),
			mcpgo.WithString("pattern",
				mcpgo.Description("Substring to match in output lines"),
				mcpgo.Required(),
			),
			mcpgo.WithNumber("timeout_seconds",
				mcpgo.Description("How long to wait in seconds (default 30, max 60)"),
				mcpgo.DefaultNumber(30),
				mcpgo.Min(1),
				mcpgo.Max(60),
			),
		),
		th.waitForOutput,
	)

	s.AddTool(
		mcpgo.NewTool("steer_session",
			mcpgo.WithDescription("Send a semantic steering message to a running Stapler Squad agent session. Unlike write_to_session, steer_session always appends a newline so the agent receives the message as a complete input. Use this to redirect an agent mid-task (e.g. 'Focus on the authentication module first'). Not rate-limited — this is a high-level semantic operation."),
			mcpgo.WithString("session_id",
				mcpgo.Description("Session ID (title) of the session"),
				mcpgo.Required(),
			),
			mcpgo.WithString("message",
				mcpgo.Description("Steering message to send to the agent (max 4096 bytes)"),
				mcpgo.Required(),
			),
		),
		withDiagnoseGate(th.diagnoseCheck, "steer_session", th.steerSession),
	)

	s.AddTool(
		mcpgo.NewTool("run_command",
			mcpgo.WithDescription("Send a shell command to a running session and wait for output. Combines write + wait + read in one call. Waits until output stops changing or timeout_seconds elapses, then returns the captured output. Use this for most command execution; use write_to_session + wait_for_output only when you need finer control. Input reaches the PTY unfiltered."),
			mcpgo.WithString("session_id",
				mcpgo.Description("Session ID (title) of the session"),
				mcpgo.Required(),
			),
			mcpgo.WithString("command",
				mcpgo.Description("Shell command to run (max 4096 bytes); newline appended automatically"),
				mcpgo.Required(),
			),
			mcpgo.WithNumber("timeout_seconds",
				mcpgo.Description("How long to wait for output to stabilize (default 30, max 120)"),
				mcpgo.DefaultNumber(30),
				mcpgo.Min(1),
				mcpgo.Max(120),
			),
			mcpgo.WithNumber("lines",
				mcpgo.Description("Lines of output to return (default 50, max 200)"),
				mcpgo.DefaultNumber(50),
				mcpgo.Min(1),
				mcpgo.Max(200),
			),
		),
		withDiagnoseGate(th.diagnoseCheck, "run_command", th.runCommand),
	)
}

// notReadyResult is the SESSION_NOT_READY error for a session with neither
// scrollback nor a capturable live pane (paused, not started, or pane gone).
func notReadyResult(sessionID string) *mcpgo.CallToolResult {
	return mcpkit.ErrResult(mcpkit.ErrSessionNotReady,
		fmt.Sprintf("session %q hasn't produced any terminal output yet", sessionID),
		"The session may be paused, not started, or still starting up. Resume it or wait a moment and retry.")
}

// readOutputBytes returns the session's recent output. Scrollback is only fed
// by terminal stream subscribers (e.g. the web UI), so an MCP-only session has
// an empty scrollback; in that case fall back to capturing the live tmux pane.
// The error is non-nil only when neither source is available.
func (th *terminalHandlers) readOutputBytes(sessionID string, inst *instance.Instance) ([]byte, error) {
	if th.scrollback.CurrentSequence(sessionID) != 0 {
		return th.scrollback.GetRecentBytes(sessionID, maxOutputBytes)
	}
	capture := th.capturePane
	if capture == nil {
		capture = func(i *instance.Instance) (string, error) { return i.Terminal().CapturePaneContentFinal() }
	}
	content, err := capture(inst)
	if err != nil {
		return nil, err
	}
	raw := []byte(content)
	if len(raw) > maxOutputBytes {
		raw = raw[len(raw)-maxOutputBytes:]
	}
	return raw, nil
}

// ---- read_session_output ----

func (th *terminalHandlers) readSessionOutput(_ context.Context, req mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error) {
	args := req.GetArguments()
	sessionID, ok := args["session_id"].(string)
	if !ok || sessionID == "" {
		return mcpkit.ErrResult(mcpkit.ErrInvalidArgument, "session_id is required", ""), nil
	}

	lines := 50
	if v, ok := args["lines"].(float64); ok && v > 0 {
		lines = int(v)
		if lines > maxOutputLines {
			lines = maxOutputLines
		}
	}

	stripANSI := true
	if v, ok := args["strip_ansi"].(bool); ok {
		stripANSI = v
	}

	inst, errRes := th.findInstance(sessionID)
	if errRes != nil {
		return errRes, nil
	}

	raw, err := th.readOutputBytes(sessionID, inst)
	if err != nil {
		return notReadyResult(sessionID), nil
	}

	if stripANSI {
		raw = stripANSI_(raw)
	}

	allLines := splitLines(raw)
	totalLines := len(allLines)
	truncated := false

	if totalLines > lines {
		allLines = allLines[totalLines-lines:]
		truncated = true
	}

	output := launch.RedactMCPProofs(strings.Join(toStringSlice(allLines), "\n"))
	if truncated {
		output = fmt.Sprintf("[... %d lines omitted. Call read_session_output with lines=200 to see earlier output ...]\n", totalLines-lines) + output
	}

	return mcpkit.OkResult(ReadSessionOutputResult{
		MCPResult:  mcpkit.MCPResult{Success: true},
		Output:     output,
		TotalLines: totalLines,
		Truncated:  truncated,
	}), nil
}

// ---- write_to_session ----

// WriteSessionResult is the response for write_to_session.
type WriteSessionResult struct {
	mcpkit.MCPResult
	BytesWritten int `json:"bytes_written"`
}

func (th *terminalHandlers) writeToSession(ctx context.Context, req mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error) {
	args := req.GetArguments()
	sessionID, ok := args["session_id"].(string)
	if !ok || sessionID == "" {
		return mcpkit.ErrResult(mcpkit.ErrInvalidArgument, "session_id is required", ""), nil
	}

	input, ok := args["input"].(string)
	if !ok {
		return mcpkit.ErrResult(mcpkit.ErrInvalidArgument, "input is required", ""), nil
	}
	if len(input) > maxInputBytes {
		return mcpkit.ErrResult("INPUT_TOO_LONG", fmt.Sprintf("input exceeds %d bytes", maxInputBytes), "Reduce input length"), nil
	}

	pressEnter := true
	if v, ok := args["press_enter"].(bool); ok {
		pressEnter = v
	}

	if !th.writeLim.allow(sessionID) {
		return mcpkit.ErrResult("RATE_LIMITED", "write_to_session is limited to 1 call per second per session", "Wait 1 second before retrying"), nil
	}

	inst, errResult_ := th.findInstance(sessionID)
	if errResult_ != nil {
		return errResult_, nil
	}

	// BUG-047: must use writelease.EnterKeySequence ('\r'), not a bare '\n' —
	// the Claude Code CLI's raw-mode TUI only recognizes '\r' as submit.
	// BUG-031: content and the submit keystroke must travel as two separate
	// SendKeys writes (writelease.SubmitDriverContent), never concatenated into
	// one. Both branches are timeout-bounded so a wedged PTY write can't hang
	// this handler indefinitely.
	lease, busy := acquireMCPWriteLease(inst, writelease.LeaseWriterMCP)
	if busy != nil {
		return busy, nil
	}
	var err error
	if pressEnter {
		err = writelease.SubmitContentWithEnter(ctx, inst, lease, input)
	} else {
		err = writelease.SendKeysWithTimeout(ctx, inst, lease, input, writelease.DefaultSendKeysTimeout)
	}
	if err != nil {
		return submitErrResult(err, "input"), nil
	}

	return mcpkit.OkResult(WriteSessionResult{
		MCPResult:    mcpkit.MCPResult{Success: true},
		BytesWritten: len(input),
	}), nil
}

// errWriteInProgress is the retryable MCP code returned while another writer
// (a driver key, a steer, a nudge, a Reply) holds the session's write lease.
const errWriteInProgress = "WRITE_IN_PROGRESS"

// errDialogPending is returned when nothing was typed because a person must answer a dialog first.
const (
	errDialogPending         = "DIALOG_PENDING"
	dialogPendingRemediation = "A person has to answer the session's dialog first. Use read_session_output to see it; send_control key=C cancels it."
)

// acquireMCPWriteLease is every MCP pane-writing tool's acquirer (Story 5.0):
// the second return is the retryable busy result when the lease is held.
func acquireMCPWriteLease(inst *instance.Instance, writer string) (*writelease.HeldLease, *mcpgo.CallToolResult) {
	lease, ok := inst.TryTerminalWriteLease(writer)
	if !ok {
		return nil, mcpkit.ErrResult(errWriteInProgress, writelease.ErrLeaseBusy.Error(), "Retry in a few seconds")
	}
	return lease, nil
}

// submitErrResult maps an error from writelease.SubmitContentWithEnter/
// SendKeysWithTimeout to the
// matching MCP error result, shared by writeToSession, runCommand, and
// steerSession: ErrSubmitNotConfirmed (BUG-031's swallowed-submit case)
// becomes SUBMIT_NOT_CONFIRMED, a context deadline becomes PTY_WRITE_TIMEOUT,
// anything else is a generic internal error. noun names what was being sent
// ("input", "command", "message") for the returned messages.
func submitErrResult(err error, noun string) *mcpgo.CallToolResult {
	if errors.Is(err, writelease.ErrDialogPending) {
		return mcpkit.ErrResult(errDialogPending, err.Error(), dialogPendingRemediation)
	}
	if errors.Is(err, writelease.ErrSubmitNotConfirmed) {
		return mcpkit.ErrResult("SUBMIT_NOT_CONFIRMED", err.Error(),
			fmt.Sprintf("The session's terminal may not have registered the %s. Retry, or check with read_session_output.", noun))
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return mcpkit.ErrResult("PTY_WRITE_TIMEOUT", fmt.Sprintf("timed out writing %s to session PTY", noun),
			"The session may be blocked. Use send_control with key=C to interrupt")
	}
	return mcpkit.ErrResult(mcpkit.ErrInternalError, fmt.Sprintf("send %s failed: %v", noun, err),
		"Check that the session is running and not paused")
}

// ---- send_control ----

var controlChars = map[string]string{
	"C": "\x03", // Ctrl+C
	"D": "\x04", // Ctrl+D
	"Z": "\x1a", // Ctrl+Z
	"L": "\x0c", // Ctrl+L
}

var controlNames = map[string]string{
	"C": "^C",
	"D": "^D",
	"Z": "^Z",
	"L": "^L",
}

// SendControlResult is the response for send_control.
type SendControlResult struct {
	mcpkit.MCPResult
	Sent string `json:"sent"`
}

func (th *terminalHandlers) sendControl(_ context.Context, req mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error) {
	args := req.GetArguments()
	sessionID, ok := args["session_id"].(string)
	if !ok || sessionID == "" {
		return mcpkit.ErrResult(mcpkit.ErrInvalidArgument, "session_id is required", ""), nil
	}

	key, ok := args["key"].(string)
	if !ok || key == "" {
		return mcpkit.ErrResult(mcpkit.ErrInvalidArgument, "key is required (C, D, Z, or L)", ""), nil
	}

	char, ok := controlChars[key]
	if !ok {
		return mcpkit.ErrResult(mcpkit.ErrInvalidArgument, fmt.Sprintf("unknown key %q; must be C, D, Z, or L", key), ""), nil
	}

	inst, errResult_ := th.findInstance(sessionID)
	if errResult_ != nil {
		return errResult_, nil
	}

	lease, busy := acquireMCPWriteLease(inst, writelease.LeaseWriterMCP)
	if busy != nil {
		return busy, nil
	}
	// Ctrl+C can only cancel; EOF, suspend and redraw keys can be read as input by a dialog.
	if char != writelease.CtrlC {
		if err := inst.CheckFreeformWrite(); err != nil {
			lease.Release()
			return mcpkit.ErrResult(errDialogPending, err.Error(), dialogPendingRemediation), nil
		}
	}
	errCh := make(chan error, 1)
	go func() {
		defer lease.Release() // the writing goroutine owns the release
		errCh <- inst.SendKeys(char)
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	select {
	case err := <-errCh:
		if err != nil {
			return mcpkit.ErrResult(mcpkit.ErrInternalError, fmt.Sprintf("send control failed: %v", err), ""), nil
		}
	case <-ctx.Done():
		return mcpkit.ErrResult("PTY_WRITE_TIMEOUT", "timed out writing control character", ""), nil
	}

	return mcpkit.OkResult(SendControlResult{
		MCPResult: mcpkit.MCPResult{Success: true},
		Sent:      controlNames[key],
	}), nil
}

// ---- wait_for_output ----

// WaitForOutputResult is the response for wait_for_output.
type WaitForOutputResult struct {
	mcpkit.MCPResult
	Matched     bool   `json:"matched"`
	MatchedLine string `json:"matched_line,omitempty"`
	Output      string `json:"output"`
	Truncated   bool   `json:"truncated"`
}

func (th *terminalHandlers) waitForOutput(_ context.Context, req mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error) {
	args := req.GetArguments()
	sessionID, ok := args["session_id"].(string)
	if !ok || sessionID == "" {
		return mcpkit.ErrResult(mcpkit.ErrInvalidArgument, "session_id is required", ""), nil
	}

	pattern, ok := args["pattern"].(string)
	if !ok || pattern == "" {
		return mcpkit.ErrResult(mcpkit.ErrInvalidArgument, "pattern is required", ""), nil
	}

	timeoutSecs := 30
	if v, ok := args["timeout_seconds"].(float64); ok && v > 0 {
		timeoutSecs = int(v)
		if timeoutSecs > 60 {
			timeoutSecs = 60
		}
	}

	// Verify session exists.
	instances, err := th.store.LoadInstances()
	if err != nil {
		return mcpkit.ErrResult(mcpkit.ErrInternalError, "failed to load sessions", ""), nil
	}
	found := false
	for _, inst := range instances {
		if inst.MatchesID(sessionID) {
			found = true
			break
		}
	}
	if !found {
		return mcpkit.ErrResult(mcpkit.ErrSessionNotFound, fmt.Sprintf("session %q not found", sessionID), "Use list_sessions to find available sessions"), nil
	}

	deadline := time.Now().Add(time.Duration(timeoutSecs) * time.Second)
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()

	patternLower := strings.ToLower(pattern)

	for {
		raw, readErr := th.scrollback.GetRecentBytes(sessionID, maxOutputBytes)
		if readErr == nil {
			stripped := stripANSI_(raw)
			allLines := splitLines(stripped)

			displayLines := allLines
			truncated := false
			if len(allLines) > 50 {
				displayLines = allLines[len(allLines)-50:]
				truncated = true
			}

			// Search for pattern (case-insensitive substring match).
			var matchedLine string
			matched := false
			for _, lineBytes := range allLines {
				if strings.Contains(strings.ToLower(string(lineBytes)), patternLower) {
					matchedLine = launch.RedactMCPProofs(string(lineBytes))
					matched = true
					break
				}
			}

			if matched {
				output := launch.RedactMCPProofs(strings.Join(toStringSlice(displayLines), "\n"))
				if truncated {
					output = "[... earlier output omitted ...]\n" + output
				}
				return mcpkit.OkResult(WaitForOutputResult{
					MCPResult:   mcpkit.MCPResult{Success: true},
					Matched:     true,
					MatchedLine: matchedLine,
					Output:      output,
					Truncated:   truncated,
				}), nil
			}
		}

		if time.Now().After(deadline) {
			// Return timeout result with last-seen output.
			raw, _ := th.scrollback.GetRecentBytes(sessionID, maxOutputBytes)
			stripped := stripANSI_(raw)
			allLines := splitLines(stripped)
			displayLines := allLines
			truncated := false
			if len(allLines) > 50 {
				displayLines = allLines[len(allLines)-50:]
				truncated = true
			}
			output := launch.RedactMCPProofs(strings.Join(toStringSlice(displayLines), "\n"))
			return mcpkit.OkResult(WaitForOutputResult{
				MCPResult: mcpkit.MCPResult{Success: true, Error: &mcpkit.MCPError{
					Code:    "WAIT_TIMEOUT",
					Message: fmt.Sprintf("pattern %q not found within %d seconds", pattern, timeoutSecs),
				}},
				Matched:   false,
				Output:    output,
				Truncated: truncated,
			}), nil
		}

		<-ticker.C
	}
}

// ---- run_command ----

// RunCommandResult is the response for run_command.
type RunCommandResult struct {
	mcpkit.MCPResult
	Output       string `json:"output"`
	Truncated    bool   `json:"truncated"`
	TimedOut     bool   `json:"timed_out"`
	LastSequence uint64 `json:"last_sequence"`
}

func (th *terminalHandlers) runCommand(ctx context.Context, req mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error) {
	args := req.GetArguments()
	sessionID, ok := args["session_id"].(string)
	if !ok || sessionID == "" {
		return mcpkit.ErrResult(mcpkit.ErrInvalidArgument, "session_id is required", ""), nil
	}

	command, ok := args["command"].(string)
	if !ok || command == "" {
		return mcpkit.ErrResult(mcpkit.ErrInvalidArgument, "command is required", ""), nil
	}
	if len(command) > maxInputBytes {
		return mcpkit.ErrResult("INPUT_TOO_LONG", fmt.Sprintf("command exceeds %d bytes", maxInputBytes), "Reduce command length"), nil
	}

	timeoutSecs := 30
	if v, ok := args["timeout_seconds"].(float64); ok && v > 0 {
		timeoutSecs = int(v)
		if timeoutSecs > 120 {
			timeoutSecs = 120
		}
	}

	lines := 50
	if v, ok := args["lines"].(float64); ok && v > 0 {
		lines = int(v)
		if lines > maxOutputLines {
			lines = maxOutputLines
		}
	}

	inst, errResult_ := th.findInstance(sessionID)
	if errResult_ != nil {
		return errResult_, nil
	}

	// Send the command via writelease.SubmitContentWithEnter (BUG-031/BUG-047):
	// content and the submit keystroke must travel as two separate SendKeys
	// writes, never concatenated into one.
	lease, busy := acquireMCPWriteLease(inst, writelease.LeaseWriterMCP)
	if busy != nil {
		return busy, nil
	}
	if err := writelease.SubmitContentWithEnter(ctx, inst, lease, command); err != nil {
		return submitErrResult(err, "command"), nil
	}

	return th.collectCommandOutput(sessionID, inst, timeoutSecs, lines), nil
}

// collectCommandOutput is run_command's post-submit half: it polls until
// output stops changing (or the timeout), then returns the result. It never
// returns an error result -- the command has already been submitted -- so an
// unreadable pane yields success with empty output.
func (th *terminalHandlers) collectCommandOutput(sessionID string, inst *instance.Instance, timeoutSecs, lines int) *mcpgo.CallToolResult {
	// Poll until output stops changing for 2 consecutive seconds or timeout expires.
	deadline := time.Now().Add(time.Duration(timeoutSecs) * time.Second)
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()

	var prevChecksum uint64
	stableCount := 0
	timedOut := false

	for {
		<-ticker.C

		raw, _ := th.readOutputBytes(sessionID, inst)
		cs := bytesChecksum(raw)

		if cs == prevChecksum {
			stableCount++
			if stableCount >= 2 {
				break
			}
		} else {
			stableCount = 0
			prevChecksum = cs
		}

		if time.Now().After(deadline) {
			timedOut = true
			break
		}
	}

	// The command was already submitted, so never fail here: an unreadable
	// pane yields success with empty output.
	raw, _ := th.readOutputBytes(sessionID, inst)
	stripped := stripANSI_(raw)
	allLines := splitLines(stripped)
	totalLines := len(allLines)
	truncated := false

	if totalLines > lines {
		allLines = allLines[totalLines-lines:]
		truncated = true
	}

	// Get last sequence from a single recent entry.
	lastSeq := th.scrollback.LastEntrySequence(sessionID, 10000)

	output := strings.Join(toStringSlice(allLines), "\n")
	if truncated {
		output = fmt.Sprintf("[... %d lines omitted ...]\n", totalLines-lines) + output
	}

	return mcpkit.OkResult(RunCommandResult{
		MCPResult:    mcpkit.MCPResult{Success: true},
		Output:       output,
		Truncated:    truncated,
		TimedOut:     timedOut,
		LastSequence: lastSeq,
	})
}

// ---- steer_session ----

// SteerSessionResult is the response for steer_session.
type SteerSessionResult struct {
	mcpkit.MCPResult
	SessionID string `json:"session_id"`
	CharsSent int    `json:"chars_sent"`
	Result    string `json:"result,omitempty"` // set when using --resume subprocess
	Method    string `json:"method"`           // "send_keys" or "resume_subprocess"
}

func (th *terminalHandlers) steerSession(ctx context.Context, req mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error) {
	args := req.GetArguments()
	sessionID, ok := args["session_id"].(string)
	if !ok || sessionID == "" {
		return mcpkit.ErrResult(mcpkit.ErrInvalidArgument, "session_id is required", ""), nil
	}

	message, ok := args["message"].(string)
	if !ok || message == "" {
		return mcpkit.ErrResult(mcpkit.ErrInvalidArgument, "message is required", ""), nil
	}
	if len(message) > maxInputBytes {
		return mcpkit.ErrResult("MESSAGE_TOO_LONG", fmt.Sprintf("message exceeds %d bytes", maxInputBytes), "Reduce message length"), nil
	}

	// Strip null bytes to avoid silent corruption via the tmux send-keys path.
	message = strings.ReplaceAll(message, "\x00", "")
	if message == "" {
		return mcpkit.ErrResult(mcpkit.ErrInvalidArgument, "message must be non-empty after sanitization", ""), nil
	}

	inst, errResult_ := th.findInstance(sessionID)
	if errResult_ != nil {
		return errResult_, nil
	}

	// For OneShot sessions that have completed (Stopped) and have a conversation UUID,
	// use claude --resume subprocess instead of PTY send-keys.
	uuid := inst.GetClaudeConversationUUID()
	if inst.OneShot && uuid != "" && inst.GetEffectiveStatus() == domain.Stopped {
		resumeCtx, cancel := context.WithTimeout(ctx, 5*time.Minute)
		defer cancel()
		result, err := inst.RunWithResume(resumeCtx, message)
		if err != nil {
			return mcpkit.ErrResult(mcpkit.ErrInternalError, fmt.Sprintf("resume subprocess failed: %v", err), "Ensure claude CLI is available and session_id is valid"), nil
		}
		return mcpkit.OkResult(SteerSessionResult{
			MCPResult: mcpkit.MCPResult{Success: true},
			SessionID: sessionID,
			CharsSent: len(message),
			Result:    result,
			Method:    "resume_subprocess",
		}), nil
	}

	// Fallback: send via PTY send-keys (interactive sessions or sessions
	// without UUID), via writelease.SubmitContentWithEnter (BUG-031) so content
	// and the submit keystroke travel as two separate SendKeys writes.
	lease, busy := acquireMCPWriteLease(inst, writelease.LeaseWriterMCP)
	if busy != nil {
		return busy, nil
	}
	if err := writelease.SubmitContentWithEnter(ctx, inst, lease, message); err != nil {
		return submitErrResult(err, "message"), nil
	}

	return mcpkit.OkResult(SteerSessionResult{
		MCPResult: mcpkit.MCPResult{Success: true},
		SessionID: sessionID,
		CharsSent: len(message),
		Method:    "send_keys",
	}), nil
}

// ---- helpers ----

// findInstance returns the live, already-started Instance for sessionID
// (BUG-035) — trying th.live first (the real in-memory Instance with PTY/
// controller state), falling back to a LoadInstances() scan only if th.live
// is unwired or doesn't have it tracked (e.g. a session outside the review
// queue poller's scope). The fallback preserves pre-fix behavior for any
// caller relying on LoadInstances()'s broader "every session in storage"
// coverage; it just stops being the *first* and only path for a session that
// IS live.
func (th *terminalHandlers) findInstance(sessionID string) (*instance.Instance, *mcpgo.CallToolResult) {
	if th.live != nil {
		if inst := th.live.FindLiveInstance(sessionID); inst != nil {
			return inst, nil
		}
	}
	instances, err := th.store.LoadInstances()
	if err != nil {
		return nil, mcpkit.ErrResult(mcpkit.ErrInternalError, "failed to load sessions", "")
	}
	for _, inst := range instances {
		if inst.MatchesID(sessionID) {
			return inst, nil
		}
	}
	return nil, mcpkit.ErrResult(mcpkit.ErrSessionNotFound, fmt.Sprintf("session %q not found", sessionID), "Use list_sessions to find available sessions")
}

// stripANSI_ is an alias so we can call stripANSI without shadowing the function
// name inside the package (strip is defined in ansi.go).
func stripANSI_(b []byte) []byte { return stripANSI(b) }

// toStringSlice converts a slice of byte slices to a slice of strings.
func toStringSlice(lines [][]byte) []string {
	out := make([]string, len(lines))
	for i, l := range lines {
		out[i] = string(l)
	}
	return out
}

// bytesChecksum returns a simple FNV-like checksum used for output-stability detection.
func bytesChecksum(b []byte) uint64 {
	var h uint64 = 14695981039346656037
	for _, c := range b {
		h ^= uint64(c)
		h *= 1099511628211
	}
	return h
}
