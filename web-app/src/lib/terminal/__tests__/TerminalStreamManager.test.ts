/**
 * Tests for TerminalStreamManager - Write buffering, watermarks, chunked writes,
 * redraw throttling, and escape sequence safety.
 *
 * Follows StateApplicator.test.ts pattern with MockTerminal class.
 */

import { TerminalStreamManager, HIGH_WATERMARK, LOW_WATERMARK, CHUNK_SIZE, ANSI_SNAPSHOT_PREFIX, type SendFlowControlFn } from '../TerminalStreamManager';
import { MockTerminal } from './mockTerminal';

// RAF mock for deterministic testing
let rafCallback: FrameRequestCallback | null = null;
const rafCallbacks: FrameRequestCallback[] = [];

function setupRAFMock() {
  rafCallback = null;
  rafCallbacks.length = 0;
  global.requestAnimationFrame = (cb: FrameRequestCallback): number => {
    rafCallback = cb;
    rafCallbacks.push(cb);
    return rafCallbacks.length;
  };
  global.cancelAnimationFrame = (): void => {
    rafCallback = null;
  };
}

function flushRAF(): void {
  if (rafCallback) {
    const cb = rafCallback;
    rafCallback = null;
    cb(performance.now());
  }
}

function flushAllRAF(): void {
  while (rafCallback) {
    flushRAF();
  }
}

// Mock terminal that does NOT auto-invoke callbacks (for watermark testing)
class DelayedCallbackTerminal extends MockTerminal {
  private pendingCallbacks: Array<() => void> = [];

  write(data: string | Uint8Array, callback?: () => void): void {
    const str = typeof data === 'string' ? data : new TextDecoder().decode(data);
    // Store but do NOT auto-invoke callback
    (this as any).written = (this as any).written || [];
    // Access private via cast - just push tracking
    if (callback) {
      this.pendingCallbacks.push(callback);
    }
    // Call super's write without callback to avoid auto-invoke
    Object.getPrototypeOf(Object.getPrototypeOf(this)).write.call(this, data);
  }

  flushCallbacks(): void {
    const cbs = [...this.pendingCallbacks];
    this.pendingCallbacks = [];
    cbs.forEach(cb => cb());
  }

  getPendingCallbackCount(): number {
    return this.pendingCallbacks.length;
  }
}

