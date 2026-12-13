package sessionstream

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/server/events"
	"github.com/tstapler/stapler-squad/server/services/access"
	"github.com/tstapler/stapler-squad/server/services/fsops"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/ptyio"
	"github.com/tstapler/stapler-squad/session/tmux"

	"connectrpc.com/connect"
)

// fallbackPTYCols/Rows seed a remote raw-PTY session's initial size in
// StreamTerminal's IsRemote() branch (Task 4.4.1d): unlike
// streamViaControlMode's CurrentPaneRequest handshake, no client dimensions
// flow through StreamTerminal's first message, so this is a reasonable
// starting size until the client's first TerminalData_Resize arrives.
const (
	fallbackPTYCols = 80
	fallbackPTYRows = 24
)

// CapturePollEvery is the poll interval of the resume and capture loops.
const CapturePollEvery = 150 * time.Millisecond

// ResumeHibernatedInstance restarts a hibernated instance's controller and
// session driver before streaming. Hibernate() kills the tmux session
// entirely, so without this, the streaming paths below would find no tmux
// session and silently create a bare replacement, leaving Status stuck at
// Hibernated even though a live tmux session now exists underneath it. The
// brief race between this returning and the resumed tmux session actually
// existing is absorbed by RestoreWithWorkDir's own retry/backoff (~1.5s
// total) inside the streaming paths that follow.
func ResumeHibernatedInstance(instance *instance.Instance, sessionID string) error {
	log.Info("[WebSocket] resuming hibernated session before streaming", "session", sessionID)
	if err := instance.ResumeFromHibernation(context.Background()); err != nil {
		return fmt.Errorf("failed to resume hibernated session %q: %w", sessionID, err)
	}
	return nil
}

func waitForTerminalResume(ctx context.Context, instance *instance.Instance) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	ticker := time.NewTicker(CapturePollEvery)
	defer ticker.Stop()
	for !instance.Started() {
		switch instance.GetLifecycleStatus() {
		case domain.Paused, domain.Stopped, domain.Hibernated, domain.Crashed:
			return fmt.Errorf("session startup failed: %s", instance.GetLifecycleStatus())
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("wait for terminal resume: %w", ctx.Err())
		case <-ticker.C:
		}
	}
	return nil
}

