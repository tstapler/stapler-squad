/**
 * TerminalStreamManager - Write buffering, watermark flow control, chunked writes,
 * redraw throttling, and escape sequence safety for xterm.js.
 *
 * This is a pure imperative class (no React dependency). It encapsulates the
 * terminal write pipeline that was previously scattered across TerminalOutput.tsx.
 *
 * Lifecycle: Create an instance in a ref, call methods from effects, call cleanup() on unmount.
 */

import { EscapeSequenceParser } from './EscapeSequenceParser';
import { RedrawThrottler } from './RedrawThrottler';
import { TerminalDebugMonitor } from './TerminalDebugMonitor';
import type { ScrollForwardOutcome, ScrollBlockedReason } from '@/gen/session/v1/events_pb';

/** Minimal terminal interface (subset of xterm.js Terminal) */
export interface ITerminal {
  rows: number;
  cols: number;
  write(data: string | Uint8Array, callback?: () => void): void;
  clear(): void;
  refresh(start: number, end: number): void;
  scrollToBottom(): void;
  buffer: {
    active: { cursorY: number; viewportY: number; length: number };
    normal: { length: number };
  };
}

/** Callback for sending flow control signals upstream */
export type SendFlowControlFn = (paused: boolean, watermark?: number) => void;

// ---- Constants ----
const HIGH_WATERMARK = 100000; // 100KB - pause when buffer exceeds this
const LOW_WATERMARK = 10000;   // 10KB - resume when buffer drops below this
const CHUNK_SIZE = 16384;      // 16KB chunks
const CHUNK_DELAY_MS = 0;      // Yield to event loop between chunks

/**
 * Mirrors connectrpc_websocket.go's `ansiSnapshotPrefix` (DECSTR + erase-screen +
 * cursor-home). The server prepends this exact byte sequence to every full-pane
 * replacement snapshot it sends — the post-resize capture, visibility/focus resync,
 * and reconnect snapshot all use it — so its presence at the start of a chunk is a
 * reliable, trigger-independent signal that this chunk replaces the whole screen
 * rather than appending to it.
 *
 * Checked once, here, inside write() — the single funnel every output path (live
 * streaming, resize snapshots, resync snapshots, and the RESIZING-queue flush in
 * TerminalOutput.tsx) already goes through — rather than at each call site, so a
 * future call site can't reintroduce the stale-buffer-overlap bug by forgetting to
 * check it.
 */
export const ANSI_SNAPSHOT_PREFIX = "\x1b[!p\x1b[2J\x1b[H";

/**
 * One AppScrollbackResponse frame (Story 1.4.1, Epic 1.3's `Instance.ForwardScroll`),
 * decoded to a plain string for the client's rendering layer.
 */
export interface AppScrollbackFrame {
  content: string;
  outcome: ScrollForwardOutcome;
  program: string;
  forwardId: string;
  blockedReason: ScrollBlockedReason;
}

export class TerminalStreamManager {
  private terminal: ITerminal;
  private sendFlowControl: SendFlowControlFn;

  // Pending write operations tracking
  private pendingWrites: number = 0;
  private totalBytesWritten: number = 0;
  private totalBytesCompleted: number = 0;

  // Watermark flow control
  private watermark: number = 0;
  private isPaused: boolean = false;

  // Chunked write queue
  private writeQueue: Array<{ data: string; resolve: () => void }> = [];
  private isProcessingQueue: boolean = false;

  // Escape sequence parser
  private escapeParser: EscapeSequenceParser = new EscapeSequenceParser();

  // Redraw throttler
  private redrawThrottler: RedrawThrottler;

  // Debug instrumentation (write/refresh monkey-patching), gated on the
  // `debug-terminal` localStorage flag — see installDebugMonitor().
  private debugMonitor: TerminalDebugMonitor = new TerminalDebugMonitor();

  // Write-lock: prevents live output from being written while initial/paged history is loading.
  // Live writes received during the lock are queued and flushed once the history write completes.
  private isWritingInitialContent: boolean = false;
  private pendingLiveWrites: string[] = [];

