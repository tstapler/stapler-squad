package mcp

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	mcpgo "github.com/mark3labs/mcp-go/mcp"

	"github.com/tstapler/stapler-squad/server/mcp/internal/mcptest"
	"github.com/tstapler/stapler-squad/server/mcp/mcpkit"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/instance/fields"
	"github.com/tstapler/stapler-squad/session/sendkeysguard"
	"github.com/tstapler/stapler-squad/session/streamhub"
	"github.com/tstapler/stapler-squad/session/writelease"
)

// TestMCPPackage_NoDirectSendKeysPlusEnterConcatenation is the server/mcp
// instance of the BUG-031 structural guard (see sendkeysguard's doc comment
// and session/pane_submit_test.go's sibling test) — the single-write pattern
// this guards against was originally reintroduced here, in writeToSession,
// runCommand, and steerSession, not in the session package.
func TestMCPPackage_NoDirectSendKeysPlusEnterConcatenation(t *testing.T) {
	t.Parallel()
	for _, dir := range mcpSourceDirs {
		sendkeysguard.CheckNoSingleWriteEnterConcatenation(t, dir)
	}
}

// TestSubmitErrResult_MapsErrSubmitNotConfirmedToDistinctErrorCode is the
// direct AC-5 test: a swallowed submit (writelease.ErrSubmitNotConfirmed) must
// surface as an explicit, distinguishable error — not the generic internal
// error every other SendKeys failure gets, and not success.
func TestSubmitErrResult_MapsErrSubmitNotConfirmedToDistinctErrorCode(t *testing.T) {
	res := submitErrResult(writelease.ErrSubmitNotConfirmed, "message")
	m := mcptest.ParseResult(t, res)

	if success, _ := m["success"].(bool); success {
		t.Fatal("expected success=false for a swallowed submit")
	}
	errObj, _ := m["error"].(map[string]interface{})
	if errObj == nil {
		t.Fatal("expected error object in result")
	}
	if code, _ := errObj["code"].(string); code != "SUBMIT_NOT_CONFIRMED" {
		t.Errorf("expected code SUBMIT_NOT_CONFIRMED, got %q", code)
	}
}

// TestSubmitErrResult_MapsDeadlineExceededToTimeoutCode proves the timeout
// path is distinguishable from both a swallowed submit and a generic failure.
func TestSubmitErrResult_MapsDeadlineExceededToTimeoutCode(t *testing.T) {
	res := submitErrResult(context.DeadlineExceeded, "command")
	m := mcptest.ParseResult(t, res)

	errObj, _ := m["error"].(map[string]interface{})
	if errObj == nil {
		t.Fatal("expected error object in result")
	}
	if code, _ := errObj["code"].(string); code != "PTY_WRITE_TIMEOUT" {
		t.Errorf("expected code PTY_WRITE_TIMEOUT, got %q", code)
	}
}

// TestSubmitErrResult_MapsOtherErrorsToInternalError verifies the fallback
// case doesn't silently masquerade as one of the two distinct error codes.
func TestSubmitErrResult_MapsOtherErrorsToInternalError(t *testing.T) {
	res := submitErrResult(fmt.Errorf("pty closed"), "input")
	m := mcptest.ParseResult(t, res)

	errObj, _ := m["error"].(map[string]interface{})
	if errObj == nil {
		t.Fatal("expected error object in result")
	}
	if code, _ := errObj["code"].(string); code != mcpkit.ErrInternalError {
		t.Errorf("expected code %q, got %q", mcpkit.ErrInternalError, code)
	}
}

