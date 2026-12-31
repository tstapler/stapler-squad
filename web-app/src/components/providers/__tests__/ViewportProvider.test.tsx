import { act, render, screen } from "@testing-library/react";
import { ViewportProvider, useViewport } from "../ViewportProvider";
import { SHORT_LANDSCAPE } from "@/styles/shortTouch";

type Listener = () => void;
const queries = new Map<string, Set<Listener>>();
const listenerCount = () => [...queries.values()].reduce((n, set) => n + set.size, 0);
const fire = (query: string) => act(() => { queries.get(query)?.forEach((l) => l()); });

let renders = 0;
function Probe() {
  const v = useViewport();
  renders += 1;
  const bucket = v.isMobile ? "mobile" : v.isFoldable ? "foldable" : "inner";
  return <div data-testid="bucket">{bucket}</div>;
}

const setWidth = (w: number) => Object.defineProperty(window, "innerWidth", { configurable: true, value: w });
const setDpr = (d: number) => Object.defineProperty(window, "devicePixelRatio", { configurable: true, value: d });
const bucket = () => screen.getByTestId("bucket").textContent;
const mountProbe = () => render(<ViewportProvider><Probe /></ViewportProvider>);

beforeEach(() => {
  queries.clear();
  renders = 0;
  setWidth(1500);
  setDpr(1);
  Object.defineProperty(window, "matchMedia", {
    configurable: true,
    value: (query: string) => ({
      matches: false,
      media: query,
      addEventListener: (_: string, l: Listener) => { (queries.get(query) ?? queries.set(query, new Set()).get(query))?.add(l); },
      removeEventListener: (_: string, l: Listener) => { queries.get(query)?.delete(l); },
    }),
  });
});

describe("ViewportProvider", () => {
  it("re-measures on window resize", () => {
    mountProbe();
    expect(bucket()).toBe("inner");
    setWidth(700);
    act(() => { window.dispatchEvent(new Event("resize")); });
    expect(bucket()).toBe("foldable");
    setWidth(400);
    act(() => { window.dispatchEvent(new Event("resize")); });
    expect(bucket()).toBe("mobile");
  });

  it("re-measures when a width media query flips without a resize event", () => {
    mountProbe();
    setWidth(500);
    fire("(max-width: 599px)");
    expect(bucket()).toBe("mobile");
    setWidth(800);
    fire("(max-width: 899px)");
    expect(bucket()).toBe("foldable");
  });

  it("re-subscribes the resolution query with the new DPR so later DPR changes still fire", () => {
    mountProbe();
    expect(queries.get("(resolution: 1dppx)")?.size).toBe(1);

    setDpr(2);
    setWidth(700);
    fire("(resolution: 1dppx)");
    expect(bucket()).toBe("foldable");
    expect(queries.get("(resolution: 1dppx)")?.size ?? 0).toBe(0);
    expect(queries.get("(resolution: 2dppx)")?.size).toBe(1);

    setDpr(1);
    setWidth(400);
    fire("(resolution: 2dppx)");
    expect(bucket()).toBe("mobile");
    expect(queries.get("(resolution: 1dppx)")?.size).toBe(1);
  });

  it("does not re-render consumers on focus or visibilitychange when nothing changed", () => {
    mountProbe();
    const before = renders;
    act(() => { window.dispatchEvent(new Event("focus")); });
    act(() => { document.dispatchEvent(new Event("visibilitychange")); });
    expect(renders).toBe(before);

    setWidth(500);
    act(() => { window.dispatchEvent(new Event("focus")); });
    expect(bucket()).toBe("mobile");
    expect(renders).toBeGreaterThan(before);
  });

  it("removes every listener on unmount", () => {
    const addSpy = jest.spyOn(window, "addEventListener");
    const removeSpy = jest.spyOn(window, "removeEventListener");
    const { unmount } = mountProbe();
    expect(listenerCount()).toBeGreaterThan(0);
    unmount();
    expect(listenerCount()).toBe(0);
    for (const [type, handler] of addSpy.mock.calls) {
      expect(removeSpy).toHaveBeenCalledWith(type, handler);
    }
    addSpy.mockRestore();
    removeSpy.mockRestore();
  });
});

describe("ViewportProvider on a short touch screen", () => {
  let coarse = true;
  const limit = (query: string, side: string) => Number(query.match(new RegExp(`max-${side}: (\\d+)px`))?.[1] ?? Infinity);
  const setSize = (w: number, h: number) => {
    setWidth(w);
    Object.defineProperty(window, "innerHeight", { configurable: true, value: h });
  };

  function Flags() {
    const v = useViewport();
    return <div data-testid="flags">{`${v.isMobile} ${v.isFoldable} ${v.isInnerScreen} ${v.isLandscape}`}</div>;
  }
  const flags = () => screen.getByTestId("flags").textContent;
  const mountFlags = () => render(<ViewportProvider><Flags /></ViewportProvider>);

  beforeEach(() => {
    coarse = true;
    Object.defineProperty(window, "matchMedia", {
      configurable: true,
      value: (query: string) => ({
        get matches() { return query === SHORT_LANDSCAPE && coarse && window.innerHeight <= limit(query, "height") && window.innerWidth <= limit(query, "width"); },
        media: query,
        addEventListener: (_: string, l: Listener) => { (queries.get(query) ?? queries.set(query, new Set()).get(query))?.add(l); },
        removeEventListener: (_: string, l: Listener) => { queries.get(query)?.delete(l); },
      }),
    });
  });

  it.each([
    ["a phone on its side (coarse 932x430)", true, 932, 430, "false true false true"],
    ["a phone on its side, browser zoomed out (coarse 1055x488)", true, 1055, 488, "false true false true"],
    ["a tablet (coarse 820x1180)", true, 820, 1180, "false true false false"],
    ["a tablet on its side with its keyboard open (coarse 1366x470)", true, 1366, 470, "false false true false"],
    ["a short desktop window (fine 932x430)", false, 932, 430, "false false true false"],
  ])("classifies %s", (_name, isCoarse, width, height, expected) => {
    coarse = isCoarse;
    setSize(width, height);
    mountFlags();
    expect(flags()).toBe(expected);
  });

  it("re-measures when the short-landscape query flips without a resize event", () => {
    setSize(932, 700);
    mountFlags();
    expect(flags()).toBe("false false true false");
    setSize(932, 430);
    fire(SHORT_LANDSCAPE);
    expect(flags()).toBe("false true false true");
  });
});