  // SerializeAddon for prependScrollbackBatch (injected externally after addon is loaded)
  private serializeAddon?: { serialize(): string };

  // First output tracking
  private firstOutputReceived: boolean = false;
  private onFirstOutput: (() => void) | null = null;

  // Invoked whenever write() detects a full-pane replacement snapshot (see
  // ANSI_SNAPSHOT_PREFIX), after this.terminal.clear() has already run — lets the
  // caller reset state it owns that the manager doesn't (e.g. TerminalOutput.tsx's
  // scrollback-paging refs). Receives the snapshot so the caller can tell its content apart.
  private onFullSnapshot: ((snapshot: string) => void) | null = null;

  // Story 1.4.0 — client-local mirror of the server's AltScreenTracker (Task 1.1.1a),
  // observed independently off the same escape sequences already flowing through
  // write() rather than round-tripped over the wire. Purely a local scroll-up-trigger
  // decision (see TerminalOutput.tsx's wheel listener / useTerminalGestures wiring);
  // the server keeps its own copy for the safety-gate role, and the two are not meant
  // to be reconciled — they observe the same bytes independently by design.
  private altScreenActive: boolean = false;
  private onAltScreenChange: ((active: boolean) => void) | null = null;

  // Story 1.4.1 — registered handler for a captured AppScrollbackResponse frame.
  // Deliberately dispatched through handleAppScrollback(), a distinct entry point
  // from write()'s ANSI_SNAPSHOT_PREFIX sniff, so a concurrent resize resync's
  // onFullSnapshot can never fire for this message type and vice versa
  // (research/architecture.md §6).
  private onAppScrollback: ((frame: AppScrollbackFrame) => void) | null = null;

  // Story 3 (Task 3.6 / Bug 3) — set by cleanup(). See cleanup()'s doc comment.
  private disposed: boolean = false;

  constructor(terminal: ITerminal, sendFlowControl: SendFlowControlFn) {
    this.terminal = terminal;
    this.sendFlowControl = sendFlowControl;

    this.redrawThrottler = new RedrawThrottler((data) => {
      const safeOutput = this.escapeParser.processChunk(data);
      this.handleProcessedOutput(safeOutput);
    });
  }

  /** Set a callback invoked once on first output received. */
  setOnFirstOutput(cb: () => void): void {
    this.onFirstOutput = cb;
  }

  /** Set a callback invoked whenever a full-pane replacement snapshot is detected in write(). */
  setOnFullSnapshot(cb: (snapshot: string) => void): void {
    this.onFullSnapshot = cb;
  }

  /**
   * Set a callback invoked whenever altScreenActive changes value (Task 1.4.0a) —
   * called only on an actual transition, mirroring the server-side
   * `AltScreenTracker.Observe`'s `changed` return convention.
   */
  setOnAltScreenChange(cb: (active: boolean) => void): void {
    this.onAltScreenChange = cb;
  }

  /**
   * Marks altScreenActive true from the server-authoritative
   * TerminalOutput.alt_screen_active hint (only ever present on an
   * initial-connect/post-resize snapshot — see useTerminalStream.ts's
   * onAltScreenActiveHint doc comment) rather than inferring it from
   * scanning content bytes, which a capture-pane-derived snapshot can never
   * carry the DECSET 1049h marker for. Fires onAltScreenChange only on an
   * actual transition, mirroring the server-side `AltScreenTracker.Observe`'s
   * `changed` return convention.
   */
  setAltScreenActive(): void {
    if (!this.altScreenActive) {
      this.altScreenActive = true;
      this.onAltScreenChange?.(true);
    }
  }

  /** See setAltScreenActive()'s doc comment — the inactive counterpart. */
  setAltScreenInactive(): void {
    if (this.altScreenActive) {
      this.altScreenActive = false;
      this.onAltScreenChange?.(false);
    }
  }

