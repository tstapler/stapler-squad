import type { Terminal as GhosttyWebTerminal } from "ghostty-web";
import { attachGhosttyTouch, LONG_PRESS_MS } from "../ghosttyTouch";

function setup(uri?: string) {
  const el = document.createElement("div");
  const canvas = document.createElement("canvas");
  canvas.getBoundingClientRect = () => ({ left: 0, top: 0, right: 800, bottom: 480, width: 800, height: 480, x: 0, y: 0, toJSON: () => ({}) });
  el.appendChild(canvas);
  document.body.appendChild(el);
  const term = {
    element: el,
    cols: 80,
    rows: 24,
    hasSelection: () => false,
    clearSelection: jest.fn(),
    getScrollbackLength: () => 0,
    getViewportY: () => 0,
    renderer: { charWidth: 10, charHeight: 20 },
    linkDetector: { getLinkAt: jest.fn().mockResolvedValue(uri ? { text: uri } : undefined) },
  } as unknown as GhosttyWebTerminal;
  const events: string[] = [];
  for (const t of ["mousedown", "mousemove", "dblclick", "wheel"]) canvas.addEventListener(t, () => events.push(t));
  document.addEventListener("mouseup", () => events.push("mouseup"));
  const touch = (type: string, x = 5, y = 5) => {
    const e = new Event(type, { bubbles: true, cancelable: true }) as Event & Record<string, unknown>;
    const pt = { clientX: x, clientY: y };
    e.touches = type === "touchend" || type === "touchcancel" ? [] : [pt];
    e.changedTouches = [pt];
    canvas.dispatchEvent(e);
  };
  return { term, touch, events };
}

