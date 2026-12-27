import type { AnalyticsEvent } from "@/lib/analytics/types";
import {
  defaultIsVisible,
  defaultListener,
  ECHO_TIMEOUT_MS,
  MAX_SAMPLE_MS,
  type TermLatencyStage,
} from "./terminalLatency";

/** What started a selection. Console-only: never a beacon field. */
export type SelectionOrigin = "click" | "step" | "auto_advance" | "deep_link";
/** `warm_hit` = a prewarmed pool entry (no producer until Story 3.4 `prewarm()` lands, so `select_ready_warm` is not emitted yet); `snapshot_then_live` = a reused pool entry (the name is historical: no snapshot is involved, but dashboards and the termlat whitelist key on it); `cold` = neither. */
export type WarmClass = "warm_hit" | "snapshot_then_live" | "cold";

/** Stages this module may beacon; the Go whitelist is internal/termlat's select-to-ready stages. */
export const SELECT_READY_STAGES = [
  "select_ready_cold",
  "select_ready_snapshot",
  "select_ready_warm",
  "select_to_mount",
  "mount_to_connect",
  "connect_to_first_data",
  "first_data_to_paint",
] as const satisfies readonly TermLatencyStage[];

export function stageForWarmClass(c: WarmClass): TermLatencyStage {
  switch (c) {
    case "cold":
      return "select_ready_cold";
    case "snapshot_then_live":
      return "select_ready_snapshot";
    case "warm_hit":
      return "select_ready_warm";
    default: {
      const unreachable: never = c;
      return unreachable;
    }
  }
}

export interface SelectToReadyOptions {
  now?: () => number;
  /** Runs cb on the next animation frame; injectable for tests. */
  raf?: (cb: () => void) => void;
  isVisible?: () => boolean;
  listener?: () => string;
  /** Extra console-only fields (renderer, ws_pool, viewport...). */
  debugContext?: () => Record<string, string>;
  log?: (line: string) => void;
}

type Sink = (e: AnalyticsEvent) => void;

interface Ctx {
  now: () => number;
  raf: (cb: () => void) => void;
  isCurrent: (token: object) => boolean;
  flush: (token: object, origin: SelectionOrigin, warm: WarmClass, marks: Marks) => void;
}
interface Marks {
  selectedAt: number;
  mountedAt: number;
  connectedAt: number;
  firstDataAt: number;
  paintedAt: number;
}

// Typestate chain: each phase exposes only the next legal transition, so a duplicate or
// out-of-order mark does not type-check. MountMarks below drives it and absorbs runtime repeats.
class Selected {
  constructor(private readonly ctx: Ctx, private readonly token: object, private readonly origin: SelectionOrigin, readonly selectedAt: number) {}
  mounted(warm: WarmClass): Mounted {
    return new Mounted(this.ctx, this.token, this.origin, warm, this.selectedAt, this.ctx.now());
  }
}
class Mounted {
  constructor(private readonly ctx: Ctx, private readonly token: object, private readonly origin: SelectionOrigin, private readonly warm: WarmClass, private readonly selectedAt: number, private readonly mountedAt: number) {}
  connected(): Connected {
    return new Connected(this.ctx, this.token, this.origin, this.warm, this.selectedAt, this.mountedAt, this.ctx.now());
  }
}
class Connected {
  constructor(private readonly ctx: Ctx, private readonly token: object, private readonly origin: SelectionOrigin, private readonly warm: WarmClass, private readonly selectedAt: number, private readonly mountedAt: number, private readonly connectedAt: number) {}
  firstData(): AwaitingPaint {
    return new AwaitingPaint(this.ctx, this.token, this.origin, this.warm, {
      selectedAt: this.selectedAt, mountedAt: this.mountedAt, connectedAt: this.connectedAt, firstDataAt: this.ctx.now(), paintedAt: 0,
    });
  }
}
class AwaitingPaint {
  private done = false;
  constructor(private readonly ctx: Ctx, private readonly token: object, private readonly origin: SelectionOrigin, private readonly warm: WarmClass, private readonly marks: Marks) {}
  complete(): void {
    if (this.done) return;
    this.done = true;
    if (!this.ctx.isCurrent(this.token)) return;
    this.ctx.flush(this.token, this.origin, this.warm, { ...this.marks, paintedAt: this.ctx.now() });
  }
  requestedAt(): number {
    return this.marks.firstDataAt;
  }
}

/** Handed to one TerminalOutput mount; calls are idempotent and tolerate any order. */
export interface MountMarks {
  connected(): void;
  firstData(): void;
}
export const NOOP_MARKS: MountMarks = { connected() {}, firstData() {} };