// StreamTerminal provides bidirectional terminal I/O for native Connect/gRPC clients.
// Browser clients use the WebSocket handler instead.
//
//nolint:gocognit,gocyclo,funlen // pre-existing complexity relocated verbatim by the session_service.go split (sdd:fix-hotspot, 2026-09-12); reducing it is a separate follow-up, not a file move
func (h *Handler) StreamTerminal(
	ctx context.Context,
	stream *connect.BidiStream[sessionv1.TerminalData, sessionv1.TerminalData],
) error {
	// Get the first message to determine which session to attach to
	initialMsg, err := stream.Receive()
	if err != nil {
		return initialReceiveError(err)
	}

	if initialMsg == nil {
		return connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("no initial message received"))
	}

	if initialMsg.SessionId == "" {
		return connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("session_id is required"))
	}

	// Get the session instance - CRITICAL: Use the poller's instance to ensure
	// timestamp updates are visible to the review queue. Loading fresh from storage
	// creates a separate object that the poller never sees.
	instance := h.ports.FindPolled(initialMsg.SessionId)

	// Fallback to storage if poller doesn't have it (shouldn't happen normally)
	if instance == nil {
		log.Warn("[StreamTerminal] instance not found in poller, loading from storage (timestamps may desync)", "session", initialMsg.SessionId)
		instances, err := h.ports.LoadWired()
		if err != nil {
			return connect.NewError(connect.CodeInternal, fmt.Errorf("failed to load instances: %w", err))
		}
		for _, inst := range instances {
			if inst.MatchesID(initialMsg.SessionId) {
				instance = inst
				break
			}
		}
	}

	if instance == nil {
		return connect.NewError(connect.CodeNotFound, fmt.Errorf("session not found: %s", initialMsg.SessionId))
	}

	releaseView, err := instance.AcquireTerminalView()
	if err != nil {
		return connect.NewError(connect.CodeUnavailable, err)
	}
	defer releaseView()
	if instance.IsHibernated() {
		if err := ResumeHibernatedInstance(instance, initialMsg.SessionId); err != nil {
			return connect.NewError(connect.CodeUnavailable, err)
		}
		if err := waitForTerminalResume(ctx, instance); err != nil {
			return connect.NewError(connect.CodeUnavailable, err)
		}
	}
	if instance.IsActive() && !instance.Started() {
		if err := waitForTerminalResume(ctx, instance); err != nil {
			return connect.NewError(connect.CodeUnavailable, err)
		}
	}

	// Verify session is started and not paused
	if !instance.Started() {
		return connect.NewError(connect.CodeFailedPrecondition, fmt.Errorf("session not started"))
	}

	if instance.Paused() {
		return connect.NewError(connect.CodeFailedPrecondition, fmt.Errorf("session is paused"))
	}

	// Create context for managing goroutines. Created here (rather than just
	// above goroutine 1, as before Task 4.4.1d) so the remote branch below
	// can pass it to GetPTYSession.
	streamCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	// Acquire this handler's terminal data source. IsRemote() is the single
	// mechanism this branch is gated on (architecture-review.md Blocker 1)
	// -- never a type switch on ExecutionTarget/Instance fields.
	//
	// Local (unchanged from pre-4.4.1d): GetPTYReader() + dupPTYFile.
	//
	// Remote (ssh-remote-workspaces Phase 4, Task 4.4.1d): a fresh SSH-backed
	// PTY attached to the same remote tmux session via GetPTYSession, so this
	// fallback path streams remote terminal bytes in the same TerminalData
	// shape a local session produces -- differing only in transport
	// underneath, per Story 4.4.1's acceptance criteria. fallbackPTYCols/Rows
	// seed its initial size: unlike streamViaControlMode's handshake, no
	// client dimensions flow through StreamTerminal's first message, and a
	// resize arrives moments later via the TerminalData_Resize case below.
	var readFile *os.File         // set only for a local session; exact pre-4.4.1d behavior
	var remotePTY tmux.PtySession // set only for a remote session
	if instance.IsRemote() {
		remotePTY, err = instance.Terminal().GetPTYSession(streamCtx, fallbackPTYCols, fallbackPTYRows)
		if err != nil {
			log.Error("[StreamSession] failed to get remote PTY session", "session", instance.Title, "err", err)
			return connect.NewError(connect.CodeInternal, fmt.Errorf("failed to get remote PTY session: %w", err))
		}
	} else {
		// Get PTY for reading terminal output
		ptyFile, ptyErr := instance.GetPTYReader()
		if ptyErr != nil {
			log.Error("[StreamSession] failed to get PTY reader", "session", instance.Title, "err", ptyErr)
			return connect.NewError(connect.CodeInternal, fmt.Errorf("failed to get PTY reader: %w", ptyErr))
		}

		// Duplicate the PTY fd for this goroutine's exclusive use. ptyFile is
		// shared with the instance's own internal consumers (response stream,
		// command executor), so calling SetReadDeadline directly on it would
		// mutate poll.FD state those other readers depend on. A dup'd fd gets
		// its own independent *os.File/poll.FD — closing or setting a deadline
		// on readFile has no effect on ptyFile or its other readers, since the
		// underlying open file description is only released once every fd
		// referencing it is closed. DupPTYFile is platform-specific
		// (fsops/dup_fd_unix.go, fsops/dup_fd_windows.go) since syscall.Dup isn't available
		// on Windows.
		readFile, err = fsops.DupPTYFile(ptyFile)
		if err != nil {
			return connect.NewError(connect.CodeInternal, err)
		}
	}

	// Channel for errors from goroutines
	errCh := make(chan error, 2)

	// wg tracks both goroutines below so the handler never returns (letting
	// Connect close the underlying stream) while either might still be
	// calling stream.Send/stream.Receive — doing so races with Connect's own
	// end-of-stream write. See BUG-025 follow-up: caught by -race under a
	// real PTY-backed StreamTerminal test.
	var wg sync.WaitGroup

	// sendMu serializes every stream.Send() call across the two goroutines
	// below. connect-go's BidiStream.Send() is documented as unsafe for
	// concurrent use from multiple goroutines: goroutine 1 continuously sends
	// PTY output while goroutine 2 can, on error, send an error message back
	// to the client (WRITE_ERROR / RESIZE_ERROR) — those two goroutines are
	// otherwise independent (one pumps PTY->client, the other pumps
	// client->PTY), so without a shared lock a PTY-output Send() and an
	// input-goroutine error-reply Send() can execute at the same instant on
	// the same stream. Caught by -race under a real PTY-backed StreamTerminal
	// test. Single-writer-via-channel was considered but would require
	// funneling ALL sends (including the hot PTY-output path) through an
	// extra hop; a mutex is the minimal change here since sends are already
	// synchronous, best-effort calls with no ordering requirements beyond
	// mutual exclusion.
	var sendMu sync.Mutex
	var sendClosed atomic.Bool
	sendLocked := func(msg *sessionv1.TerminalData) error {
		sendMu.Lock()
		defer sendMu.Unlock()
		if sendClosed.Load() {
			return context.Canceled
		}
		return stream.Send(msg)
	}
	// closeSends stops every later send so an output goroutine still blocked in a
	// PTY read can be left behind. It does not take sendMu (a Send blocked on a slow
	// client would block it too), so one Send already in flight can still overlap the
	// return; that Send fails once Connect closes the stream.
	closeSends := func() { sendClosed.Store(true) }
	outputDone := make(chan struct{})
	var paneEOF atomic.Bool // the pane closed on its own (not a client or write failure)

	// Flow control state for backpressure management
	// Reference: https://xtermjs.org/docs/guides/flowcontrol/
	pauseCh := make(chan bool, 1) // Buffered channel for pause/resume signals
	var ptyPaused bool            // Current PTY pause state

	// Goroutine 1: Read from PTY and send deltas to client (terminal output).
	// Not in wg: it can sit in a PTY read until the next output, so shutdown waits
	// for it only briefly (outputDone) and closes sends instead.
	if instance.IsRemote() {
		// Remote variant (Task 4.4.1d): reads from remotePTY (tmux.PtySession,
		// an SSH channel) instead of a dup'd local fd. ssh.Session's stdout has
		// no SetReadDeadline -- an io.Reader over an SSH channel doesn't
		// implement net.Conn's deadline interface -- so this cannot reuse the
		// local branch's poll-with-timeout structure below. Instead, a small
		// watcher goroutine closes remotePTY on streamCtx cancellation, which
		// unblocks the in-flight Read with an error (the same "no half-close,
		// Close tears down the whole channel" mechanism sshPtySession.Close()
		// documents) -- the SSH-idiomatic analog of the local deadline.
		go func() {
			defer close(outputDone)
			defer cancel() // pane EOF or error ends the whole stream
			defer remotePTY.Close()
			defer func() {
				if r := recover(); r != nil {
					errCh <- fmt.Errorf("panic in output goroutine: %v", r)
				}
			}()

			go func() {
				<-streamCtx.Done()
				_ = remotePTY.Close()
			}()

			buf := make([]byte, 32*1024)
			for {
				// Block until unpaused rather than spinning.
				if ptyPaused {
					select {
					case <-streamCtx.Done():
						return
					case ptyPaused = <-pauseCh:
						if !ptyPaused {
							log.Info("[FlowControl] PTY reading RESUMED", "session", initialMsg.SessionId)
						}
					}
					continue
				}

				select {
				case <-streamCtx.Done():
					return
				case paused := <-pauseCh:
					ptyPaused = paused
					if paused {
						log.Info("[FlowControl] PTY reading PAUSED", "session", initialMsg.SessionId)
					}
					continue
				default:
				}

				n, readErr := remotePTY.Read(buf)
				if n > 0 {
					instance.UpdateTerminalTimestamps(string(buf[:n]), true)

					select {
					case <-streamCtx.Done():
						return
					default:
					}

					outputMsg := &sessionv1.TerminalData{
						SessionId: initialMsg.SessionId,
						Data: &sessionv1.TerminalData_Output{
							Output: &sessionv1.TerminalOutput{
								Data: buf[:n],
							},
						},
					}
					if sendErr := sendLocked(outputMsg); sendErr != nil {
						errCh <- fmt.Errorf("failed to send output: %w", sendErr)
						return
					}
				}

				if readErr != nil {
					select {
					case <-streamCtx.Done():
						// Expected: streamCtx cancellation closed remotePTY to unblock Read.
						return
					default:
					}
					if readErr.Error() != "EOF" {
						errCh <- fmt.Errorf("remote PTY read error: %w", readErr)
					} else {
						paneEOF.Store(true)
					}
					return
				}
			}
		}()
	} else {
		go func() {
			defer close(outputDone)
			defer cancel()         // pane EOF or error ends the whole stream
			defer readFile.Close() // our own dup'd fd; does not affect ptyFile or its other readers
			defer func() {
				if r := recover(); r != nil {
					errCh <- fmt.Errorf("panic in output goroutine: %v", r)
				}
			}()

			buf := make([]byte, 32*1024)
			for {
				// Block until unpaused rather than spinning.
				if ptyPaused {
					select {
					case <-streamCtx.Done():
						return
					case ptyPaused = <-pauseCh:
						if !ptyPaused {
							log.Info("[FlowControl] PTY reading RESUMED", "session", initialMsg.SessionId)
						}
					}
					continue
				}

				select {
				case <-streamCtx.Done():
					return
				case paused := <-pauseCh:
					ptyPaused = paused
					if paused {
						log.Info("[FlowControl] PTY reading PAUSED", "session", initialMsg.SessionId)
					}
				default:
					// A read deadline cannot be trusted here: the PTY master is already in
					// blocking mode (creack/pty calls File.Fd), so Read ignores it. Wait with
					// poll(2) instead, so the loop re-checks streamCtx/pauseCh at least every 250ms.
					if ready, waitErr := ptyio.WaitReadable(readFile, 250*time.Millisecond); waitErr == nil && !ready {
						continue
					}
					n, readErr := readFile.Read(buf)
					if n > 0 {
						// Update terminal activity timestamps with the output content
						// This ensures LastMeaningfulOutput reflects web UI viewing activity
						instance.UpdateTerminalTimestamps(string(buf[:n]), true)

						select {
						case <-streamCtx.Done():
							return
						default:
						}

						outputMsg := &sessionv1.TerminalData{
							SessionId: initialMsg.SessionId,
							Data: &sessionv1.TerminalData_Output{
								Output: &sessionv1.TerminalOutput{
									Data: buf[:n],
								},
							},
						}
						if sendErr := sendLocked(outputMsg); sendErr != nil {
							errCh <- fmt.Errorf("failed to send output: %w", sendErr)
							return
						}
					}

					if readErr != nil {
						if netErr, ok := readErr.(interface{ Timeout() bool }); ok && netErr.Timeout() {
							// Expected: the deadline above elapsed with no data.
							// Loop back around to re-check streamCtx/pauseCh.
							continue
						}
						// EOF or other PTY close error (Linux PTY returns EIO / "input/output error" on close)
						errMsg := readErr.Error()
						if readErr != io.EOF && errMsg != "EOF" &&
							!strings.Contains(errMsg, "file already closed") &&
							!strings.Contains(errMsg, "bad file descriptor") &&
							!strings.Contains(errMsg, "input/output error") {
							errCh <- fmt.Errorf("PTY read error: %w", readErr)
						} else {
							paneEOF.Store(true)
						}
						return
					}
				}
			}
		}()
	}

	// A hidden (background) session streams read-only: writer is nil and the
	// loop below drops Input and Resize frames (ADR-005, Story 5.1).
	writer, _ := access.AccessFor(instance).Writer(nil)
	inputSrc := access.NewInputSourceFromContext(ctx, access.PathStream, initialMsg.SessionId)

	// Goroutine 2: Receive from client and forward to PTY (terminal input + resize)
	wg.Add(1)
	go func() {
		defer wg.Done()
		defer func() {
			if r := recover(); r != nil {
				errCh <- fmt.Errorf("panic in input goroutine: %v", r)
			}
		}()

		for {
			select {
			case <-streamCtx.Done():
				return
			default:
				msg, receiveErr := stream.Receive()
				if receiveErr != nil {
					// Check if this is a normal EOF (client closed connection)
					// ConnectRPC returns io.EOF or various "stream ended" errors
					errStr := receiveErr.Error()
					// connect reports a client half-close as "unknown: EOF" wrapping io.EOF.
					if errors.Is(receiveErr, io.EOF) {
						// Half-close: the client is done sending but is still reading, so
						// keep streaming until the pane ends or its context does.
						return
					}
					if receiveErr == context.Canceled ||
						receiveErr == context.DeadlineExceeded ||
						errStr == "EOF" ||
						errStr == "stream ended" ||
						strings.Contains(errStr, "stream closed") ||
						strings.Contains(errStr, "connection closed") {
						// Client went away: end the stream cleanly.
						cancel()
						return
					}
					// Other errors should be reported
					errCh <- fmt.Errorf("stream receive error: %w", receiveErr)
					return
				}

				if msg == nil {
					// Treated like a half-close: nothing more to read, keep streaming output.
					return
				}

				switch data := msg.Data.(type) {
				case *sessionv1.TerminalData_Input:
					access.RecordTerminalInput(inputSrc, data.Input.Data, access.StageReceived)
					if writer == nil {
						log.Debug("[StreamTerminal] read-only attach: input frame dropped", "session", msg.SessionId, "bytes", len(data.Input.Data))
						continue
					}
					// Update terminal activity timestamps with user input
					// This ensures LastMeaningfulOutput reflects user interaction via web UI
					instance.UpdateTerminalTimestamps(string(data.Input.Data), true)

					// Forward input to the terminal data source. remotePTY is
					// the only live write target for a remote session --
					// instance.WriteToPTY() routes to TmuxSession.SendKeys(),
					// which writes to t.lockedPTMX() (the LOCAL raw-attach
					// PTY, never populated for a remote session), so it must
					// never be called on this branch (Task 4.4.1d fix: the
					// pre-fix code called it unconditionally, which returned
					// "PTY not initialized" for a remote session's very first
					// keystroke and tore the stream down).
					var writeErr error
					if remotePTY != nil {
						_, writeErr = remotePTY.Write(data.Input.Data)
					} else {
						_, writeErr = instance.WriteToPTY(data.Input.Data)
					}
					if writeErr != nil {
						// Send error back to client
						errorMsg := &sessionv1.TerminalData{
							SessionId: msg.SessionId,
							Data: &sessionv1.TerminalData_Error{
								Error: &sessionv1.TerminalError{
									Message: fmt.Sprintf("Failed to write to PTY: %v", writeErr),
									Code:    "WRITE_ERROR",
								},
							},
						}
						_ = sendLocked(errorMsg) // Best effort
						errCh <- writeErr
						return
					}

					access.RecordTerminalInput(inputSrc, data.Input.Data, access.StageForwarded)

					// Publish user interaction event for immediate review queue reactivity
					h.bus.Publish(events.NewUserInteractionEvent(
						msg.SessionId,
						"terminal_input",
						"", // No additional context needed
					))

				case *sessionv1.TerminalData_Resize:
					if writer == nil {
						log.Debug("[StreamTerminal] read-only attach: resize frame dropped", "session", msg.SessionId, "cols", data.Resize.Cols, "rows", data.Resize.Rows)
						continue
					}
					// Handle terminal resize
					cols := int(data.Resize.Cols)
					rows := int(data.Resize.Rows)

					if resizeErr := instance.Terminal().ResizePTY(cols, rows); resizeErr != nil {
						// Send error back to client
						errorMsg := &sessionv1.TerminalData{
							SessionId: msg.SessionId,
							Data: &sessionv1.TerminalData_Error{
								Error: &sessionv1.TerminalError{
									Message: fmt.Sprintf("Failed to resize terminal: %v", resizeErr),
									Code:    "RESIZE_ERROR",
								},
							},
						}
						_ = sendLocked(errorMsg) // Best effort
						// Don't return on resize errors, they're not fatal
					} else {
						// instance.ResizePTY resizes the tmux window/pane (remote-transparent
						// via the tmux CM/subprocess resize-window command); remotePTY.Resize
						// additionally issues this raw-PTY session's own SSH window-change
						// request (Task 4.4.1e), since this session is a separate SSH channel
						// from the one control-mode/tmux commands travel over and has no other
						// way to learn its PTY dimensions changed.
						if remotePTY != nil {
							if err := remotePTY.Resize(cols, rows); err != nil {
								log.Warn("failed to resize remote PTY session", "cols", cols, "rows", rows, "session", msg.SessionId, "err", err)
							}
						}
						log.Info("resized terminal", "cols", cols, "rows", rows, "session", msg.SessionId)
					}

				case *sessionv1.TerminalData_FlowControl:
					// Handle flow control signals from client
					// Reference: https://xtermjs.org/docs/guides/flowcontrol/
					if data.FlowControl.Paused {
						log.Info("[FlowControl] client requested PAUSE", "watermark_bytes", data.FlowControl.Watermark, "session", msg.SessionId)
						// Signal PTY reading goroutine to pause
						select {
						case pauseCh <- true:
						default:
							// Channel already has pause signal, skip
						}
					} else {
						log.Info("[FlowControl] client requested RESUME", "watermark_bytes", data.FlowControl.Watermark, "session", msg.SessionId)
						// Signal PTY reading goroutine to resume
						select {
						case pauseCh <- false:
						default:
							// Channel already has resume signal, skip
						}
					}

				case *sessionv1.TerminalData_CurrentPaneRequest:
					// NOTE: This handler is currently unused - browser clients use the WebSocket handler
					// (connectrpc_websocket.go) which intercepts streaming calls before they reach here.
					// This handler exists to satisfy the protobuf interface contract and could be used
					// by non-browser gRPC clients in the future.
					//
					// If this handler becomes active, the CurrentPaneRequest resize logic is implemented
					// in connectrpc_websocket.go:524-550 and should be synchronized here.
					log.Warn("[StreamTerminal] CurrentPaneRequest received (unexpected - WebSocket handler should intercept this)")

				case *sessionv1.TerminalData_Error:
					// Client sent an error, log it
					log.Error("client error", "message", data.Error.Message, "code", data.Error.Code)
				}
			}
		}
	}()

	// Wait for either context cancellation or error, then wait for both
	// goroutines to actually stop before returning. Returning early lets
	// Connect close the underlying HTTP/2 stream (write trailers/end-stream);
	// if either goroutine is still mid-Send/Receive when that happens, the
	// concurrent writes to the same connection race — caught by -race even
	// with sendLocked in place, because sendLocked only serializes OUR two
	// goroutines against each other, not against Connect's own teardown write
	// once this function returns. Goroutine 1 is reliably bounded (its dup'd
	// fd's 250ms read deadline means it notices streamCtx.Done() promptly
	// regardless of PTY activity). Goroutine 2's stream.Receive() has no
	// equivalent deadline (connect-go's BidiStream doesn't expose one), so it
	// can genuinely still be blocked here — an earlier version of this code
	// gave up waiting after a short timeout and returned anyway, which is
	// exactly what let the race happen. logSlowShutdown never gives up: it
	// blocks until wg is actually done (so the race is structurally
	// impossible), merely logging if that's taking unusually long so a client
	// that never disconnects is still visible in logs rather than silently
	// leaking the goroutine.
	const shutdownWarnAfter = 2 * time.Second
	const outputShutdownGrace = 500 * time.Millisecond
	finish := func(reason string) {
		cancel()
		if paneEOF.Load() {
			// The input goroutine may be parked in stream.Receive, which cannot be
			// interrupted while the client stays connected. Join it briefly; if the
			// client is idle and still open, return anyway (Connect then ends the
			// stream and the pending Receive fails). That last case is a Receive
			// concurrent with teardown, accepted so a dead pane cannot pin the handler.
			log.Info("StreamTerminal: pane closed; ending stream", "session", initialMsg.SessionId)
			if !waitWithTimeout(&wg, shutdownWarnAfter) {
				log.Warn("StreamTerminal: input reader still waiting on the client after pane close", "session", initialMsg.SessionId)
			}
		} else {
			logSlowShutdown(&wg, shutdownWarnAfter, initialMsg.SessionId, reason)
		}
		select {
		case <-outputDone:
		case <-time.After(outputShutdownGrace):
			log.Warn("StreamTerminal: output reader still blocked in a PTY read; leaving it to exit on next output", "session", initialMsg.SessionId)
		}
		closeSends()
	}
	select {
	case <-streamCtx.Done():
		// An output-side error is sent before cancel(); prefer it over a clean exit.
		select {
		case err := <-errCh:
			log.Error("StreamTerminal error", "session", initialMsg.SessionId, "err", err)
			finish("error")
			return connect.NewError(connect.CodeInternal, err)
		default:
		}
		log.Info("StreamTerminal: context done", "session", initialMsg.SessionId)
		finish("context done")
		// A pane that closed because the session was hibernated or paused must not look
		// like a transient drop: a client that reconnects would wake it again.
		if paneEOF.Load() && (instance.IsHibernated() || instance.Paused()) {
			return connect.NewError(connect.CodeFailedPrecondition, fmt.Errorf("terminal closed: session is hibernated or paused"))
		}
		return nil // Clean shutdown
	case err := <-errCh:
		log.Error("StreamTerminal error", "session", initialMsg.SessionId, "err", err)
		finish("error")
		return connect.NewError(connect.CodeInternal, err)
	}
}