  /** Set a callback invoked when handleAppScrollback() dispatches a captured frame (Task 1.4.1a). */
  setOnAppScrollback(cb: (frame: AppScrollbackFrame) => void): void {
    this.onAppScrollback = cb;
  }

  /**
   * Dispatch a captured AppScrollbackResponse frame to the registered
   * onAppScrollback callback. Never routes through write()/onFullSnapshot —
   * see this.onAppScrollback's doc comment.
   */
  handleAppScrollback(frame: AppScrollbackFrame): void {
    this.onAppScrollback?.(frame);
  }

  /** Inject a SerializeAddon for prependScrollbackBatch (serialize-clear-rewrite pattern). */
  setSerializeAddon(addon: { serialize(): string }): void {
    this.serializeAddon = addon;
  }

  /** Update the sendFlowControl callback (e.g., after reconnection). */
  updateSendFlowControl(fn: SendFlowControlFn): void {
    this.sendFlowControl = fn;
  }

  /** Install debug instrumentation (write/refresh monkey-patching). See TerminalDebugMonitor. */
  installDebugMonitor(): void {
    this.debugMonitor.install(this.terminal);
  }

  /** True when verbose terminal debug logging is enabled via localStorage. */
  private isDebugTerminalEnabled(): boolean {
    return typeof window !== "undefined" && localStorage.getItem("debug-terminal") === "true";
  }

  /**
   * Write output to the terminal with throttling, escape sequence safety, and flow control.
   * This is the primary entry point for streaming output.
   */
  write(output: string): void {
    if (this.disposed) return;

    // Write-lock: if writeInitialContent or prependScrollbackBatch is in progress,
    // queue live output to avoid interleaving history with live data (Pitfall #1 and #8).
    if (this.isWritingInitialContent) {
      this.pendingLiveWrites.push(output);
      return;
    }

    // A full-pane replacement snapshot must replace the screen, not append to it —
    // see ANSI_SNAPSHOT_PREFIX's doc comment. Without this, stale rows from before
    // the snapshot (reflowed under the terminal's previous wrap state, or content
    // the user had scrolled past) sit underneath the fresh content instead of being
    // replaced by it.
    if (output.startsWith(ANSI_SNAPSHOT_PREFIX)) {
      this.terminal.clear();
      this.onFullSnapshot?.(output);
    }

    // Track first output
    if (!this.firstOutputReceived) {
      this.firstOutputReceived = true;
      this.onFirstOutput?.();
    }

    // Throttle rapid full-screen redraws to prevent flickering
    const result = this.redrawThrottler.process(output);
    if (result) {
      const safeOutput = this.escapeParser.processChunk(result);
      this.handleProcessedOutput(safeOutput);
    }
  }

  /**
   * Write initial content (e.g., from currentPaneResponse).
   * Clears terminal, enqueues content via chunked write, scrolls to bottom.
   * Holds a write-lock for the duration to prevent live output from interleaving.
   *
   * @returns Promise that resolves when the write completes.
   */
  async writeInitialContent(content: string): Promise<void> {
    if (this.disposed) return;
    this.isWritingInitialContent = true;
    try {
      this.terminal.clear();
      // Note: initial/history content here is a tmux capture-pane-derived
      // snapshot, which can never itself carry a DECSET 1049h marker (it's a
      // rendered text snapshot, not a replay of the raw byte stream) — so
      // scanning it for alt-screen transitions would never find anything.
      // setAltScreenActive()/setAltScreenInactive(), driven by the
      // server-authoritative TerminalOutput.alt_screen_active field, is what
      // actually establishes correct alt-screen state on connect; see their
      // doc comments.
      await this.enqueueWrite(content);
      this.terminal.scrollToBottom();

      // Delayed scrolls in case content is still rendering.
      // Large scrollback can take >100ms to fully render on slower machines.
      setTimeout(() => this.terminal.scrollToBottom(), 10);
      setTimeout(() => this.terminal.scrollToBottom(), 100);
      setTimeout(() => this.terminal.scrollToBottom(), 500);
    } finally {
      this.isWritingInitialContent = false;
      // Flush any live writes that arrived during history loading (in order)
      const pending = this.pendingLiveWrites.splice(0);
      for (const chunk of pending) {
        this.write(chunk);
      }
    }
  }

