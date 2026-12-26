import type { AnalyticsEvent } from "@/lib/analytics/types";
import {
  type TermLatencyStage,
  createTerminalLatencyProbe,
  ECHO_MIN_GAP_MS,
  ECHO_TIMEOUT_MS,
  MAX_TERM_EVENTS_PER_MINUTE,
} from "../terminalLatency";

function setup() {
  let t = 1000;
  let visible = true;
  const events: AnalyticsEvent[] = [];
  const frames: Array<() => void> = [];
  const probe = createTerminalLatencyProbe({
    track: (e) => events.push(e),
    now: () => t,
    raf: (cb) => frames.push(cb),
    listener: () => "local",
    isVisible: () => visible,
  });
  const runFrame = () => frames.splice(0).forEach((cb) => cb());
  const stages = () => events.map((e) => `${e.labels?.stage}:${e.durationMs}`);
  return {
    probe,
    events,
    advance: (ms: number) => (t += ms),
    runFrame,
    stages,
    setVisible: (v: boolean) => (visible = v),
  };
}

describe("terminal latency probe", () => {
  it("reports echo arrival at the output and echo paint two frames later", () => {
    const { probe, advance, runFrame, stages } = setup();
    probe.noteInput();
    advance(30);
    probe.noteOutput();
    expect(stages()).toContain("ttfp_first_data:30");
    expect(stages()).toContain("echo_arrive:30");
    advance(16);
    runFrame(); // first frame
    advance(16);
    runFrame(); // second frame: after the paint
    expect(stages()).toContain("echo_paint:62");
  });

  it("splits arrive-to-paint out as echo_render", () => {
    const { probe, advance, runFrame, stages } = setup();
    probe.noteInput();
    advance(30);
    probe.noteOutput();
    advance(16);
    runFrame();
    advance(16);
    runFrame();
    expect(stages()).toContain("echo_render:32");
  });

  it("reports the send queue wait and socket backlog for the sampled keystroke only", () => {
    const { probe, advance, stages } = setup();
    probe.noteInputSent({ queuedMs: 4, bufferedBytes: 3000 }); // nothing sampled yet: ignored
    probe.noteInput();
    advance(1);
    probe.noteInputSent({ queuedMs: 12, bufferedBytes: 3072 });
    probe.noteInputSent({ queuedMs: 99, bufferedBytes: 0 }); // a later frame of the same keystroke
    expect(stages().filter((s) => s.startsWith("input_queue"))).toEqual(["input_queue:12"]);
    expect(stages().filter((s) => s.startsWith("ws_buffered_kib"))).toEqual(["ws_buffered_kib:3"]);
  });

  it("samples one keystroke per gap and ignores a held key", () => {
    const { probe, advance, runFrame, events } = setup();
    probe.noteOutput();
    runFrame();
    runFrame();
    events.length = 0;
    probe.noteInput();
    advance(10);
    probe.noteInput(); // inside the pending probe: not a new sample
    advance(10);
    probe.noteOutput();
    runFrame();
    runFrame();
    expect(events.filter((e) => e.labels?.stage === "echo_arrive")).toHaveLength(1);
    expect(events.find((e) => e.labels?.stage === "echo_arrive")?.durationMs).toBe(20);

    probe.noteInput(); // right after: under the min gap
    advance(ECHO_MIN_GAP_MS - 1);
    probe.noteOutput();
    expect(events.filter((e) => e.labels?.stage === "echo_arrive")).toHaveLength(1);
  });

  it("drops a reply that arrives after the echo timeout", () => {
    const { probe, advance, events } = setup();
    probe.noteOutput();
    events.length = 0;
    probe.noteInput();
    advance(ECHO_TIMEOUT_MS + 1);
    probe.noteOutput();
    expect(events).toHaveLength(0);
  });

  it("reports connect and first paint once per mount", () => {
    const { probe, advance, runFrame, stages } = setup();
    advance(120);
    probe.noteConnected();
    probe.noteConnected();
    advance(80);
    probe.noteOutput();
    probe.noteOutput();
    runFrame();
    advance(16);
    runFrame();
    expect(stages().filter((s) => s.startsWith("ttfp_connect"))).toEqual(["ttfp_connect:120"]);
    expect(stages().filter((s) => s.startsWith("ttfp_first_data"))).toEqual(["ttfp_first_data:200"]);
    expect(stages().filter((s) => s.startsWith("ttfp_first_paint"))).toEqual(["ttfp_first_paint:216"]);
  });

  it("never sends keystroke content or ids and caps events per minute", () => {
    const { probe, advance, events } = setup();
    // 3 events per sampled keystroke over under a minute: well past the cap.
    for (let i = 0; i < 200; i++) {
      advance(ECHO_MIN_GAP_MS);
      probe.noteInput();
      probe.noteInputSent({ queuedMs: 1, bufferedBytes: 0 });
      advance(5);
      probe.noteOutput();
    }
    expect(events.length).toBeLessThanOrEqual(MAX_TERM_EVENTS_PER_MINUTE);
    for (const e of events) {
      expect(Object.keys(e.labels ?? {}).sort()).toEqual(["listener", "stage"]);
      expect(e.sessionId).toBeUndefined();
    }
  });

  it("drops paint samples when rAF was paused past the timeout (hidden tab)", () => {
    const { probe, advance, runFrame, stages } = setup();
    probe.noteInput();
    advance(10);
    probe.noteOutput();
    advance(ECHO_TIMEOUT_MS + 1); // tab hidden: frames did not run
    runFrame();
    runFrame();
    expect(stages().some((s) => s.startsWith("echo_paint"))).toBe(false);
    expect(stages().some((s) => s.startsWith("ttfp_first_paint"))).toBe(false);
    expect(stages()).toContain("echo_arrive:10");
  });

  it("drops samples while the document is hidden", () => {
    const { probe, advance, runFrame, stages, setVisible } = setup();
    setVisible(false);
    advance(50);
    probe.noteConnected();
    probe.noteInput();
    advance(10);
    probe.noteOutput();
    runFrame();
    runFrame();
    expect(stages()).toEqual([]);
  });

  it("still reports first paint from mount when data arrives late but paints fast", () => {
    const { probe, advance, runFrame, stages } = setup();
    advance(5000);
    probe.noteOutput();
    advance(16);
    runFrame();
    runFrame();
    expect(stages()).toContain("ttfp_first_paint:5016");
  });
});

describe("select-to-ready stage union", () => {
  it("accepts the seven select-to-ready stage names", () => {
    const stages: TermLatencyStage[] = [
      "select_ready_cold", "select_ready_snapshot", "select_ready_warm", "select_to_mount",
      "mount_to_connect", "connect_to_first_data", "first_data_to_paint",
    ];
    expect(new Set(stages).size).toBe(7);
  });
});
