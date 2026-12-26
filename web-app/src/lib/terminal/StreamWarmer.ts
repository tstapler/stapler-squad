/**
 * Non-React owner of review-queue stream warming (ADR-042). A warm is a short-lived prewarm stream
 * (`CurrentPaneRequest.prewarm`) that makes the server resize the neighbour's pane and hub now, while
 * nobody is looking, so the real attach skips the ~200 ms resize quiet-period wait. The warm stream is
 * never adopted: it ends on its own, so no Terminal, pool entry or input path is ever involved.
 */
import { shouldSkipWarm, type WarmEnvironment } from "./warmPolicy";

export interface WarmSize {
  cols: number;
  rows: number;
}

export type WarmOutcome = "warmed" | "cancelled" | "failed" | "skipped_hidden" | "skipped_recent" | "skipped_server";

/** The server answered but did not warm (flag off, session not live, hub busy): nothing is warm, so nothing is remembered. */
export class PrewarmSkippedError extends Error {
  constructor() {
    super("prewarm skipped by server");
    this.name = "PrewarmSkippedError";
  }
}

/** Resolves only when the hub holds the size; rejects with PrewarmSkippedError when the server declined, else on error; must reject (not hang) when `signal` aborts. */
export type OpenWarmStream = (sessionId: string, size: WarmSize, signal: AbortSignal) => Promise<void>;

export interface StreamWarmerOptions {
  open: OpenWarmStream;
  environment: () => WarmEnvironment;
  now?: () => number;
  /** Per-warm ceiling; the server's own bound is 3 s. */
  timeoutMs?: number;
  /** A warm stays valid this long: the hub keeps its negotiated size after the last viewer leaves. */
  freshMs?: number;
  onOutcome?: (sessionId: string, outcome: WarmOutcome) => void;
}

const DEFAULT_TIMEOUT_MS = 4_000;
const DEFAULT_FRESH_MS = 10 * 60_000;

export class StreamWarmer {
  private readonly now: () => number;
  private readonly timeoutMs: number;
  private readonly freshMs: number;
  private readonly warmedAt = new Map<string, number>();
  private wanted: { ids: string[]; size: WarmSize } | null = null;
  private inFlight: { id: string; abort: AbortController } | null = null;
  private pumping = false;
  private readonly outcomeCounts: Record<WarmOutcome, number> = { warmed: 0, cancelled: 0, failed: 0, skipped_hidden: 0, skipped_recent: 0, skipped_server: 0 };

  /** A snapshot of how many times each outcome occurred; mutating it changes nothing. */
  get counters(): Readonly<Record<WarmOutcome, number>> {
    return { ...this.outcomeCounts };
  }

  constructor(private readonly opts: StreamWarmerOptions) {
    this.now = opts.now ?? (() => Date.now());
    this.timeoutMs = opts.timeoutMs ?? DEFAULT_TIMEOUT_MS;
    this.freshMs = opts.freshMs ?? DEFAULT_FRESH_MS;
  }

  /** Replaces what should be warm. An in-flight warm for an item no longer wanted is aborted; the rest run one at a time. */
  setTargets(ids: readonly string[], size: WarmSize | null): void {
    this.pruneStale();
    this.wanted = size && ids.length > 0 ? { ids: [...ids], size } : null;
    if (this.inFlight && !this.wanted?.ids.includes(this.inFlight.id)) this.inFlight.abort.abort();
    void this.pump();
  }

  /** Entries past freshMs can never read as fresh again; drop them so the map does not grow with every size and session seen. */
  private pruneStale(): void {
    const t = this.now();
    for (const [k, at] of this.warmedAt) if (t - at >= this.freshMs) this.warmedAt.delete(k);
  }

  cancelAll(): void {
    this.setTargets([], null);
  }

  /** A real attach at `size` proves the hub holds it; no need to warm that item again. */
  noteAttached(sessionId: string, size: WarmSize): void {
    this.warmedAt.set(this.key(sessionId, size), this.now());
  }

  private key(id: string, size: WarmSize): string {
    return `${id}|${size.cols}x${size.rows}`;
  }

  private isFresh(id: string, size: WarmSize): boolean {
    const at = this.warmedAt.get(this.key(id, size));
    return at !== undefined && this.now() - at < this.freshMs;
  }

  private record(id: string, outcome: WarmOutcome): void {
    this.outcomeCounts[outcome]++;
    this.opts.onOutcome?.(id, outcome);
  }

  private async pump(): Promise<void> {
    if (this.pumping) return;
    this.pumping = true;
    try {
      for (let next = this.nextTarget(); next; next = this.nextTarget()) {
        await this.warmOne(next.id, next.size);
      }
    } finally {
      this.pumping = false;
    }
  }

  private nextTarget(): { id: string; size: WarmSize } | null {
    const w = this.wanted;
    if (!w) return null;
    if (shouldSkipWarm(this.opts.environment())) {
      this.record(w.ids[0], "skipped_hidden");
      this.wanted = null;
      return null;
    }
    const id = w.ids.find((candidate) => !this.isFresh(candidate, w.size));
    if (id === undefined) {
      this.wanted = null;
      return null;
    }
    return { id, size: w.size };
  }

  private async warmOne(id: string, size: WarmSize): Promise<void> {
    const abort = new AbortController();
    this.inFlight = { id, abort };
    const wantedAtStart = this.wanted;
    let timedOut = false;
    const timer = setTimeout(() => { timedOut = true; abort.abort(); }, this.timeoutMs);
    try {
      await this.opts.open(id, size, abort.signal);
      this.warmedAt.set(this.key(id, size), this.now());
      this.record(id, "warmed");
    } catch (err) {
      // Either the wanted set moved on (aborted), the server declined, or the probe failed; none is user-visible.
      const aborted = abort.signal.aborted && !timedOut;
      this.record(id, aborted ? "cancelled" : err instanceof PrewarmSkippedError ? "skipped_server" : "failed");
      // A failed or cancelled item is dropped from this round so the loop cannot spin on it.
      if (this.wanted && this.wanted === wantedAtStart) this.wanted = { ...this.wanted, ids: this.wanted.ids.filter((x) => x !== id) };
    } finally {
      clearTimeout(timer);
      this.inFlight = null;
    }
  }
}