/** A shell pane shares the session id but is not the operator's terminal selection, so it never claims one. */
export function marksForPane(
  rec: Pick<SelectToReadyRecorder, "mount">,
  pane: { sessionId: string; shellId?: string },
  warm: WarmClass,
): MountMarks {
  return pane.shellId ? NOOP_MARKS : rec.mount(pane.sessionId, warm);
}

export interface SelectToReadyRecorder {
  /**
   * Stamp a selection event. A repeat for the session already pending is ignored while that selection is still
   * waiting for its terminal; a new session, or a claimed or expired pending selection, is replaced.
   */
  begin(sessionId: string, origin: SelectionOrigin): void;
  /** Claim the pending selection for a terminal mounting now. No pending selection (lazy tab, remount) yields a no-op. */
  mount(sessionId: string, warm: WarmClass): MountMarks;
  /** Where beacons go; set by useSelectTiming. Without a sink, samples are dropped. */
  setSink(sink: Sink | null): void;
  /** Called with the session id each time a selection's first paint completes, whatever the beacon sink or tab visibility. */
  onReady(listener: (sessionId: string) => void): () => void;
}

export function createSelectToReadyRecorder(opts: SelectToReadyOptions = {}): SelectToReadyRecorder {
  const now = opts.now ?? (() => performance.now());
  const raf = opts.raf ?? ((cb) => (typeof requestAnimationFrame === "function" ? requestAnimationFrame(() => cb()) : cb()));
  const isVisible = opts.isVisible ?? defaultIsVisible;
  const listener = opts.listener ?? defaultListener;
  const log = opts.log ?? ((line: string) => console.debug(line));
  let sink: Sink | null = null;
  const readyListeners = new Set<(sessionId: string) => void>();
  let pending: { token: object; sessionId: string; origin: SelectionOrigin; selected: Selected; marks?: MountMarks } | null = null;

  const emit = (stage: TermLatencyStage, ms: number) => {
    if (!sink || ms > MAX_SAMPLE_MS) return;
    sink({ name: "cm.term_latency", category: "performance", durationMs: Math.max(0, Math.round(ms)), labels: { stage, listener: listener() } });
  };

  const ctx: Ctx = {
    now,
    raf,
    isCurrent: (token) => pending?.token === token,
    flush(token, origin, warm, m) {
      const readyId = pending?.sessionId;
      pending = null;
      if (readyId !== undefined) readyListeners.forEach((l) => { try { l(readyId); } catch { /* a listener must not drop the sample */ } });
      if (!isVisible()) return;
      const total = m.paintedAt - m.selectedAt;
      if (total > MAX_SAMPLE_MS) return;
      emit(stageForWarmClass(warm), total);
      if (warm === "cold") {
        emit("select_to_mount", m.mountedAt - m.selectedAt);
        emit("mount_to_connect", m.connectedAt - m.mountedAt);
        emit("connect_to_first_data", m.firstDataAt - m.connectedAt);
        emit("first_data_to_paint", m.paintedAt - m.firstDataAt);
      }
      const extra = Object.entries(opts.debugContext?.() ?? {}).map(([k, v]) => ` ${k}=${v}`).join("");
      log(`[select_to_ready] origin=${origin} class=${warm} total=${Math.round(total)}ms${extra}`);
    },
  };

  return {
    setSink(s) {
      sink = s;
    },
    onReady(listener) {
      readyListeners.add(listener);
      return () => { readyListeners.delete(listener); };
    },
    begin(sessionId, origin) {
      const fresh = pending && now() - pending.selected.selectedAt <= ECHO_TIMEOUT_MS && !pending.marks;
      if (pending?.sessionId === sessionId && fresh) return;
      const token = {};
      pending = { token, sessionId, origin, selected: new Selected(ctx, token, origin, now()) };
    },
    mount(sessionId, warm) {
      const p = pending;
      if (!p || p.sessionId !== sessionId) return NOOP_MARKS;
      if (p.marks) return p.marks; // StrictMode runs initializers twice; both calls get the same handle
      let state: Mounted | Connected | AwaitingPaint = p.selected.mounted(warm);
      const connect = () => {
        if (state instanceof Mounted) state = state.connected();
      };
      p.marks = {
        connected: connect,
        firstData() {
          connect();
          if (!(state instanceof Connected)) return;
          const waiting = state.firstData();
          state = waiting;
          // Two frames: the first runs before the paint that follows the write, the second after it.
          raf(() => raf(() => {
            if (now() - waiting.requestedAt() > ECHO_TIMEOUT_MS) return; // hidden-tab rAF pause
            waiting.complete();
          }));
        },
      };
      return p.marks;
    },
  };
}

export const selectToReady = createSelectToReadyRecorder();
