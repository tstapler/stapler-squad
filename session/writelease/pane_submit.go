package writelease

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/tstapler/stapler-squad/executor/safeexec"
	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/session/tmux"
)

// DefaultPaneSettlePollInterval and DefaultPaneSettleMaxWait mirror
// AutonomousDriver's own defaults (session/autonomous) so every
// driver-generated submission through SubmitDriverContent waits on the same
// tuning unless a caller has its own configured values (as AutonomousDriver does).
// Exported so callers outside this package (server/mcp, server/services)
// can drive SubmitDriverContent without duplicating these constants.
const (
	DefaultPaneSettlePollInterval = 150 * time.Millisecond
	DefaultPaneSettleMaxWait      = 2 * time.Second
)

// MaxInlinePromptBytes bounds how large an Instance's Prompt can be before it is
// embedded directly (shell-quoted) into the tmux new-session command string,
// versus written to a temp file and referenced via command substitution (see
// promptArg in session/launch). It is also SendKeysChunked's chunk size. tmux's client/server protocol caps the entire new-session
// command around 16KB -- measured empirically: `tmux new-session -d -s <name>
// <command>` succeeds with a ~16KB command string and fails client-side with
// "command too long" once the string crosses somewhere between 16000 and
// 16500 bytes -- and that budget also has to cover the rest of the claude
// invocation (--mcp-config JSON, --allowedTools, --permission-mode, etc.) plus
// tmux's own session-name/workdir/env args, not just the prompt. 4KB leaves
// generous headroom for all of that.
//
// This is the exact failure that broke backlog review-gate spawns: a large
// description plus many acceptance criteria (each carrying a verbose
// self-reported implementation note) pushed the review prompt alone past
// tmux's limit, so `tmux new-session` rejected the command outright with
// "command too long" on every single attempt, and
// BacklogLifecycle.ReconcileStuckReviewGates kept re-spawning the identical,
// permanently-doomed command every ~8 minutes with no operator-visible signal
// beyond a repeating log line.
const MaxInlinePromptBytes = 4096

// EnterKeySequence is the byte sequence that submits a line of input to an
// interactive terminal session, matching what a real terminal sends for a
// physical Enter keypress in raw/cbreak mode (TapEnter, in session/instance,
// writes the same 0x0D byte directly to the PTY). Raw-mode TUIs —
// including the Claude Code CLI's Ink-based interface running inside these
// tmux panes — read '\r' as submit; a bare '\n' is not recognized as Enter,
// so text sent with only a trailing '\n' is written into the pane but never
// actually submitted and sits unactioned in the input buffer indefinitely
// (BUG-047). Every call site that appends an "Enter" to text sent via
// SendKeys must use this constant (via instance.BuildSubmittableInput, where
// applicable) rather than hand-rolling its own terminator.
const EnterKeySequence = "\r"

// DefaultSendKeysTimeout bounds a plain (no-Enter) SendKeys write via
// SendKeysWithTimeout, matching the timeout server/mcp and server/services
// have historically used to guard against a wedged PTY write hanging a
// request handler indefinitely.
const DefaultSendKeysTimeout = 5 * time.Second

// ErrSubmitNotConfirmed is returned by SubmitDriverContent when the Enter
// keystroke was written successfully but the pane never showed any change
// afterward, even after one retry — the signature of Claude Code's TUI
// paste-detector swallowing the submit keystroke. Before this, a swallowed
// submit was indistinguishable from success at the call site (SendKeys
// returning nil), which is exactly the silent-failure shape the original bug
// report described.
var ErrSubmitNotConfirmed = errors.New("submit keystroke sent but pane showed no change (may have been swallowed by paste detection)")

// keySender is the narrow interface SendKeysWithTimeout needs — satisfied by
// *instance.Instance's SendKeys method.
type keySender interface {
	LeaseOwner
	SendKeys(keys string) error
}

// PaneSubmitter is the narrow interface SubmitDriverContent needs — satisfied
// by *instance.Instance's SendKeys and HasUpdated methods.
type PaneSubmitter interface {
	paneSettleChecker
	keySender
}

// PaneOwnerVerifier is optionally implemented by PaneSubmitters backed by a
// real tmux pane; SubmitDriverContent calls it just before the first write.
type PaneOwnerVerifier interface {
	VerifyPaneOwner(ctx context.Context) error
}