  /**
   * Prepend historical scrollback above the current terminal content.
   * Uses the serialize-clear-rewrite pattern (ADR-010):
   *   1. Serialize current buffer (if SerializeAddon available)
   *   2. Clear terminal
   *   3. Write older history
   *   4. Write saved current content
   *   5. Scroll to bottom
   *
   * Holds a write-lock for the duration to prevent live output from interleaving.
   *
   * @returns Promise that resolves when the write completes.
   */
  async prependScrollbackBatch(content: string): Promise<void> {
    if (this.disposed) return;
    this.isWritingInitialContent = true;
    try {
      if (!this.serializeAddon) {
        // Degraded mode: SerializeAddon not available — cannot serialize current buffer before
        // clearing, so we skip the clear and simply append the history content. The history
        // will appear after the current content (wrong order) but current content is preserved.
        // This is preferable to clearing and losing the existing terminal output (Bug 6 fix).
        console.warn('[TerminalStreamManager] SerializeAddon not available — appending history without clear (degraded mode)');
        await this.enqueueWrite(content);
        return;
      }

      // Serialize current buffer state before clearing
      const serialized = this.serializeAddon.serialize();

      this.terminal.clear();
      await this.enqueueWrite(content);
      if (serialized) {
        await this.enqueueWrite(serialized);
      }
      this.terminal.scrollToBottom();
    } finally {
      this.isWritingInitialContent = false;
      // Flush any live writes that arrived during history loading (in order)
      const pending = this.pendingLiveWrites.splice(0);
      for (const chunk of pending) {
        this.write(chunk);
      }
    }
  }

  /**
   * Task 1.4.0a — track altScreenActive off the same enter/exit markers the
   * needsRefresh scan in handleProcessedOutput already watches for exit.
   * lastIndexOf + compare (rather than two independent .includes() checks)
   * resolves the rare case where a single throttled chunk contains both an
   * exit and a re-entry by picking whichever marker occurs later in the chunk.
   */
  private updateAltScreenActive(safeOutput: string): void {
    const altEnterIdx = Math.max(safeOutput.lastIndexOf('\x1b[?1049h'), safeOutput.lastIndexOf('\x1b[?47h'));
    const altExitIdx = Math.max(safeOutput.lastIndexOf('\x1b[?1049l'), safeOutput.lastIndexOf('\x1b[?47l'));
    if (altEnterIdx < 0 && altExitIdx < 0) return;

    if (altEnterIdx > altExitIdx) {
      this.setAltScreenActive();
    } else {
      this.setAltScreenInactive();
    }
  }

  /**
   * Handle processed output by routing through the appropriate write path
   * (raw direct/chunked or state batching).
   */
  private handleProcessedOutput(safeOutput: string): void {
    if (safeOutput.length === 0) return;

    this.updateAltScreenActive(safeOutput);

    // Detect terminal mode transitions that may need a refresh
    const needsRefresh =
      safeOutput.includes('\x1b[?1049l') ||
      safeOutput.includes('\x1b[?47l') ||
      safeOutput.includes('\x1b[?2026l') ||
      safeOutput.includes('\x1b[?25h');

    if (needsRefresh) {
      requestAnimationFrame(() => {
        this.terminal.refresh(0, this.terminal.rows - 1);
        if (typeof window !== "undefined" && localStorage.getItem("debug-terminal") === "true") {
          console.log('[TerminalStreamManager] Forced refresh after mode transition', {
            alternateScreenExit: safeOutput.includes('\x1b[?1049l') || safeOutput.includes('\x1b[?47l'),
            syncUpdateEnd: safeOutput.includes('\x1b[?2026l'),
            cursorRestore: safeOutput.includes('\x1b[?25h'),
          });
        }
      });
    }

    // For small writes, write directly for lowest latency with flow control tracking
    if (safeOutput.length <= CHUNK_SIZE) {
      this.writeDirectWithFlowControl(safeOutput);
    } else {
      // Large write - use chunked queue to prevent UI freezing
      this.enqueueWrite(safeOutput);
    }
  }