// TestReadOutputLineCap verifies that readSessionOutput respects the lines cap
// and sets truncated=true / total_lines correctly when there is more output
// than the requested line count.  (U-4.4)
func TestReadOutputLineCap(t *testing.T) {
	mgr := makeScrollbackMgr(t)
	sessionID := "test-session"

	// Populate 250 lines.
	var buf strings.Builder
	for i := 0; i < 250; i++ {
		fmt.Fprintf(&buf, "line %d\n", i)
	}
	if err := mgr.AppendOutput(sessionID, []byte(buf.String())); err != nil {
		t.Fatalf("AppendOutput: %v", err)
	}

	store := &mcptest.StubStore{Instances: []*instance.Instance{instance.NewWithData(fields.Data{Title: sessionID})}}
	th := &terminalHandlers{
		store:      store,
		scrollback: mgr,
		writeLim:   newTokenBucket(10, 10),
	}

	// Request 200 lines.
	req := mcptest.MakeToolReq(map[string]interface{}{
		"session_id": sessionID,
		"lines":      float64(200),
	})
	result, err := th.readSessionOutput(context.Background(), req)
	if err != nil {
		t.Fatalf("readSessionOutput returned unexpected Go error: %v", err)
	}

	m := mcptest.ParseResult(t, result)

	if success, _ := m["success"].(bool); !success {
		t.Fatalf("expected success=true, got false; result=%v", m)
	}

	truncated, _ := m["truncated"].(bool)
	if !truncated {
		t.Error("expected truncated=true, got false")
	}

	totalLines, _ := m["total_lines"].(float64)
	if int(totalLines) != 250 {
		t.Errorf("expected total_lines=250, got %v", totalLines)
	}

	output, _ := m["output"].(string)
	// The first line should be the truncation marker.
	if !strings.Contains(output, "lines omitted") {
		t.Errorf("expected truncation marker in output, got: %q", output[:min(len(output), 200)])
	}
	// Count the non-marker lines in the output.
	outputLines := strings.Split(strings.TrimSuffix(output, "\n"), "\n")
	// First line is the marker; the remaining 200 should be data lines.
	dataLines := 0
	for _, l := range outputLines {
		if !strings.Contains(l, "lines omitted") {
			dataLines++
		}
	}
	if dataLines != 200 {
		t.Errorf("expected 200 data lines, got %d", dataLines)
	}
}

// TestReadOutputSessionNotFound verifies that readSessionOutput returns a
// SESSION_NOT_FOUND error when the session does not exist.  (U-1.5 terminal)
func TestReadOutputSessionNotFound(t *testing.T) {
	store := &mcptest.StubStore{}
	th := &terminalHandlers{
		store:      store,
		scrollback: makeScrollbackMgr(t),
		writeLim:   newTokenBucket(10, 10),
	}

	req := mcptest.MakeToolReq(map[string]interface{}{"session_id": "ghost"})
	result, err := th.readSessionOutput(context.Background(), req)
	if err != nil {
		t.Fatalf("readSessionOutput returned unexpected Go error: %v", err)
	}

	m := mcptest.ParseResult(t, result)

	if success, _ := m["success"].(bool); success {
		t.Error("expected success=false, got true")
	}

	errObj, _ := m["error"].(map[string]interface{})
	if errObj == nil {
		t.Fatal("expected error object in result")
	}
	code, _ := errObj["code"].(string)
	if code != mcpkit.ErrSessionNotFound {
		t.Errorf("expected error code %q, got %q", mcpkit.ErrSessionNotFound, code)
	}
}

// TestReadOutputSucceeds_When_ReadyWithNoNewBytes verifies a session whose
// scrollback sequence has already advanced (has emitted at least one byte
// since creation) is never flagged SESSION_NOT_READY, even when the most
// recent read finds no output -- e.g. a command like `true` that legitimately
// prints nothing.
func TestReadOutputSucceeds_When_ReadyWithNoNewBytes(t *testing.T) {
	mgr := makeScrollbackMgr(t)
	sessionID := "ready-session"
	if err := mgr.AppendOutput(sessionID, []byte("$ ")); err != nil {
		t.Fatalf("AppendOutput: %v", err)
	}

	store := &mcptest.StubStore{Instances: []*instance.Instance{instance.NewWithData(fields.Data{Title: sessionID})}}
	th := &terminalHandlers{
		store:      store,
		scrollback: mgr,
		writeLim:   newTokenBucket(10, 10),
	}

	req := mcptest.MakeToolReq(map[string]interface{}{"session_id": sessionID})
	result, err := th.readSessionOutput(context.Background(), req)
	if err != nil {
		t.Fatalf("readSessionOutput returned unexpected Go error: %v", err)
	}

	m := mcptest.ParseResult(t, result)
	if success, _ := m["success"].(bool); !success {
		t.Fatalf("expected success=true, got false; result=%v", m)
	}
}