// SubmitDriverContent sends driver-generated content to inst, then submits it
// with a separate Enter keystroke. content and Enter MUST travel as two
// distinct SendKeys writes (BUG-031): concatenating them into a single write
// lets the trailing Enter land inside Claude Code TUI's paste-detection window
// for sufficiently long content, folding it into the pasted block instead of
// submitting it. WaitForPaneSettle gives the paste detector a chance to close
// before the submit keystroke goes out.
//
// This is the ONLY sanctioned way for session-driver code to submit
// LLM/driver-generated content terminated by Enter — never call
// inst.SendKeys(content + EnterKeySequence) directly. BUG-031's single-write
// pattern was fixed once (AutonomousDriver.run), then independently
// reintroduced at two more call sites (session/driver's initial-prompt and
// backlog-nudge sends) before this consolidation; routing every call site
// through one function is what stops a fourth one from repeating it.
// TestWriteLeasePackage_NoDirectSendKeysPlusEnterConcatenation, and its
// counterparts in the other writing packages (session/sendkeysguard), enforce
// this structurally: an inst.SendKeys(x + EnterKeySequence) call site fails them.
//
// After the Enter write, it confirms the submit actually registered by
// polling for a pane change (WaitForPaneUpdate) — a swallowed Enter is
// otherwise indistinguishable from success (SendKeys returning nil either
// way). One retry of the Enter write is attempted before giving up, since a
// slow-to-render pane can otherwise be mistaken for a swallowed submit; if
// the retry also shows no change, ErrSubmitNotConfirmed is returned. This can
// double-submit a bare Enter if the first one actually registered but the
// pane simply hadn't rendered within maxWait — a rarer failure than the one
// this guards against.
//
// lease is the caller's held write lease for inst (Story 5.0): this function
// only receives it and releases it exactly once on every return path, in the
// goroutine that issues the write. A nil, zero or foreign lease is refused
// with ErrNoLease/ErrLeaseMismatch and 0 writes.
func SubmitDriverContent(ctx context.Context, inst PaneSubmitter, lease *HeldLease, content string, pollInterval, maxWait time.Duration) error {
	defer lease.Release()
	if err := lease.Check(inst); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("submit cancelled before sending content: %w", err)
	}
	if v, ok := inst.(PaneOwnerVerifier); ok {
		if err := v.VerifyPaneOwner(ctx); err != nil {
			log.Error("SubmitDriverContent: refusing to write, pane owner not verified", "err", err)
			return fmt.Errorf("pane owner not verified, content not sent: %w", err)
		}
	}
	// Read before lease.Release runs, and after the pane owner is verified.
	gate := dialogGate(inst, lease, content)
	if gate != nil {
		if err := gate.CheckFreeformWrite(); err != nil {
			return fmt.Errorf("content not sent: %w", err)
		}
	}
	if err := SendKeysChunked(ctx, inst, content); err != nil {
		return fmt.Errorf("send content: %w", err)
	}
	WaitForPaneSettle(ctx, inst, pollInterval, maxWait)
	// A ctx that expired during WaitForPaneSettle must stop us here — otherwise
	// an abandoned goroutine (caller already gave up on timeoutCtx) still fires
	// a real Enter keystroke into the pane after the fact.
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("submit cancelled before sending Enter: %w", err)
	}
	// A dialog raised while the content was landing would take Enter as its answer. The text
	// is already typed, so this is "not confirmed", never "busy, type it again".
	if gate != nil {
		if err := gate.CheckSubmit(content); err != nil {
			return fmt.Errorf("%w: Enter withheld: %s", ErrSubmitNotConfirmed, err)
		}
	}
	baseline, haveBaseline := capturePaneBaseline(inst)
	if err := inst.SendKeys(EnterKeySequence); err != nil {
		return fmt.Errorf("send submit keystroke: %w", err)
	}
	if waitForSubmitEffect(ctx, inst, baseline, haveBaseline, pollInterval, maxWait) {
		return nil
	}
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("submit cancelled before retrying Enter: %w", err)
	}
	if gate != nil {
		if err := gate.CheckSubmit(content); err != nil {
			return fmt.Errorf("%w: Enter not retried: %s", ErrSubmitNotConfirmed, err)
		}
	}
	// Retry once: resend just the Enter keystroke in case the first one was
	// swallowed by the paste detector.
	if err := inst.SendKeys(EnterKeySequence); err != nil {
		return fmt.Errorf("send submit keystroke (retry): %w", err)
	}
	if waitForSubmitEffect(ctx, inst, baseline, haveBaseline, pollInterval, maxWait) {
		return nil
	}
	return ErrSubmitNotConfirmed
}

