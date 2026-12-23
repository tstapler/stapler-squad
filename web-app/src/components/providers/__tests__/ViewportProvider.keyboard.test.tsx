import React from "react";
import { act, render } from "@testing-library/react";
import { ViewportProvider } from "../ViewportProvider";

type Listener = () => void;

function stubVisualViewport(height: number, offsetTop: number, scale = 1) {
  const listeners = new Set<Listener>();
  const vv = {
    height, offsetTop, scale,
    addEventListener: (_: string, l: Listener) => listeners.add(l),
    removeEventListener: (_: string, l: Listener) => listeners.delete(l),
  };
  Object.defineProperty(window, "visualViewport", { configurable: true, value: vv });
  return { vv, fire: () => listeners.forEach((l) => l()) };
}

const flushFrame = () => act(async () => { await new Promise((r) => requestAnimationFrame(() => r(null))); });

describe("ViewportProvider soft keyboard publication", () => {
  afterEach(() => {
    const root = document.documentElement;
    root.style.removeProperty("--nav-clearance");
    root.style.removeProperty("--safe-area-bottom");
    root.style.removeProperty("--viewport-offset-top");
    root.style.removeProperty("--vv-top");
    root.style.removeProperty("--vv-height");
    delete root.dataset.vkb;
  });

  it("publishes the visual viewport offset, zero nav clearance and data-vkb while the keyboard is open", async () => {
    Object.defineProperty(window, "innerHeight", { configurable: true, value: 844 });
    stubVisualViewport(420, 12);
    render(<ViewportProvider />);
    await flushFrame();
    const root = document.documentElement;
    expect(root.style.getPropertyValue("--viewport-offset-top")).toBe("12px");
    expect(root.style.getPropertyValue("--nav-clearance")).toBe("0px");
    expect(root.dataset.vkb).toBe("1");
  });

  it("zeroes the bottom safe-area inset while the keyboard is open and releases it when it closes", async () => {
    Object.defineProperty(window, "innerHeight", { configurable: true, value: 844 });
    const { vv, fire } = stubVisualViewport(420, 0);
    render(<ViewportProvider />);
    await flushFrame();
    const root = document.documentElement;
    expect(root.style.getPropertyValue("--safe-area-bottom")).toBe("0px");
    vv.height = 844;
    fire();
    await flushFrame();
    expect(root.style.getPropertyValue("--safe-area-bottom")).toBe("");
  });

  it("clears nav clearance and data-vkb when the keyboard closes", async () => {
    Object.defineProperty(window, "innerHeight", { configurable: true, value: 844 });
    const { vv, fire } = stubVisualViewport(420, 0);
    render(<ViewportProvider />);
    await flushFrame();
    vv.height = 844;
    fire();
    await flushFrame();
    const root = document.documentElement;
    expect(root.style.getPropertyValue("--nav-clearance")).toBe("");
    expect(root.dataset.vkb).toBeUndefined();
  });

  it("does not read a pinch zoom (smaller visual viewport, scale above 1) as an open keyboard", async () => {
    Object.defineProperty(window, "innerHeight", { configurable: true, value: 844 });
    stubVisualViewport(420, 0, 2);
    render(<ViewportProvider />);
    await flushFrame();
    const root = document.documentElement;
    expect(root.dataset.vkb).toBeUndefined();
    expect(root.style.getPropertyValue("--nav-clearance")).toBe("");
    expect(root.style.getPropertyValue("--keyboard-height")).toBe("0px");
  });

  it("removes data-vkb and the nav clearance on unmount", async () => {
    Object.defineProperty(window, "innerHeight", { configurable: true, value: 844 });
    stubVisualViewport(420, 0);
    const view = render(<ViewportProvider />);
    await flushFrame();
    view.unmount();
    expect(document.documentElement.dataset.vkb).toBeUndefined();
    expect(document.documentElement.style.getPropertyValue("--nav-clearance")).toBe("");
  });

  it("publishes the overlay frame (--vv-top, --vv-height) from the visible area while the keyboard is open", async () => {
    Object.defineProperty(window, "innerHeight", { configurable: true, value: 844 });
    stubVisualViewport(420, 12);
    render(<ViewportProvider />);
    await flushFrame();
    const root = document.documentElement;
    expect(root.style.getPropertyValue("--vv-top")).toBe("12px");
    expect(root.style.getPropertyValue("--vv-height")).toBe("420px");
  });

  it("keeps the overlay frame at the full layout viewport while pinch-zoomed", async () => {
    Object.defineProperty(window, "innerHeight", { configurable: true, value: 844 });
    stubVisualViewport(420, 90, 2);
    render(<ViewportProvider />);
    await flushFrame();
    const root = document.documentElement;
    expect(root.style.getPropertyValue("--vv-top")).toBe("0px");
    expect(root.style.getPropertyValue("--vv-height")).toBe("844px");
  });

  it("removes the overlay frame on unmount", async () => {
    Object.defineProperty(window, "innerHeight", { configurable: true, value: 844 });
    stubVisualViewport(420, 12);
    const view = render(<ViewportProvider />);
    await flushFrame();
    view.unmount();
    expect(document.documentElement.style.getPropertyValue("--vv-top")).toBe("");
    expect(document.documentElement.style.getPropertyValue("--vv-height")).toBe("");
  });
});