// fakePane returns a capturePane seam yielding fixed content, standing in for a
// live tmux pane so the MCP-only (no stream subscriber) path is testable.
func fakePane(content string, err error) func(*instance.Instance) (string, error) {
	return func(*instance.Instance) (string, error) { return content, err }
}

// TestReadSessionOutput_NoStreamSubscriber_FallsBackToPane: scrollback is empty
// (nothing ever called AppendOutput) but the pane has output -> return it.
func TestReadSessionOutput_NoStreamSubscriber_FallsBackToPane(t *testing.T) {
	sessionID := "mcp-only"
	th := &terminalHandlers{
		store:       &mcptest.StubStore{Instances: []*instance.Instance{instance.NewWithData(fields.Data{Title: sessionID})}},
		scrollback:  makeScrollbackMgr(t),
		writeLim:    newTokenBucket(10, 10),
		capturePane: fakePane("$ echo hi\nRUN_MARKER_9917\n$ ", nil),
	}
	result, err := th.readSessionOutput(context.Background(), mcptest.MakeToolReq(map[string]interface{}{"session_id": sessionID}))
	if err != nil {
		t.Fatalf("unexpected Go error: %v", err)
	}
	m := mcptest.ParseResult(t, result)
	if success, _ := m["success"].(bool); !success {
		t.Fatalf("expected success=true, got %v", m)
	}
	if out, _ := m["output"].(string); !strings.Contains(out, "RUN_MARKER_9917") {
		t.Errorf("expected output to contain marker, got %q", out)
	}
}

// TestReadSessionOutput_PrefersScrollbackOverPane: a non-empty scrollback wins.
func TestReadSessionOutput_PrefersScrollbackOverPane(t *testing.T) {
	mgr := makeScrollbackMgr(t)
	sessionID := "has-scrollback"
	if err := mgr.AppendOutput(sessionID, []byte("FROM_SCROLLBACK\n")); err != nil {
		t.Fatal(err)
	}
	th := &terminalHandlers{
		store:       &mcptest.StubStore{Instances: []*instance.Instance{instance.NewWithData(fields.Data{Title: sessionID})}},
		scrollback:  mgr,
		writeLim:    newTokenBucket(10, 10),
		capturePane: fakePane("FROM_PANE", nil),
	}
	result, _ := th.readSessionOutput(context.Background(), mcptest.MakeToolReq(map[string]interface{}{"session_id": sessionID}))
	out, _ := mcptest.ParseResult(t, result)["output"].(string)
	if !strings.Contains(out, "FROM_SCROLLBACK") || strings.Contains(out, "FROM_PANE") {
		t.Errorf("expected scrollback output only, got %q", out)
	}
}

// TestReadOutputSessionNotReady: no scrollback and no capturable pane (paused
// or not started) still yields a clear SESSION_NOT_READY error, not empty output.
func TestReadOutputSessionNotReady(t *testing.T) {
	sessionID := "not-ready-session"
	th := &terminalHandlers{
		store:       &mcptest.StubStore{Instances: []*instance.Instance{instance.NewWithData(fields.Data{Title: sessionID})}},
		scrollback:  makeScrollbackMgr(t),
		writeLim:    newTokenBucket(10, 10),
		capturePane: fakePane("", streamhub.ErrSessionNotStarted),
	}
	result, err := th.readSessionOutput(context.Background(), mcptest.MakeToolReq(map[string]interface{}{"session_id": sessionID}))
	if err != nil {
		t.Fatalf("unexpected Go error: %v", err)
	}
	m := mcptest.ParseResult(t, result)
	if success, _ := m["success"].(bool); success {
		t.Error("expected success=false")
	}
	errObj, _ := m["error"].(map[string]interface{})
	if errObj == nil || errObj["code"] != mcpkit.ErrSessionNotReady {
		t.Errorf("expected error code %q, got %v", mcpkit.ErrSessionNotReady, errObj)
	}
}