// initialReceiveError maps a failed first Receive to a status: a client that
// half-closes or cancels before sending anything is not a server fault.
func initialReceiveError(err error) error {
	switch {
	case errors.Is(err, io.EOF):
		return connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("stream closed before the initial message"))
	case errors.Is(err, context.Canceled):
		return connect.NewError(connect.CodeCanceled, err)
	case errors.Is(err, context.DeadlineExceeded):
		return connect.NewError(connect.CodeDeadlineExceeded, err)
	default:
		return connect.NewError(connect.CodeInternal, fmt.Errorf("failed to receive initial message: %w", err))
	}
}

// waitWithTimeout waits for wg to complete, returning true if it did so
// within timeout and false if the timeout elapsed first. On timeout, this
// bookkeeping goroutine itself is harmlessly leaked (it will eventually
// complete and close the now-unread done channel) — but the caller's own
// tracked goroutines may still be running and may still touch shared state
// (e.g. a stream) after this function returns false. Callers on the false
// path must treat that as a real, logged condition, not a no-op.
//
// StreamTerminal itself does NOT use this — see logSlowShutdown below for why
// "give up and return anyway" is unsafe there. Kept for its own direct test
// coverage (TestWaitWithTimeout) and as a building block other bounded-wait
// callers can use where returning on timeout doesn't race a shared resource.
func waitWithTimeout(wg *sync.WaitGroup, timeout time.Duration) bool {
	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()
	select {
	case <-done:
		return true
	case <-time.After(timeout):
		return false
	}
}

// logSlowShutdown blocks until wg completes — unconditionally, with no
// give-up. StreamTerminal's two goroutines both call stream.Send()/Receive();
// once this function's caller returns, Connect writes the stream's
// end-of-stream trailers on the same connection, which races with either
// goroutine if it's still mid-Send/Receive. The only way to make that
// structurally impossible is to never return while wg is incomplete — unlike
// waitWithTimeout, this cannot give up and let the caller proceed anyway.
//
// warnAfter only controls a one-time log line so a client that never
// disconnects (holding goroutine 2's stream.Receive() open indefinitely,
// since connect-go's BidiStream has no per-call read deadline to bound it)
// is visible in logs as a real leak, rather than either silently hanging
// forever unnoticed or racing the stream teardown.
func logSlowShutdown(wg *sync.WaitGroup, warnAfter time.Duration, sessionID, reason string) {
	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()
	select {
	case <-done:
		return
	case <-time.After(warnAfter):
		log.Warn("StreamTerminal: goroutines still running past warn threshold, waiting for them before returning (not giving up, to avoid racing Connect's stream teardown)",
			"session", sessionID, "reason", reason)
		<-done
	}
}