describe("attachGhosttyTouch", () => {
  beforeEach(() => jest.useFakeTimers());
  afterEach(() => jest.useRealTimers());

  it("reports the link under a tap", async () => {
    const { term, touch } = setup("https://example.com");
    const onLink = jest.fn();
    attachGhosttyTouch(term, { onLink });
    touch("touchstart");
    touch("touchend");
    await Promise.resolve();
    await Promise.resolve();
    expect(onLink).toHaveBeenCalledWith("https://example.com", 5, 5);
  });

  it("long-press with no movement replays mousedown, mouseup, dblclick (word select)", () => {
    const { term, touch, events } = setup();
    attachGhosttyTouch(term, { onLink: jest.fn() });
    touch("touchstart");
    jest.advanceTimersByTime(LONG_PRESS_MS);
    touch("touchend");
    expect(events).toEqual(["mousedown", "mouseup", "dblclick"]);
  });

  it("long-press then drag replays mousemove and does not word-select", () => {
    const { term, touch, events } = setup();
    attachGhosttyTouch(term, { onLink: jest.fn() });
    touch("touchstart");
    jest.advanceTimersByTime(LONG_PRESS_MS);
    touch("touchmove", 60, 5);
    touch("touchend", 60, 5);
    expect(events).toEqual(["mousedown", "mousemove", "mouseup"]);
  });

  it("a drag scrolls via wheel events with finger-down as negative delta", () => {
    const { term, touch, events } = setup();
    attachGhosttyTouch(term, { onLink: jest.fn() });
    const deltas: number[] = [];
    term.element?.querySelector("canvas")?.addEventListener("wheel", (e) => deltas.push((e as WheelEvent).deltaY));
    touch("touchstart", 5, 100);
    touch("touchmove", 5, 130);
    touch("touchmove", 5, 150);
    touch("touchend", 5, 150);
    expect(deltas).toEqual([-30, -20]);
    expect(events.filter((e) => e === "wheel")).toHaveLength(2);
  });

  it("a drag before the long-press fires is not a tap or a selection", async () => {
    const { term, touch, events } = setup("https://example.com");
    const onLink = jest.fn();
    attachGhosttyTouch(term, { onLink });
    touch("touchstart");
    touch("touchmove", 5, 80);
    jest.advanceTimersByTime(LONG_PRESS_MS);
    touch("touchend", 5, 80);
    await Promise.resolve();
    expect(events.filter((e) => e !== "wheel")).toEqual([]);
    expect(onLink).not.toHaveBeenCalled();
  });

  it("ignores a link lookup that resolves after the next touch began", async () => {
    const { term, touch } = setup();
    let resolve!: (v: string | undefined) => void;
    const links = { linkAt: jest.fn(() => new Promise<string | undefined>((r) => (resolve = r))) };
    const onLink = jest.fn();
    attachGhosttyTouch(term, { onLink, links });
    touch("touchstart");
    touch("touchend");
    touch("touchstart");
    resolve("https://stale.example");
    await Promise.resolve();
    await Promise.resolve();
    expect(onLink).not.toHaveBeenCalled();
  });

  it("ignores a link lookup that resolves after dispose", async () => {
    const { term, touch } = setup();
    let resolve!: (v: string | undefined) => void;
    const links = { linkAt: jest.fn(() => new Promise<string | undefined>((r) => (resolve = r))) };
    const onLink = jest.fn();
    const dispose = attachGhosttyTouch(term, { onLink, links });
    touch("touchstart");
    touch("touchend");
    dispose();
    resolve("https://late.example");
    await Promise.resolve();
    await Promise.resolve();
    expect(onLink).not.toHaveBeenCalled();
  });

  it("does not look up a link when the finger moved past the slop or the touch was cancelled", () => {
    const { term, touch } = setup();
    const links = { linkAt: jest.fn().mockResolvedValue("https://example.com") };
    attachGhosttyTouch(term, { onLink: jest.fn(), links });
    touch("touchstart", 5, 5);
    touch("touchmove", 5, 40);
    touch("touchend", 5, 40);
    touch("touchstart");
    touch("touchcancel");
    expect(links.linkAt).not.toHaveBeenCalled();
  });

  it("clears an existing selection on tap instead of opening a link", () => {
    const { term, touch } = setup("https://example.com");
    (term as unknown as { hasSelection: () => boolean }).hasSelection = () => true;
    const links = { linkAt: jest.fn().mockResolvedValue(undefined) };
    attachGhosttyTouch(term, { onLink: jest.fn(), links });
    touch("touchstart");
    touch("touchend");
    expect(term.clearSelection).toHaveBeenCalled();
  });

  it("replays a mouseup when a second finger interrupts a drag selection", () => {
    const { term, touch, events } = setup();
    attachGhosttyTouch(term, { onLink: jest.fn() });
    touch("touchstart");
    jest.advanceTimersByTime(LONG_PRESS_MS);
    touch("touchmove", 60, 5);
    const second = new Event("touchstart", { bubbles: true, cancelable: true }) as Event & Record<string, unknown>;
    second.touches = [{ clientX: 1, clientY: 1 }, { clientX: 60, clientY: 5 }];
    second.changedTouches = [{ clientX: 1, clientY: 1 }];
    term.element?.querySelector("canvas")?.dispatchEvent(second);
    expect(events).toEqual(["mousedown", "mousemove", "mouseup"]);
  });

  it("replays a mouseup when disposed mid-selection", () => {
    const { term, touch, events } = setup();
    const dispose = attachGhosttyTouch(term, { onLink: jest.fn() });
    touch("touchstart");
    jest.advanceTimersByTime(LONG_PRESS_MS);
    dispose();
    expect(events).toEqual(["mousedown", "mouseup"]);
  });

  it("aborts the gesture when the page is hidden, before the long-press fires", () => {
    const { term, touch, events } = setup();
    attachGhosttyTouch(term, { onLink: jest.fn() });
    touch("touchstart");
    Object.defineProperty(document, "hidden", { configurable: true, get: () => true });
    document.dispatchEvent(new Event("visibilitychange"));
    Object.defineProperty(document, "hidden", { configurable: true, get: () => false });
    jest.advanceTimersByTime(LONG_PRESS_MS * 2);
    expect(events).toEqual([]);
  });

  it("replays a mouseup on window blur during a drag selection", () => {
    const { term, touch, events } = setup();
    attachGhosttyTouch(term, { onLink: jest.fn() });
    touch("touchstart");
    jest.advanceTimersByTime(LONG_PRESS_MS);
    window.dispatchEvent(new Event("blur"));
    expect(events).toEqual(["mousedown", "mouseup"]);
  });

  it("announces each new gesture so the caller can dismiss a link menu", () => {
    const { term, touch } = setup();
    const onGestureStart = jest.fn();
    attachGhosttyTouch(term, { onLink: jest.fn(), onGestureStart });
    touch("touchstart");
    touch("touchend");
    touch("touchstart");
    expect(onGestureStart).toHaveBeenCalledTimes(2);
  });

  it("tolerates a touchmove that carries no touches", () => {
    const { term, touch } = setup();
    attachGhosttyTouch(term, { onLink: jest.fn() });
    touch("touchstart");
    const bare = new Event("touchmove", { bubbles: true, cancelable: true }) as Event & Record<string, unknown>;
    bare.touches = [];
    bare.changedTouches = [];
    expect(() => term.element?.querySelector("canvas")?.dispatchEvent(bare)).not.toThrow();
  });
});