// TestReadOutputSessionNotReady_RealUnstartedInstance exercises the default
// (non-seam) capture path against a real, never-started Instance.
func TestReadOutputSessionNotReady_RealUnstartedInstance(t *testing.T) {
	sessionID := "unstarted"
	th := &terminalHandlers{
		store:      &mcptest.StubStore{Instances: []*instance.Instance{instance.NewWithData(fields.Data{Title: sessionID})}},
		scrollback: makeScrollbackMgr(t),
		writeLim:   newTokenBucket(10, 10),
	}
	result, _ := th.readSessionOutput(context.Background(), mcptest.MakeToolReq(map[string]interface{}{"session_id": sessionID}))
	errObj, _ := mcptest.ParseResult(t, result)["error"].(map[string]interface{})
	if errObj == nil || errObj["code"] != mcpkit.ErrSessionNotReady {
		t.Errorf("expected error code %q, got %v", mcpkit.ErrSessionNotReady, errObj)
	}
}

// TestCollectCommandOutput_NoStreamSubscriber_ReturnsMarker: run_command's
// post-submit half returns success with the pane's marker despite empty scrollback.
func TestCollectCommandOutput_NoStreamSubscriber_ReturnsMarker(t *testing.T) {
	th := &terminalHandlers{
		scrollback:  makeScrollbackMgr(t),
		capturePane: fakePane("$ echo RUN_MARKER_9917\nRUN_MARKER_9917\n$ ", nil),
	}
	m := mcptest.ParseResult(t, th.collectCommandOutput("mcp-only", &instance.Instance{}, 10, 50))
	if success, _ := m["success"].(bool); !success {
		t.Fatalf("expected success=true, got %v", m)
	}
	if out, _ := m["output"].(string); !strings.Contains(out, "RUN_MARKER_9917") {
		t.Errorf("expected marker in output, got %q", out)
	}
}

// TestCollectCommandOutput_NeverNotReadyAfterSubmit: an unreadable pane or an
// empty pane after a successful submit is success with empty output.
func TestCollectCommandOutput_NeverNotReadyAfterSubmit(t *testing.T) {
	for name, capture := range map[string]func(*instance.Instance) (string, error){
		"empty pane":      fakePane("", nil),
		"capture failure": fakePane("", streamhub.ErrSessionNotStarted),
	} {
		t.Run(name, func(t *testing.T) {
			th := &terminalHandlers{scrollback: makeScrollbackMgr(t), capturePane: capture}
			m := mcptest.ParseResult(t, th.collectCommandOutput("s", &instance.Instance{}, 10, 50))
			if success, _ := m["success"].(bool); !success {
				t.Fatalf("expected success=true, got %v", m)
			}
			if out, _ := m["output"].(string); out != "" {
				t.Errorf("expected empty output, got %q", out)
			}
		})
	}
}

// TestWriteInputLengthCap verifies that writeToSession rejects inputs longer
// than maxInputBytes with an INPUT_TOO_LONG error.  (U-4.9)
func TestWriteInputLengthCap(t *testing.T) {
	store := &mcptest.StubStore{Instances: []*instance.Instance{instance.NewWithData(fields.Data{Title: "s1"})}}
	th := &terminalHandlers{
		store:      store,
		scrollback: makeScrollbackMgr(t),
		writeLim:   newTokenBucket(10, 10),
	}

	oversized := strings.Repeat("x", maxInputBytes+1) // 4097 bytes
	req := mcptest.MakeToolReq(map[string]interface{}{
		"session_id": "s1",
		"input":      oversized,
	})
	result, err := th.writeToSession(context.Background(), req)
	if err != nil {
		t.Fatalf("writeToSession returned unexpected Go error: %v", err)
	}

	m := mcptest.ParseResult(t, result)

	if success, _ := m["success"].(bool); success {
		t.Error("expected success=false for oversized input, got true")
	}

	errObj, _ := m["error"].(map[string]interface{})
	if errObj == nil {
		t.Fatal("expected error object in result")
	}
	code, _ := errObj["code"].(string)
	if code != "INPUT_TOO_LONG" {
		t.Errorf("expected error code INPUT_TOO_LONG, got %q", code)
	}
}