describe('TerminalStreamManager', () => {
  let terminal: MockTerminal;
  let sendFlowControl: jest.Mock<ReturnType<SendFlowControlFn>, Parameters<SendFlowControlFn>>;
  let manager: TerminalStreamManager;

  beforeEach(() => {
    jest.useFakeTimers();
    // Set up RAF mock AFTER fake timers to ensure our mock isn't overridden
    setupRAFMock();

    terminal = new MockTerminal();
    sendFlowControl = jest.fn();
    manager = new TerminalStreamManager(terminal, sendFlowControl);

    // Suppress console output in tests
    jest.spyOn(console, 'log').mockImplementation(() => {});
    jest.spyOn(console, 'warn').mockImplementation(() => {});
  });

  afterEach(() => {
    jest.restoreAllMocks();
    jest.useRealTimers();
  });

  describe('small writes', () => {
    it('should write small data directly to terminal', () => {
      manager.write('Hello, World!');

      const written = terminal.getWrittenData();
      expect(written).toContain('Hello, World!');
    });

    it('should write multiple small outputs sequentially', () => {
      manager.write('Line 1\n');
      manager.write('Line 2\n');
      manager.write('Line 3\n');

      const written = terminal.getWrittenData();
      expect(written).toContain('Line 1\n');
      expect(written).toContain('Line 2\n');
      expect(written).toContain('Line 3\n');
    });
  });

  describe('large writes / chunking', () => {
    it('should write large data through enqueueWrite', async () => {
      // For the chunking test, use real timers since the async processWriteQueue
      // yields between chunks using RAF and awaits Promise resolution.
      jest.useRealTimers();

      // Re-setup RAF mock after switching to real timers.
      // Use an immediate-resolve mock so the queue processes without actual frames.
      global.requestAnimationFrame = (cb: FrameRequestCallback): number => {
        Promise.resolve().then(() => cb(performance.now()));
        return 1;
      };
      global.cancelAnimationFrame = (): void => {};

      const largeData = 'A'.repeat(CHUNK_SIZE + 1000);

      await manager.enqueueWrite(largeData);

      const written = terminal.getWrittenData();
      const totalWritten = written.join('').length;
      expect(totalWritten).toBe(largeData.length);

      // Restore fake timers and RAF mock for subsequent tests
      jest.useFakeTimers();
      setupRAFMock();
    });
  });

  describe('watermark flow control', () => {
    it('should start with watermark at 0 and not paused', () => {
      expect(manager.getWatermark()).toBe(0);
      expect(manager.getIsPaused()).toBe(false);
    });

    it('should not trigger pause for small writes', () => {
      manager.write('small data');

      expect(manager.getIsPaused()).toBe(false);
      expect(sendFlowControl).not.toHaveBeenCalled();
    });
  });

  describe('redraw throttling', () => {
    it('should pass through non-redraw output immediately', () => {
      manager.write('Normal text output');

      const written = terminal.getWrittenData();
      expect(written.some(w => w.includes('Normal text output'))).toBe(true);
    });

    it('should throttle full-screen redraw patterns', () => {
      // Full redraw pattern: cursor up followed by erase sequence (genuine full-screen redraw)
      const redraw1 = '\x1b[10A\x1b[2KRedraw content 1';
      const redraw2 = '\x1b[10A\x1b[2KRedraw content 2';

      manager.write(redraw1);
      manager.write(redraw2);

      // Only the latest should be pending (throttled)
      // After timer fires, latest should be flushed
      jest.advanceTimersByTime(100);

      const written = terminal.getWrittenData();
      // Should contain the latest redraw content
      expect(written.some(w => w.includes('Redraw content 2'))).toBe(true);
    });

    it('RedrawThrottler_should_notThrottle_When_chunkStartsWithCursorUpOnly', () => {
      // Cursor-up alone (no following erase sequence) — Ink incremental line update, NOT a full redraw.
      // Must reach xterm.js immediately without throttling.
      const inkIncremental = '\x1b[5AInk incremental line update';

      manager.write(inkIncremental);

      // Should be written through immediately (not held in throttle queue)
      const written = terminal.getWrittenData();
      expect(written.some(w => w.includes('Ink incremental line update'))).toBe(true);
    });

    it('RedrawThrottler_should_throttle_When_chunkIsGenuineFullRedraw', () => {
      // Cursor-up immediately followed by an erase-line sequence — genuine full-screen redraw.
      // Must be throttled (held back) until the timer fires.
      const fullRedraw = '\x1b[5A\x1b[2KFull screen content';

      manager.write(fullRedraw);

      // Should NOT have been written yet (still in throttle queue)
      const writtenBefore = terminal.getWrittenData();
      expect(writtenBefore.some(w => w.includes('Full screen content'))).toBe(false);

      // After throttle window expires, it should flush
      jest.advanceTimersByTime(33);
      const writtenAfter = terminal.getWrittenData();
      expect(writtenAfter.some(w => w.includes('Full screen content'))).toBe(true);
    });

    it('RedrawThrottler_should_letThrough_When_twoFullRedrawsExceedThrottleWindow', () => {
      // Two full-redraw chunks within 33ms: only the second should reach xterm.js (first is coalesced).
      const redraw1 = '\x1b[5A\x1b[2KFirst full redraw';
      const redraw2 = '\x1b[5A\x1b[2KSecond full redraw';

      manager.write(redraw1);
      // Advance less than the throttle window so the timer has not yet fired
      jest.advanceTimersByTime(10);
      manager.write(redraw2);

      // Neither should be written yet (throttle window hasn't elapsed)
      expect(terminal.getWrittenData().some(w => w.includes('First full redraw'))).toBe(false);
      expect(terminal.getWrittenData().some(w => w.includes('Second full redraw'))).toBe(false);

      // Advance past the throttle window — only the latest (second) should flush
      jest.advanceTimersByTime(33);
      const written = terminal.getWrittenData();
      expect(written.some(w => w.includes('Second full redraw'))).toBe(true);
      // First was coalesced and discarded
      expect(written.some(w => w.includes('First full redraw'))).toBe(false);
    });

    it('RedrawThrottler_should_flush_AtExact33ms_Boundary', () => {
      // Pin the exact 33ms boundary: content must NOT flush at 32ms and MUST flush at 33ms.
      const fullRedraw = '\x1b[5A\x1b[2KExact boundary content';

      manager.write(fullRedraw);

      // At 32ms the throttle window has not yet elapsed — should still be held
      jest.advanceTimersByTime(32);
      expect(terminal.getWrittenData().some(w => w.includes('Exact boundary content'))).toBe(false);

      // At 33ms the timer fires — content must be flushed
      jest.advanceTimersByTime(1);
      expect(terminal.getWrittenData().some(w => w.includes('Exact boundary content'))).toBe(true);
    });
  });

  describe('writeInitialContent', () => {
    it('should clear terminal and write content', async () => {
      await manager.writeInitialContent('Initial content here');

      expect(terminal.wasCleared()).toBe(true);
      const written = terminal.getWrittenData();
      expect(written.some(w => w.includes('Initial content here'))).toBe(true);
    });

    it('should scroll to bottom after writing', async () => {
      await manager.writeInitialContent('Content');

      expect(terminal.wasScrolledToBottom()).toBe(true);
    });
  });

  describe('escape sequence safety', () => {
    it('should handle partial ANSI escape at chunk boundary', () => {
      // Write with partial escape at end
      manager.write('Hello \x1b[31');
      // The escape parser buffers the partial sequence
      // Complete it with next write
      manager.write('mRed text\x1b[0m');

      const written = terminal.getWrittenData();
      const allText = written.join('');
      // Should contain complete color codes
      expect(allText).toContain('\x1b[31m');
      expect(allText).toContain('Red text');
    });
  });

  describe('mode transition refresh', () => {
    it('should schedule refresh on alternate screen exit', () => {
      manager.write('Before\x1b[?1049lAfter');

      // The mode transition schedules a refresh via RAF -- flush all pending
      flushAllRAF();

      const refreshes = terminal.getRefreshCalls();
      expect(refreshes.length).toBeGreaterThan(0);
      expect(refreshes[0].start).toBe(0);
      expect(refreshes[0].end).toBe(terminal.rows - 1);
    });
  });

  describe('first output tracking', () => {
    it('should call onFirstOutput callback on first write', () => {
      const onFirstOutput = jest.fn();
      manager.setOnFirstOutput(onFirstOutput);

      manager.write('First');
      expect(onFirstOutput).toHaveBeenCalledTimes(1);

      manager.write('Second');
      expect(onFirstOutput).toHaveBeenCalledTimes(1); // Not called again
    });
  });

  describe('cleanup', () => {
    it('should reset escape parser on cleanup', () => {
      // Write partial escape
      manager.write('Hello \x1b[31');
      manager.cleanup();

      // After cleanup, writing should start fresh (no buffered partial)
      terminal.resetTracking();
      const newManager = new TerminalStreamManager(terminal, sendFlowControl);
      newManager.write('Clean text');

      const written = terminal.getWrittenData();
      expect(written.some(w => w.includes('Clean text'))).toBe(true);
    });
  });

  // Regression coverage (reflect-and-fix, 2026-08-23) for the stale-buffer-overlap
  // bug: a post-resize/resync snapshot used to be appended onto whatever xterm
  // already had buffered (content reflowed under the terminal's OLD wrap state, or
  // rows the user had scrolled past), producing visibly overlapping/misaligned text.
  // ANSI_SNAPSHOT_PREFIX (mirroring connectrpc_websocket.go's ansiSnapshotPrefix) is
  // the server's reliable, trigger-independent signal that a chunk replaces the
  // whole screen rather than appending to it — write() is the single funnel every
  // output path goes through, so checking it here (not at each TerminalOutput.tsx
  // call site) means a future call site can't reintroduce the bug by forgetting to.
  describe('full-pane replacement snapshot detection (ANSI_SNAPSHOT_PREFIX)', () => {
    it('clears the terminal and fires onFullSnapshot when a write starts with ANSI_SNAPSHOT_PREFIX', () => {
      const onFullSnapshot = jest.fn();
      manager.setOnFullSnapshot(onFullSnapshot);

      manager.write(ANSI_SNAPSHOT_PREFIX + 'fresh pane content');

      expect(terminal.wasCleared()).toBe(true);
      expect(onFullSnapshot).toHaveBeenCalledTimes(1);
      expect(onFullSnapshot).toHaveBeenCalledWith(ANSI_SNAPSHOT_PREFIX + 'fresh pane content');
    });

    it('does not clear the terminal or fire onFullSnapshot for ordinary incremental output', () => {
      const onFullSnapshot = jest.fn();
      manager.setOnFullSnapshot(onFullSnapshot);

      manager.write('regular incremental output, no snapshot prefix');

      expect(terminal.wasCleared()).toBe(false);
      expect(onFullSnapshot).not.toHaveBeenCalled();
    });

    it('does not throw when a full-pane snapshot arrives with no onFullSnapshot callback registered', () => {
      // TerminalOutput.tsx always registers one, but write() must not assume a
      // caller has — clear() alone is the correctness-critical half of the fix.
      expect(() => manager.write(ANSI_SNAPSHOT_PREFIX + 'content')).not.toThrow();
      expect(terminal.wasCleared()).toBe(true);
    });
  });

  // Story 1.4.0 (Task 1.4.0a) — client-local altScreenActive tracking.
  describe('altScreenActive tracking (Task 1.4.0a)', () => {
    it('fires onAltScreenChange(true) once on entry and not again for repeated entry output', () => {
      const onAltScreenChange = jest.fn();
      manager.setOnAltScreenChange(onAltScreenChange);

      manager.write('\x1b[?1049hsome redrawn content');
      manager.write('more redrawn content, still alt screen');

      expect(onAltScreenChange).toHaveBeenCalledTimes(1);
      expect(onAltScreenChange).toHaveBeenCalledWith(true);
    });

    it('fires onAltScreenChange(false) on exit', () => {
      const onAltScreenChange = jest.fn();
      manager.setOnAltScreenChange(onAltScreenChange);

      manager.write('\x1b[?1049hentering alt screen');
      manager.write('\x1b[?1049lback to normal screen');

      expect(onAltScreenChange).toHaveBeenNthCalledWith(1, true);
      expect(onAltScreenChange).toHaveBeenNthCalledWith(2, false);
    });

    it('does not fire onAltScreenChange for ordinary output containing no mode markers', () => {
      const onAltScreenChange = jest.fn();
      manager.setOnAltScreenChange(onAltScreenChange);

      manager.write('plain incremental output');

      expect(onAltScreenChange).not.toHaveBeenCalled();
    });
  });

  // Story 1.4.1 (Task 1.4.1a) — AppScrollbackResponse dispatch, isolated from onFullSnapshot.
  describe('handleAppScrollback dispatch (Task 1.4.1a)', () => {
    it('calls onAppScrollback and not onFullSnapshot when an AppScrollbackResponse frame arrives', () => {
      const onAppScrollback = jest.fn();
      const onFullSnapshot = jest.fn();
      manager.setOnAppScrollback(onAppScrollback);
      manager.setOnFullSnapshot(onFullSnapshot);

      const frame = {
        content: '...transcript...',
        outcome: 1 /* DELIVERED */,
        program: 'claude',
        forwardId: 'fwd-1',
        blockedReason: 0,
      } as any;
      manager.handleAppScrollback(frame);

      expect(onAppScrollback).toHaveBeenCalledTimes(1);
      expect(onAppScrollback).toHaveBeenCalledWith(frame);
      expect(onFullSnapshot).not.toHaveBeenCalled();
    });

    it('calls onFullSnapshot (not onAppScrollback) for a normal ANSI_SNAPSHOT_PREFIX write immediately after', () => {
      const onAppScrollback = jest.fn();
      const onFullSnapshot = jest.fn();
      manager.setOnAppScrollback(onAppScrollback);
      manager.setOnFullSnapshot(onFullSnapshot);

      manager.handleAppScrollback({
        content: '...transcript...',
        outcome: 1,
        program: 'claude',
        forwardId: 'fwd-1',
        blockedReason: 0,
      } as any);
      manager.write(ANSI_SNAPSHOT_PREFIX + 'fresh pane content');

      expect(onFullSnapshot).toHaveBeenCalledTimes(1);
      expect(onAppScrollback).toHaveBeenCalledTimes(1); // unchanged from the prior call
    });

    it('does not throw when handleAppScrollback is called with no onAppScrollback callback registered', () => {
      expect(() => manager.handleAppScrollback({
        content: '', outcome: 4, program: 'claude', forwardId: 'fwd-2', blockedReason: 1,
      } as any)).not.toThrow();
    });
  });
});