  /** Direct write with watermark tracking (fast path for small data). */
  private writeDirectWithFlowControl(data: string): void {
    this.pendingWrites++;
    this.totalBytesWritten += data.length;
    this.watermark += data.length;

    // Check if we should pause upstream
    if (this.watermark > HIGH_WATERMARK && !this.isPaused) {
      this.isPaused = true;
      console.warn(`[FlowControl] HIGH WATERMARK EXCEEDED - Pausing stream (watermark: ${this.watermark} bytes)`);
      this.sendFlowControl(true, this.watermark);
    }

    this.terminal.write(data, () => {
      this.pendingWrites = Math.max(0, this.pendingWrites - 1);
      this.totalBytesCompleted += data.length;
      this.watermark = Math.max(0, this.watermark - data.length);

      if (this.watermark < LOW_WATERMARK && this.isPaused) {
        this.isPaused = false;
        console.log(`[FlowControl] LOW WATERMARK REACHED - Resuming stream (watermark: ${this.watermark} bytes)`);
        this.sendFlowControl(false, this.watermark);
      }

      if (typeof window !== "undefined" && localStorage.getItem("debug-terminal") === "true") {
        console.log('[FlowControl] Write completed', {
          bytes: data.length,
          watermark: this.watermark,
          paused: this.isPaused,
          pending: this.pendingWrites,
          totalWritten: this.totalBytesWritten,
          totalCompleted: this.totalBytesCompleted,
          backlog: this.totalBytesWritten - this.totalBytesCompleted,
        });
      }
    });
  }

  /** Enqueue data for chunked writing (large data path). */
  enqueueWrite(data: string): Promise<void> {
    return new Promise((resolve) => {
      this.writeQueue.push({ data, resolve });
      this.processWriteQueue();
    });
  }

  /** Process the write queue sequentially with chunking. */
  private async processWriteQueue(): Promise<void> {
    if (this.isProcessingQueue || this.writeQueue.length === 0) {
      return;
    }

    this.isProcessingQueue = true;

    while (this.writeQueue.length > 0) {
      if (this.disposed) {
        // Drop remaining queued items without writing — cleanup() already
        // cleared writeQueue, but a chunked item mid-flight re-checks this
        // flag between chunks (writeChunkedWithFlowControl), so this outer
        // guard only matters if cleanup() ran between two top-level queue
        // items.
        this.writeQueue.length = 0;
        break;
      }

      const item = this.writeQueue[0];
      const data = item.data;

      if (data.length <= CHUNK_SIZE) {
        await this.writeWithFlowControl(data);
      } else {
        await this.writeChunkedWithFlowControl(data);
      }

      this.writeQueue.shift();
      item.resolve();
    }

    this.isProcessingQueue = false;
  }

  /**
   * Write large data in CHUNK_SIZE pieces via writeWithFlowControl(), yielding
   * to the UI event loop between chunks. Re-checks `disposed` before every
   * chunk (Task 3.6 / Bug 3) — dispose() can land between any two chunks of a
   * large writeInitialContent()/prependScrollbackBatch() write, and the whole
   * point is to stop mid-item, not just between queue items.
   */
  private async writeChunkedWithFlowControl(data: string): Promise<void> {
    const totalChunks = Math.ceil(data.length / CHUNK_SIZE);

    if (this.isDebugTerminalEnabled()) {
      console.log(`[FlowControl] Chunking large write: ${data.length} bytes into ${totalChunks} chunks`);
    }

    for (let i = 0; i < data.length; i += CHUNK_SIZE) {
      if (this.disposed) break;

      const chunk = data.slice(i, Math.min(i + CHUNK_SIZE, data.length));
      const chunkIndex = Math.floor(i / CHUNK_SIZE) + 1;

      await this.writeWithFlowControl(chunk, `chunk ${chunkIndex}/${totalChunks}`);

      // Yield to UI between chunks
      if (i + CHUNK_SIZE < data.length) {
        await this.yieldToUI();
      }
    }

    if (this.isDebugTerminalEnabled()) {
      console.log(`[FlowControl] Completed chunked write: ${data.length} bytes`);
    }
  }