// TestSendControlBytes verifies that the controlChars and controlNames maps
// contain the expected byte sequences and display names.  (U-4.12)
func TestSendControlBytes(t *testing.T) {
	cases := []struct {
		key  string
		char string
		name string
	}{
		{"C", "\x03", "^C"},
		{"D", "\x04", "^D"},
		{"Z", "\x1a", "^Z"},
		{"L", "\x0c", "^L"},
	}
	for _, c := range cases {
		got, ok := controlChars[c.key]
		if !ok {
			t.Errorf("controlChars[%q]: key missing", c.key)
			continue
		}
		if got != c.char {
			t.Errorf("controlChars[%q]=%q, want %q", c.key, got, c.char)
		}
		name, ok := controlNames[c.key]
		if !ok {
			t.Errorf("controlNames[%q]: key missing", c.key)
			continue
		}
		if name != c.name {
			t.Errorf("controlNames[%q]=%q, want %q", c.key, name, c.name)
		}
	}
	// "X" is not a valid control key.
	if _, ok := controlChars["X"]; ok {
		t.Error("controlChars should not contain key 'X'")
	}
}

// TestWaitForOutputTimeout verifies that waitForOutput times out after the
// requested seconds when the pattern is absent.  (U-4.14)
func TestWaitForOutputTimeout(t *testing.T) {
	mgr := makeScrollbackMgr(t)
	sessionID := "s1"
	if err := mgr.AppendOutput(sessionID, []byte("some output\n")); err != nil {
		t.Fatalf("AppendOutput: %v", err)
	}

	store := &mcptest.StubStore{Instances: []*instance.Instance{instance.NewWithData(fields.Data{Title: sessionID})}}
	th := &terminalHandlers{
		store:      store,
		scrollback: mgr,
		writeLim:   newTokenBucket(10, 10),
	}

	start := time.Now()
	req := mcptest.MakeToolReq(map[string]interface{}{
		"session_id":      sessionID,
		"pattern":         "DONE",
		"timeout_seconds": float64(2),
	})
	result, err := th.waitForOutput(context.Background(), req)
	elapsed := time.Since(start)

	if err != nil {
		t.Fatalf("waitForOutput returned unexpected Go error: %v", err)
	}

	// Should have taken roughly 2 seconds (allow 1.5s–6s for slow CI).
	if elapsed < 1500*time.Millisecond {
		t.Errorf("timeout too fast: elapsed=%v, want >= 1.5s", elapsed)
	}
	if elapsed > 6*time.Second {
		t.Errorf("timeout too slow: elapsed=%v, want <= 6s", elapsed)
	}

	m := mcptest.ParseResult(t, result)

	// Handler returns success=true even on timeout (timeout is a normal outcome).
	if success, _ := m["success"].(bool); !success {
		t.Error("expected success=true on timeout result")
	}

	matched, _ := m["matched"].(bool)
	if matched {
		t.Error("expected matched=false on timeout")
	}

	errObj, _ := m["error"].(map[string]interface{})
	if errObj == nil {
		t.Fatal("expected error object with WAIT_TIMEOUT code")
	}
	code, _ := errObj["code"].(string)
	if code != "WAIT_TIMEOUT" {
		t.Errorf("expected error code WAIT_TIMEOUT, got %q", code)
	}

	output, _ := m["output"].(string)
	if output == "" {
		t.Error("expected non-empty output on timeout")
	}
}

