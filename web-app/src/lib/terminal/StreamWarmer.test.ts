import { PrewarmSkippedError, StreamWarmer, type OpenWarmStream, type WarmOutcome } from "./StreamWarmer";

const SIZE = { cols: 120, rows: 40 };
const VISIBLE = { hidden: false, saveData: false };

interface Pending { id: string; resolve: () => void; reject: (e: unknown) => void; signal: AbortSignal }

/** An `open` whose warms stay in flight until the test settles them. */
function controlledOpen() {
  const pending: Pending[] = [];
  const open: OpenWarmStream = (id, _size, signal) =>
    new Promise<void>((resolve, reject) => {
      pending.push({ id, resolve, reject, signal });
      signal.addEventListener("abort", () => reject(new DOMException("aborted", "AbortError")));
    });
  return { open, pending };
}

const flush = () => new Promise((r) => setTimeout(r, 0));

function makeWarmer(open: OpenWarmStream, env = () => VISIBLE, extra: Partial<ConstructorParameters<typeof StreamWarmer>[0]> = {}) {
  const outcomes: [string, WarmOutcome][] = [];
  const warmer = new StreamWarmer({ open, environment: env, onOutcome: (id, o) => outcomes.push([id, o]), ...extra });
  return { warmer, outcomes };
}

