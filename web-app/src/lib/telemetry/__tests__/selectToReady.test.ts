import type { AnalyticsEvent } from "@/lib/analytics/types";
import { createSelectToReadyRecorder, marksForPane, NOOP_MARKS, SELECT_READY_STAGES } from "../selectToReady";
import { ECHO_TIMEOUT_MS } from "../terminalLatency";

function setup(opts: { debugContext?: () => Record<string, string>; isVisible?: () => boolean } = {}) {
  let t = 1000;
  const events: AnalyticsEvent[] = [];
  const logs: string[] = [];
  const frames: Array<() => void> = [];
  const rec = createSelectToReadyRecorder({
    now: () => t,
    raf: (cb) => frames.push(cb),
    isVisible: opts.isVisible ?? (() => true),
    listener: () => "local",
    log: (l) => logs.push(l),
    debugContext: opts.debugContext,
  });
  rec.setSink((e) => events.push(e));
  const advance = (ms: number) => (t += ms);
  const paint = () => {
    for (let i = 0; i < 2; i++) frames.splice(0).forEach((cb) => cb());
  };
  const stages = () => events.map((e) => `${e.labels?.stage}:${e.durationMs}`);
  return { rec, events, logs, advance, paint, stages };
}

describe("select-to-ready recorder", () => {
  it("recorder_should_EmitTotalAndFourStageSplit_When_ColdSelectionCompletes", () => {
    const { rec, advance, paint, stages, logs } = setup();
    rec.begin("sess-42", "click");
    advance(120);
    const marks = rec.mount("sess-42", "cold");
    advance(60);
    marks.connected();
    advance(95);
    marks.firstData();
    advance(20);
    paint();
    expect(stages()).toEqual([
      "select_ready_cold:295",
      "select_to_mount:120",
      "mount_to_connect:60",
      "connect_to_first_data:95",
      "first_data_to_paint:20",
    ]);
    expect(logs).toEqual(["[select_to_ready] origin=click class=cold total=295ms"]);
  });

  it("recorder_should_DropSample_When_SelectionSupersededBeforePaint", () => {
    const { rec, advance, paint, stages } = setup();
    rec.begin("a", "click");
    const marksA = rec.mount("a", "cold");
    marksA.connected();
    rec.begin("b", "step");
    advance(50);
    marksA.firstData();
    paint();
    expect(stages()).toEqual([]);
  });

  it("recorder_should_EmitOnce_When_CompleteCalledTwice", () => {
    const { rec, advance, paint, stages } = setup();
    rec.begin("a", "click");
    const marks = rec.mount("a", "cold");
    marks.connected();
    marks.connected();
    advance(10);
    marks.firstData();
    marks.firstData();
    paint();
    paint();
    expect(stages().filter((s) => s.startsWith("select_ready_cold"))).toHaveLength(1);
  });

  it("warmClass_should_BeSnapshotThenLive_When_SessionRevisitedInPool", () => {
    const { rec, advance, paint, stages } = setup();
    rec.begin("a", "step");
    const marks = rec.mount("a", "snapshot_then_live");
    advance(40);
    marks.firstData();
    advance(10);
    paint();
    expect(stages()).toEqual(["select_ready_snapshot:50"]);
  });

  it("recorder_should_IgnoreRepeatBeginAndEmitNothing_When_NoTerminalMounts", () => {
    const { rec, paint, stages } = setup();
    rec.begin("a", "click");
    rec.begin("a", "deep_link");
    expect(rec.mount("other", "cold").firstData()).toBeUndefined();
    paint();
    expect(stages()).toEqual([]);
  });

  it("recorder_should_EmitNothing_When_TabHiddenAtFlush", () => {
    let visible = true;
    const { rec, advance, paint, stages } = setup({ isVisible: () => visible });
    rec.begin("a", "click");
    const marks = rec.mount("a", "cold");
    marks.connected();
    advance(10);
    marks.firstData();
    visible = false;
    paint();
    expect(stages()).toEqual([]);
  });

  it("recorder_should_KeepFirstStampAndOrigin_When_RepeatBeginBeforeMount", () => {
    const { rec, advance, paint, stages, logs } = setup();
    rec.begin("a", "click");
    advance(50);
    rec.begin("a", "deep_link");
    advance(50);
    const marks = rec.mount("a", "snapshot_then_live");
    marks.firstData();
    advance(10);
    paint();
    expect(stages()).toEqual(["select_ready_snapshot:110"]);
    expect(logs[0]).toContain("origin=click");
  });

  it("recorder_should_RestartSample_When_SessionReselectedAfterTerminalClaimedIt", () => {
    const { rec, advance, paint, stages } = setup();
    rec.begin("a", "click");
    const stale = rec.mount("a", "cold");
    stale.connected();
    advance(500);
    rec.begin("a", "click");
    advance(20);
    rec.mount("a", "snapshot_then_live").firstData();
    advance(5);
    paint();
    expect(stages()).toEqual(["select_ready_snapshot:25"]);
  });

  it("recorder_should_RestartSample_When_PendingSelectionExpiredBeforeMount", () => {
    const { rec, advance, paint, stages } = setup();
    rec.begin("a", "click");
    advance(ECHO_TIMEOUT_MS + 1);
    rec.begin("a", "click");
    advance(20);
    rec.mount("a", "snapshot_then_live").firstData();
    advance(5);
    paint();
    expect(stages()).toEqual(["select_ready_snapshot:25"]);
  });

  it("recorder_should_DropSample_When_FramesRunAfterEchoTimeout", () => {
    const { rec, advance, paint, stages } = setup();
    rec.begin("a", "click");
    const marks = rec.mount("a", "cold");
    marks.connected();
    marks.firstData();
    advance(ECHO_TIMEOUT_MS + 1);
    paint();
    expect(stages()).toEqual([]);
  });

  it("beacon_should_CarryOnlySevenStageNames_When_FiftySelectionsAcrossThirtySessions", () => {
    const { rec, events, advance, paint } = setup();
    for (let i = 0; i < 50; i++) {
      const id = `sess-${i % 30}`;
      rec.begin(id, i % 2 ? "step" : "click");
      advance(5);
      const marks = rec.mount(id, i % 3 === 0 ? "snapshot_then_live" : "cold");
      advance(5);
      marks.connected();
      advance(5);
      marks.firstData();
      advance(5);
      paint();
    }
    expect(events.length).toBeGreaterThan(50);
    for (const e of events) {
      expect(SELECT_READY_STAGES).toContain(e.labels?.stage);
      expect(Object.keys(e.labels ?? {}).sort()).toEqual(["listener", "stage"]);
      expect(JSON.stringify(e)).not.toMatch(/sess-/);
      expect(e.sessionId).toBeUndefined();
    }
  });

  it("beacon_should_KeepOriginRendererWsPoolInConsoleOnly_When_Flushed", () => {
    const { rec, events, logs, paint, advance } = setup({ debugContext: () => ({ renderer: "ghostty", ws_pool: "on", viewport: "mobile" }) });
    rec.begin("a", "auto_advance");
    const marks = rec.mount("a", "cold");
    advance(10);
    marks.firstData();
    paint();
    expect(logs[0]).toContain("origin=auto_advance");
    expect(logs[0]).toContain("renderer=ghostty ws_pool=on viewport=mobile");
    const wire = JSON.stringify(events);
    for (const word of ["auto_advance", "ghostty", "ws_pool", "viewport", "origin"]) expect(wire).not.toContain(word);
  });
  it("onReady_should_NotifyTheSessionId_When_FirstPaintCompletes_AndStopAfterUnsubscribe", () => {
    const { rec, paint, advance } = setup();
    const ready: string[] = [];
    const off = rec.onReady((id) => ready.push(id));
    rec.begin("a", "click");
    rec.mount("a", "cold").firstData();
    expect(ready).toEqual([]); // not before the paint
    advance(5);
    paint();
    expect(ready).toEqual(["a"]);
    off();
    rec.begin("b", "click");
    rec.mount("b", "cold").firstData();
    paint();
    expect(ready).toEqual(["a"]);
  });

  it("onReady_should_NotFire_When_SelectionSupersededBeforePaint", () => {
    const { rec, paint } = setup();
    const ready: string[] = [];
    rec.onReady((id) => ready.push(id));
    rec.begin("a", "click");
    rec.mount("a", "cold").firstData();
    rec.begin("b", "click");
    paint();
    expect(ready).toEqual([]);
  });

  it("recorder_should_ReturnSameHandle_When_MountedTwiceForTheSameSelection", () => {
    const { rec } = setup();
    rec.begin("a", "click");
    const first = rec.mount("a", "cold");
    expect(rec.mount("a", "cold")).toBe(first);
  });

  it("marksForPane_should_NotClaimSelection_When_PaneIsShell", () => {
    const { rec, paint, stages } = setup();
    rec.begin("a", "click");
    expect(marksForPane(rec, { sessionId: "a", shellId: "sh1" }, "cold")).toBe(NOOP_MARKS);
    const main = marksForPane(rec, { sessionId: "a" }, "cold");
    expect(main).not.toBe(NOOP_MARKS);
    main.firstData();
    paint();
    expect(stages().length).toBeGreaterThan(0);
  });
});