// ─── U-GO-32: TestSteerSessionMCP_rejectsEmptyMessage ────────────────────────

func TestSteerSessionMCP_rejectsEmptyMessage(t *testing.T) {
	store := &mcptest.StubStore{Instances: []*instance.Instance{instance.NewWithData(fields.Data{Title: "s1"})}}
	th := &terminalHandlers{
		store:      store,
		scrollback: makeScrollbackMgr(t),
		writeLim:   newTokenBucket(10, 10),
	}

	req := mcptest.MakeToolReq(map[string]interface{}{
		"session_id": "s1",
		"message":    "",
	})
	result, err := th.steerSession(context.Background(), req)
	if err != nil {
		t.Fatalf("steerSession returned unexpected Go error: %v", err)
	}
	m := mcptest.ParseResult(t, result)
	if success, _ := m["success"].(bool); success {
		t.Error("expected success=false for empty message, got true")
	}
}

// ─── U-GO-33: TestSteerSessionMCP_rejectsMessageExceeding4096Bytes ────────────

func TestSteerSessionMCP_rejectsMessageExceeding4096Bytes(t *testing.T) {
	store := &mcptest.StubStore{Instances: []*instance.Instance{instance.NewWithData(fields.Data{Title: "s1"})}}
	th := &terminalHandlers{
		store:      store,
		scrollback: makeScrollbackMgr(t),
		writeLim:   newTokenBucket(10, 10),
	}

	oversized := strings.Repeat("x", maxInputBytes+1) // 4097 bytes
	req := mcptest.MakeToolReq(map[string]interface{}{
		"session_id": "s1",
		"message":    oversized,
	})
	result, err := th.steerSession(context.Background(), req)
	if err != nil {
		t.Fatalf("steerSession returned unexpected Go error: %v", err)
	}
	m := mcptest.ParseResult(t, result)
	if success, _ := m["success"].(bool); success {
		t.Error("expected success=false for oversized message, got true")
	}
	errObj, _ := m["error"].(map[string]interface{})
	if errObj == nil {
		t.Fatal("expected error object")
	}
	code, _ := errObj["code"].(string)
	if code != "MESSAGE_TOO_LONG" {
		t.Errorf("expected MESSAGE_TOO_LONG error code, got %q", code)
	}
}

// ─── U-GO-34: TestSteerSessionMCP_stripsNullBytes ─────────────────────────────

func TestSteerSessionMCP_stripsNullBytes(t *testing.T) {
	store := &mcptest.StubStore{Instances: []*instance.Instance{instance.NewWithData(fields.Data{Title: "s1"})}}
	th := &terminalHandlers{
		store:      store,
		scrollback: makeScrollbackMgr(t),
		writeLim:   newTokenBucket(10, 10),
	}

	// Message with only null bytes should be rejected after sanitization.
	req := mcptest.MakeToolReq(map[string]interface{}{
		"session_id": "s1",
		"message":    "\x00\x00\x00",
	})
	result, err := th.steerSession(context.Background(), req)
	if err != nil {
		t.Fatalf("steerSession returned unexpected Go error: %v", err)
	}
	m := mcptest.ParseResult(t, result)
	// After stripping null bytes, message is empty → should be rejected.
	if success, _ := m["success"].(bool); success {
		t.Error("expected success=false after null byte stripping results in empty message")
	}
}

// ─── U-GO-31 note ─────────────────────────────────────────────────────────────
// TestSteerSessionMCP_sendsMessageWithNewline requires a live PTY session and
// cannot be tested without tmux in unit tests. The validation tests above cover
// the sanitization and error-path behavior. The full send path (SendKeys+"\n")
// is verified by integration/E2E tests.

// ─── U-GO-35: TestSteerSessionMCP_passesValidationAndReachesSendKeys ──────────
// Verifies that a valid message passes all validation and reaches the SendKeys
// call. Since SendKeys requires a live PTY, the call will return an internal
// error — but receiving INTERNAL_ERROR (not a validation error) proves the happy
// path was reached.