// SendKeysChunked writes content in MaxInlinePromptBytes pieces (ADR-031's
// inline class) so one write never holds the pane writer for a whole large
// prompt. The pane is a byte stream, so splitting is lossless. A failure says
// how much was already written: partial delivery must be visible.
func SendKeysChunked(ctx context.Context, inst keySender, content string) error {
	if len(content) <= MaxInlinePromptBytes {
		return inst.SendKeys(content)
	}
	for sent := 0; sent < len(content); {
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("cancelled after %d of %d bytes: %w", sent, len(content), err)
		}
		end := min(sent+MaxInlinePromptBytes, len(content))
		if err := inst.SendKeys(content[sent:end]); err != nil {
			return fmt.Errorf("failed after %d of %d bytes: %w", sent, len(content), err)
		}
		sent = end
	}
	return nil
}

// SubmitContentWithEnter routes content through SubmitDriverContent, bounding
// the whole call with a generous timeout since the settle-wait plus
// up-to-one-retry confirmation can take noticeably longer than a single
// SendKeys call. Shared by server/mcp and server/services so both MCP-tool
// and Connect-RPC call sites use identical submit mechanics instead of each
// duplicating this goroutine+timeout wrapper.
//
// SubmitContentWithEnter does not release lease itself: it hands it to
// SubmitDriverContent inside its goroutine, which owns the release, so the
// lease stays held until an abandoned write's goroutine returns (a
// DeadlineExceeded here does not mean the pane is free).
func SubmitContentWithEnter(ctx context.Context, inst PaneSubmitter, lease *HeldLease, content string) error {
	if err := lease.Check(inst); err != nil {
		lease.Release()
		return err
	}
	// timeoutCtx (not ctx) is handed to the goroutine so that once this
	// function gives up on it, SubmitDriverContent's internal settle/confirm
	// polls (which check ctx.Done()) stop promptly too, instead of
	// continuing unobserved and potentially firing the blind retry-Enter
	// write after the caller has already moved on.
	timeoutCtx, cancel := context.WithTimeout(ctx, 3*DefaultPaneSettleMaxWait+2*time.Second)
	defer cancel()

	errCh := make(chan error, 1)
	go func() {
		errCh <- SubmitDriverContent(timeoutCtx, inst, lease, content, DefaultPaneSettlePollInterval, DefaultPaneSettleMaxWait)
	}()

	select {
	case err := <-errCh:
		return err
	case <-timeoutCtx.Done():
		return context.DeadlineExceeded
	}
}

// SendKeysWithTimeout writes content to inst with no trailing Enter, bounded
// by timeout so a PTY write that blocks forever (the scenario a wedged
// session can trigger) surfaces as context.DeadlineExceeded instead of
// hanging the caller indefinitely. This is the no-Enter counterpart to
// SubmitContentWithEnter — every SendKeys call from server/mcp and
// server/services must go through one of the two, never inst.SendKeys bare,
// so a blocking write can't hang a request handler.
//
// The write goroutine releases lease when SendKeys returns, so a timed-out
// caller leaves the lease held until the abandoned write actually finishes.
func SendKeysWithTimeout(ctx context.Context, inst keySender, lease *HeldLease, content string, timeout time.Duration) error {
	if err := lease.Check(inst); err != nil {
		lease.Release()
		return err
	}
	if gate := dialogGate(inst, lease, content); gate != nil {
		if err := gate.CheckFreeformWrite(); err != nil {
			lease.Release()
			return fmt.Errorf("content not sent: %w", err)
		}
	}
	timeoutCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	errCh := make(chan error, 1)
	go func() {
		defer lease.Release()
		errCh <- inst.SendKeys(content)
	}()

	select {
	case err := <-errCh:
		return err
	case <-timeoutCtx.Done():
		return context.DeadlineExceeded
	}
}

// PaneCapturer is optionally implemented by PaneSubmitters that can snapshot
// their pane; *instance.Instance does.
type PaneCapturer interface {
	CapturePaneContent() (string, error)
}

func capturePaneBaseline(inst paneSettleChecker) (string, bool) {
	c, ok := inst.(PaneCapturer)
	if !ok {
		return "", false
	}
	content, err := c.CapturePaneContent()
	return content, err == nil
}

// waitForSubmitEffect is WaitForPaneUpdate plus a private check: HasUpdated is
// a shared consume-on-read hash diff, so a concurrent poller can swallow the
// change this submit caused and make a delivered message look unconfirmed
// (ErrSubmitNotConfirmed, inviting duplicate sends). Comparing the pane
// against our own pre-Enter snapshot cannot be stolen.
func waitForSubmitEffect(ctx context.Context, inst paneSettleChecker, baseline string, haveBaseline bool, pollInterval, maxWait time.Duration) bool {
	if !haveBaseline {
		return WaitForPaneUpdate(ctx, inst, pollInterval, maxWait)
	}
	c := inst.(PaneCapturer)
	deadline := time.Now().Add(maxWait)
	for time.Now().Before(deadline) {
		select {
		case <-ctx.Done():
			return false
		case <-time.After(pollInterval):
		}
		if now, err := c.CapturePaneContent(); err == nil && now != baseline {
			return true
		}
		if updated, _ := inst.HasUpdated(); updated {
			return true
		}
	}
	return false
}