  /** Yield to the UI event loop between chunks (next rAF, or a fixed delay if configured). */
  private yieldToUI(): Promise<void> {
    return new Promise<void>((resolve) => {
      if (CHUNK_DELAY_MS > 0) {
        setTimeout(resolve, CHUNK_DELAY_MS);
      } else {
        requestAnimationFrame(() => resolve());
      }
    });
  }

  /**
   * Write one piece of data to the terminal with watermark-based flow-control
   * pause/resume around it. Shared by processWriteQueue()'s small-direct-write
   * path and writeChunkedWithFlowControl()'s per-chunk path — both need the
   * identical pause-before/resume-after shape, previously duplicated inline.
   *
   * @param logContext optional context (e.g. "chunk 2/5") interpolated into
   *   the watermark pause/resume debug log lines.
   */
  private writeWithFlowControl(piece: string, logContext?: string): Promise<void> {
    return new Promise<void>((resolve) => {
      this.watermark += piece.length;

      if (this.watermark > HIGH_WATERMARK && !this.isPaused) {
        this.isPaused = true;
        console.warn(`[FlowControl] HIGH WATERMARK EXCEEDED${logContext ? ` during ${logContext}` : ''} - Pausing stream (watermark: ${this.watermark} bytes)`);
        this.sendFlowControl(true, this.watermark);
      }

      this.terminal.write(piece, () => {
        this.watermark = Math.max(0, this.watermark - piece.length);

        if (this.watermark < LOW_WATERMARK && this.isPaused) {
          this.isPaused = false;
          console.log(`[FlowControl] LOW WATERMARK REACHED${logContext ? ` after ${logContext}` : ''} - Resuming stream (watermark: ${this.watermark} bytes)`);
          this.sendFlowControl(false, this.watermark);
        }
        resolve();
      });
    });
  }

  /** Clean up all pending state on unmount. */
  cleanup(): void {
    // Reset escape sequence parser
    this.escapeParser.reset();

    // Cleanup redraw throttler
    this.redrawThrottler.cleanup();

    // Restore original terminal methods if debug monitoring was installed
    // (also nulls out the captured refs — see TerminalDebugMonitor.restore's
    // Pitfall #7 doc comment on GC retention of a disposed terminal).
    this.debugMonitor.restore(this.terminal);

    // Clear any pending live writes
    this.pendingLiveWrites.length = 0;

    // Task 3.6 / Bug 3 — stop issuing further terminal.write() calls after
    // cleanup(). Pooled terminals (TerminalPool.tsx) reuse the underlying
    // xterm.js Terminal across sessions, so a manager whose owning
    // TerminalOutput has already unmounted mid-chunked-write must not keep
    // writing into a Terminal that may now belong to a different session.
    // Checked in write()/writeInitialContent()/prependScrollbackBatch() and
    // between chunks in writeChunkedWithFlowControl() — never mid-chunk (an
    // in-flight terminal.write() call always completes; only the *next* one
    // is skipped).
    this.disposed = true;
    this.writeQueue.length = 0;
  }

  // ---- Test/debug accessors ----

  /** Get current watermark level (for testing). */
  getWatermark(): number {
    return this.watermark;
  }

  /** Check if flow control is paused (for testing). */
  getIsPaused(): boolean {
    return this.isPaused;
  }
}

// Export constants for testing
export { HIGH_WATERMARK, LOW_WATERMARK, CHUNK_SIZE };