describe("attachGhosttyTouch selection loupe callbacks", () => {
  beforeEach(() => jest.useFakeTimers());
  afterEach(() => jest.useRealTimers());

  it("reports the long-press point, each drag move, and one end on release", () => {
    const { term, touch } = setup();
    const onSelectionMove = jest.fn();
    const onSelectionEnd = jest.fn();
    attachGhosttyTouch(term, { onLink: jest.fn(), onSelectionMove, onSelectionEnd });
    touch("touchstart", 5, 5);
    expect(onSelectionMove).not.toHaveBeenCalled();
    jest.advanceTimersByTime(LONG_PRESS_MS);
    expect(onSelectionMove).toHaveBeenLastCalledWith(5, 5);
    touch("touchmove", 60, 5);
    expect(onSelectionMove).toHaveBeenLastCalledWith(60, 5);
    expect(onSelectionEnd).not.toHaveBeenCalled();
    touch("touchend", 60, 5);
    expect(onSelectionEnd).toHaveBeenCalledTimes(1);
  });

  it("never shows the loupe for a scroll drag or a tap", () => {
    const { term, touch } = setup();
    const onSelectionMove = jest.fn();
    const onSelectionEnd = jest.fn();
    attachGhosttyTouch(term, { onLink: jest.fn(), onSelectionMove, onSelectionEnd });
    touch("touchstart", 5, 100);
    touch("touchmove", 5, 150);
    touch("touchend", 5, 150);
    touch("touchstart");
    touch("touchend");
    expect(onSelectionMove).not.toHaveBeenCalled();
    expect(onSelectionEnd).not.toHaveBeenCalled();
  });

  it.each([
    ["touchcancel", (touch: (t: string) => void) => touch("touchcancel")],
    ["a new touch", (touch: (t: string) => void) => touch("touchstart")],
  ])("ends the loupe on %s", (_name, act) => {
    const { term, touch } = setup();
    const onSelectionEnd = jest.fn();
    attachGhosttyTouch(term, { onLink: jest.fn(), onSelectionMove: jest.fn(), onSelectionEnd });
    touch("touchstart");
    jest.advanceTimersByTime(LONG_PRESS_MS);
    act(touch);
    expect(onSelectionEnd).toHaveBeenCalled();
  });

  it("ends the loupe when disposed or the tab is hidden mid-selection", () => {
    const { term, touch } = setup();
    const onSelectionEnd = jest.fn();
    const dispose = attachGhosttyTouch(term, { onLink: jest.fn(), onSelectionMove: jest.fn(), onSelectionEnd });
    touch("touchstart");
    jest.advanceTimersByTime(LONG_PRESS_MS);
    dispose();
    expect(onSelectionEnd).toHaveBeenCalledTimes(1);

    const second = setup();
    const end2 = jest.fn();
    attachGhosttyTouch(second.term, { onLink: jest.fn(), onSelectionMove: jest.fn(), onSelectionEnd: end2 });
    second.touch("touchstart");
    jest.advanceTimersByTime(LONG_PRESS_MS);
    Object.defineProperty(document, "hidden", { configurable: true, get: () => true });
    document.dispatchEvent(new Event("visibilitychange"));
    Object.defineProperty(document, "hidden", { configurable: true, get: () => false });
    expect(end2).toHaveBeenCalledTimes(1);
  });
});