describe("StreamWarmer", () => {
  it("warmer_should_RunOneWarmAtATimeInPriorityOrder", async () => {
    const { open, pending } = controlledOpen();
    const { warmer } = makeWarmer(open);
    warmer.setTargets(["n1", "n2", "p1"], SIZE);
    await flush();
    expect(pending.map((p) => p.id)).toEqual(["n1"]);
    pending[0].resolve();
    await flush();
    expect(pending.map((p) => p.id)).toEqual(["n1", "n2"]);
  });

  it("warmer_should_AbortTheInFlightWarm_When_ItLeavesTheWantedSet", async () => {
    const { open, pending } = controlledOpen();
    const { warmer, outcomes } = makeWarmer(open);
    warmer.setTargets(["n1"], SIZE);
    await flush();
    warmer.setTargets(["z1"], SIZE);
    await flush();
    expect(pending[0].signal.aborted).toBe(true);
    expect(outcomes[0]).toEqual(["n1", "cancelled"]);
    expect(pending.map((p) => p.id)).toEqual(["n1", "z1"]);
  });

  it("warmer_should_KeepTheInFlightWarm_When_ItIsStillWanted", async () => {
    const { open, pending } = controlledOpen();
    const { warmer } = makeWarmer(open);
    warmer.setTargets(["n1", "n2"], SIZE);
    await flush();
    warmer.setTargets(["n1", "n2", "p1"], SIZE);
    await flush();
    expect(pending[0].signal.aborted).toBe(false);
    expect(pending).toHaveLength(1);
  });

  it("warmer_should_NotWarmAgain_When_ItemWasWarmedOrAttachedRecently", async () => {
    const { open, pending } = controlledOpen();
    const { warmer } = makeWarmer(open);
    warmer.noteAttached("n1", SIZE);
    warmer.setTargets(["n1", "n2"], SIZE);
    await flush();
    expect(pending.map((p) => p.id)).toEqual(["n2"]);
    pending[0].resolve();
    await flush();
    warmer.setTargets(["n2"], SIZE);
    await flush();
    expect(pending).toHaveLength(1);
  });

  it("warmer_should_WarmAgain_When_TheSizeChanged_Or_TheWarmWentStale", async () => {
    let now = 0;
    const { open, pending } = controlledOpen();
    const { warmer } = makeWarmer(open, () => VISIBLE, { now: () => now, freshMs: 1000 });
    warmer.noteAttached("n1", SIZE);
    warmer.setTargets(["n1"], { cols: 90, rows: 30 });
    await flush();
    expect(pending.map((p) => p.id)).toEqual(["n1"]);
    pending[0].resolve();
    await flush();
    now = 5000;
    warmer.setTargets(["n1"], { cols: 90, rows: 30 });
    await flush();
    expect(pending).toHaveLength(2);
  });

  it("warmer_should_SkipEverything_When_TabHiddenOrSaveData", async () => {
    const { open, pending } = controlledOpen();
    const { warmer, outcomes } = makeWarmer(open, () => ({ hidden: true, saveData: false }));
    warmer.setTargets(["n1"], SIZE);
    await flush();
    expect(pending).toHaveLength(0);
    expect(outcomes).toEqual([["n1", "skipped_hidden"]]);
  });

  it("warmer_should_RecordFailedAndMoveOn_When_AWarmRejects", async () => {
    const { open, pending } = controlledOpen();
    const { warmer, outcomes } = makeWarmer(open);
    warmer.setTargets(["n1", "n2"], SIZE);
    await flush();
    pending[0].reject(new Error("boom"));
    await flush();
    expect(outcomes[0]).toEqual(["n1", "failed"]);
    expect(pending.map((p) => p.id)).toEqual(["n1", "n2"]);
  });

  it("warmer_should_AbortAndReportFailed_When_AWarmTimesOut", async () => {
    jest.useFakeTimers();
    try {
      const { open, pending } = controlledOpen();
      const { warmer, outcomes } = makeWarmer(open, () => VISIBLE, { timeoutMs: 1000 });
      warmer.setTargets(["n1"], SIZE);
      await jest.advanceTimersByTimeAsync(0);
      await jest.advanceTimersByTimeAsync(1000);
      expect(pending[0].signal.aborted).toBe(true);
      expect(outcomes).toEqual([["n1", "failed"]]);
    } finally {
      jest.useRealTimers();
    }
  });

  it("warmer_should_StartNothing_When_NoSizeIsKnown", async () => {
    const { open, pending } = controlledOpen();
    const { warmer } = makeWarmer(open);
    warmer.setTargets(["n1"], null);
    await flush();
    expect(pending).toHaveLength(0);
  });

  it("warmer_should_AbortInFlight_When_CancelAll", async () => {
    const { open, pending } = controlledOpen();
    const { warmer } = makeWarmer(open);
    warmer.setTargets(["n1"], SIZE);
    await flush();
    warmer.cancelAll();
    await flush();
    expect(pending[0].signal.aborted).toBe(true);
    expect(warmer.counters.cancelled).toBe(1);
  });

  it("warmer_should_ReportSkippedServerAndNotRemember_When_TheServerDeclines", async () => {
    const { open, pending } = controlledOpen();
    const { warmer, outcomes } = makeWarmer(open);
    warmer.setTargets(["n1", "n2"], SIZE);
    await flush();
    pending[0].reject(new PrewarmSkippedError());
    await flush();
    expect(outcomes[0]).toEqual(["n1", "skipped_server"]);
    expect(warmer.counters.warmed).toBe(0);
    pending[1].resolve();
    await flush();
    warmer.setTargets(["n1"], SIZE);
    await flush();
    expect(pending.map((p) => p.id)).toEqual(["n1", "n2", "n1"]);
  });

  it("warmer_should_CountWarmedAndRemember_When_TheServerConfirms", async () => {
    const { open, pending } = controlledOpen();
    const { warmer, outcomes } = makeWarmer(open);
    warmer.setTargets(["n1"], SIZE);
    await flush();
    pending[0].resolve();
    await flush();
    expect(outcomes).toEqual([["n1", "warmed"]]);
    warmer.setTargets(["n1"], SIZE);
    await flush();
    expect(pending).toHaveLength(1);
  });

  it("warmer_should_DoNothing_When_TargetsAreEmpty", async () => {
    const { open, pending } = controlledOpen();
    const { warmer, outcomes } = makeWarmer(open);
    warmer.setTargets([], SIZE);
    await flush();
    expect(pending).toHaveLength(0);
    expect(outcomes).toEqual([]);
  });

  it("warmer_should_IgnoreALateAbortRejection_When_TheWarmAlreadySettled", async () => {
    const { open, pending } = controlledOpen();
    const { warmer, outcomes } = makeWarmer(open);
    warmer.setTargets(["n1"], SIZE);
    await flush();
    pending[0].resolve();
    await flush();
    warmer.cancelAll();
    await flush();
    expect(outcomes).toEqual([["n1", "warmed"]]);
  });
});