func TestSteerSessionMCP_passesValidationAndReachesSendKeys(t *testing.T) {
	inst := instance.NewWithData(fields.Data{
		Title:   "active-session",
		Status:  domain.Active,
		Program: "claude",
	})
	store := &mcptest.StubStore{Instances: []*instance.Instance{inst}}
	th := &terminalHandlers{
		store:      store,
		scrollback: makeScrollbackMgr(t),
		writeLim:   newTokenBucket(10, 10),
	}

	req := mcptest.MakeToolReq(map[string]interface{}{
		"session_id": "active-session",
		"message":    "focus on the authentication module",
	})
	result, err := th.steerSession(context.Background(), req)
	if err != nil {
		t.Fatalf("steerSession returned unexpected Go error: %v", err)
	}

	m := mcptest.ParseResult(t, result)
	// All validation passed; SendKeys will fail because the instance has no live
	// PTY (not started). The response must be an INTERNAL_ERROR, not a validation
	// rejection — proving the message reached the SendKeys call.
	if success, _ := m["success"].(bool); success {
		// A real active session would return success — that's the true happy path.
		// In unit tests without tmux we accept success too (if somehow it worked).
		return
	}
	errObj, _ := m["error"].(map[string]interface{})
	if errObj == nil {
		t.Fatal("expected error object in result")
	}
	code, _ := errObj["code"].(string)
	// Must be INTERNAL_ERROR or PTY_WRITE_TIMEOUT — not a validation rejection.
	if code == mcpkit.ErrInvalidArgument || code == "MESSAGE_TOO_LONG" || code == mcpkit.ErrSessionNotFound {
		t.Errorf("steerSession returned validation error %q after valid message; expected SendKeys to be reached", code)
	}
}

// --- BUG-035: findInstance must prefer the live instance over LoadInstances() ---

// fakeLiveInstanceFinder is a test double implementing liveInstanceFinder,
// returning a scripted instance (or nil) per session ID.
type fakeLiveInstanceFinder struct {
	instances map[string]*instance.Instance
}

func (f *fakeLiveInstanceFinder) FindLiveInstance(id string) *instance.Instance {
	return f.instances[id]
}

// TestFindInstance_should_returnLiveInstance_When_LiveFinderHasIt is the
// direct regression test for BUG-035: every MCP tool that mutates a
// session's terminal (write_to_session, send_control, run_command,
// steer_session) called Storage.LoadInstances() on every single invocation
// via findInstance — but LoadInstances() always defers Start() ("so a bulk
// load (server startup) doesn't block"), so the Instance handed back was
// never the live one and SendKeys deterministically failed with "instance
// has not been started", regardless of how long the server had actually
// been running. findInstance must now prefer th.live (the real live
// instance) over the LoadInstances()-reconstructed one when both exist —
// proven here by returning two distinguishable instances (different
// WorkingDir) for the same session ID from each source and asserting the
// live one wins.
func TestFindInstance_should_returnLiveInstance_When_LiveFinderHasIt(t *testing.T) {
	liveInst := instance.NewWithData(fields.Data{Title: "s1", WorkingDir: "/live/path"})
	staleInst := instance.NewWithData(fields.Data{Title: "s1", WorkingDir: "/stale/reconstructed/path"})

	th := &terminalHandlers{
		store: &mcptest.StubStore{Instances: []*instance.Instance{staleInst}},
		live:  &fakeLiveInstanceFinder{instances: map[string]*instance.Instance{"s1": liveInst}},
	}

	got, errRes := th.findInstance("s1")
	if errRes != nil {
		t.Fatalf("findInstance returned an error result: %+v", errRes)
	}
	if got != liveInst {
		t.Errorf("expected the live instance (WorkingDir=%q) to be returned, got WorkingDir=%q", liveInst.WorkingDir, got.WorkingDir)
	}
}

