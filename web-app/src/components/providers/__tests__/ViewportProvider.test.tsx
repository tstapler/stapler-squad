import { act, render, screen } from "@testing-library/react";
import { ViewportProvider, useViewport } from "../ViewportProvider";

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