// WaitForPaneUpdate polls inst until it reports a pane change or maxWait
// elapses, returning whether a change was observed. The counterpart to
// WaitForPaneSettle (which waits for changes to STOP): this waits for a
// change to START, so a caller verifying "did my send take effect" isn't
// forced to guess a single fixed sleep duration — a slow-to-render PTY
// capture that resolves at, say, 700ms no longer reads as "swallowed" just
// because it missed a 500ms deadline.
func WaitForPaneUpdate(ctx context.Context, inst paneSettleChecker, pollInterval, maxWait time.Duration) (observed bool) {
	deadline := time.Now().Add(maxWait)
	for time.Now().Before(deadline) {
		select {
		case <-ctx.Done():
			return false
		case <-time.After(pollInterval):
		}
		if updated, _ := inst.HasUpdated(); updated {
			return true
		}
	}
	return false
}

// paneSettleChecker is the narrow interface WaitForPaneSettle needs — satisfied
// by *instance.Instance's HasUpdated method.
type paneSettleChecker interface {
	HasUpdated() (updated bool, hasPrompt bool)
}

// WaitForPaneSettle polls inst until its pane content stops changing for two
// consecutive polls, or maxWait elapses — whichever first. Used between
// writing a turn's content and sending the submit keystroke (BUG-031): a
// large paste can still be landing/rendering in the TUI's paste-detection
// window when a follow-up "\r" arrives, so giving the pane a chance to settle
// first shrinks the race that folds the submit keystroke into the paste block
// instead of ending it. Best-effort: a pane that never settles (e.g. a
// permanently busy session) is left alone once the deadline passes — the
// caller still sends "\r" either way.
func WaitForPaneSettle(ctx context.Context, inst paneSettleChecker, pollInterval, maxWait time.Duration) {
	deadline := time.Now().Add(maxWait)
	stableCount := 0
	for time.Now().Before(deadline) {
		select {
		case <-ctx.Done():
			return
		case <-time.After(pollInterval):
		}
		updated, _ := inst.HasUpdated()
		if updated {
			stableCount = 0
			continue
		}
		stableCount++
		if stableCount >= 2 {
			return
		}
	}
}

// PaneIdentity is what a pane-ownership check compares.
type PaneIdentity struct {
	SessionUUID string // names the session in errors
	PaneOwner   string // the STAPLER_SESSION_UUID the pane must report
	TmuxName    string
}

// VerifyPaneOwnership re-reads the tmux pane's STAPLER_SESSION_UUID marker via
// `tmux show-environment` and confirms it still matches id, immediately before
// a write.
//
// CheckNudgeEligible's idle check (and any earlier identity check made when the
// diagnostic agent selected its nudge target) can go stale: a tmux session-name
// collision can reattach a different session's pane under the expected name
// (the stapler-squad-backlog-devbug incident, backlog item ce71ad1a) between
// the eligibility check and the write. Re-reading the marker right before the
// write is the only way to catch that window. It reads the marker the same way
// LiveTmuxSessionUUIDs (session/workspacepeers) does.
func VerifyPaneOwnership(ctx context.Context, id PaneIdentity) error {
	expected, name := id.PaneOwner, id.TmuxName
	if expected == "" || name == "" {
		return fmt.Errorf("nudge target session %s has no tmux identity to verify", id.SessionUUID)
	}

	envCtx, cancel := context.WithTimeout(ctx, ownershipCheckTimeout)
	defer cancel()
	socketArgs := tmux.ResolveSocket("").Args
	out, err := safeexec.CommandContext(envCtx, tmux.Binary(), socketArgs("show-environment", "-t", name, "STAPLER_SESSION_UUID")...).Output()
	if err != nil {
		return fmt.Errorf("could not re-verify pane ownership for session %s (tmux target %s): %w", id.SessionUUID, name, err)
	}
	actual := strings.TrimPrefix(strings.TrimSpace(string(out)), "STAPLER_SESSION_UUID=")
	if actual == "" || actual != expected {
		return fmt.Errorf("pane ownership mismatch: tmux target %q now reports owner %q, expected %q — refusing to write", name, actual, expected)
	}
	return nil
}

// ownershipCheckTimeout bounds the tmux show-environment call
// VerifyPaneOwnership makes, mirroring the timeout used by the
// existing STAPLER_SESSION_UUID readers (LiveTmuxSessionUUIDs,
// ReconcileOrphanedTmuxSessions) this function's technique is modeled on.
const ownershipCheckTimeout = 5 * time.Second