// TestFindInstance_should_fallBackToStore_When_LiveFinderDoesNotHaveIt
// verifies the fallback path: a session th.live doesn't track (e.g. outside
// the review queue poller's scope) must still be found via the pre-fix
// LoadInstances() path rather than returning SESSION_NOT_FOUND.
func TestFindInstance_should_fallBackToStore_When_LiveFinderDoesNotHaveIt(t *testing.T) {
	staleInst := instance.NewWithData(fields.Data{Title: "s1"})
	th := &terminalHandlers{
		store: &mcptest.StubStore{Instances: []*instance.Instance{staleInst}},
		live:  &fakeLiveInstanceFinder{instances: map[string]*instance.Instance{}}, // wired, but doesn't have "s1"
	}

	got, errRes := th.findInstance("s1")
	if errRes != nil {
		t.Fatalf("findInstance returned an error result: %+v", errRes)
	}
	if got != staleInst {
		t.Error("expected fallback to the LoadInstances()-sourced instance when the live finder doesn't have it")
	}
}

// TestFindInstance_should_fallBackToStore_When_LiveFinderNil verifies the
// nil-safety guard — th.live unset (as in every pre-existing test in this
// file) must behave exactly as before this fix, not panic.
func TestFindInstance_should_fallBackToStore_When_LiveFinderNil(t *testing.T) {
	staleInst := instance.NewWithData(fields.Data{Title: "s1"})
	th := &terminalHandlers{store: &mcptest.StubStore{Instances: []*instance.Instance{staleInst}}}

	got, errRes := th.findInstance("s1")
	if errRes != nil {
		t.Fatalf("findInstance returned an error result: %+v", errRes)
	}
	if got != staleInst {
		t.Error("expected the LoadInstances()-sourced instance when th.live is nil")
	}
}

// T-RO-16: the MCP write tools make no hidden-session distinction (the
// read-only guarantee is a UI-stream concern, OS-2): for the same instance
// state, write_to_session and send_control return the identical result for a
// hidden and a visible session, and neither is a read-only refusal.
func TestMCPWriteTools_ShouldBehaveAsBeforeForHidden_WhenWriteToSessionAndSendControlCalled(t *testing.T) {
	store := &mcptest.StubStore{Instances: []*instance.Instance{
		instance.NewWithData(fields.Data{Title: "visible-s", Status: domain.Active, Program: "claude"}),
		instance.NewWithData(fields.Data{Title: "hidden-s", Status: domain.Active, Program: "claude", Hidden: true}),
	}}
	th := &terminalHandlers{
		store:      store,
		scrollback: makeScrollbackMgr(t),
		writeLim:   newTokenBucket(10, 10),
	}

	call := func(tool, id string) map[string]interface{} {
		t.Helper()
		var res *mcpgo.CallToolResult
		var err error
		switch tool {
		case "write_to_session":
			res, err = th.writeToSession(context.Background(), mcptest.MakeToolReq(map[string]interface{}{"session_id": id, "input": "ls"}))
		case "send_control":
			res, err = th.sendControl(context.Background(), mcptest.MakeToolReq(map[string]interface{}{"session_id": id, "key": "C"}))
		}
		if err != nil {
			t.Fatalf("%s(%s): %v", tool, id, err)
		}
		return mcptest.ParseResult(t, res)
	}

	for _, tool := range []string{"write_to_session", "send_control"} {
		visible, hidden := call(tool, "visible-s"), call(tool, "hidden-s")
		if !reflect.DeepEqual(visible, hidden) {
			t.Errorf("%s differs for a hidden session:\n visible=%v\n hidden=%v", tool, visible, hidden)
		}
		if errObj, ok := hidden["error"].(map[string]interface{}); ok {
			code, _ := errObj["code"].(string)
			if strings.Contains(strings.ToLower(code), "read_only") || strings.Contains(strings.ToLower(code), "precondition") {
				t.Errorf("%s refused a hidden session as read-only: %v", tool, errObj)
			}
		}
	}
}
