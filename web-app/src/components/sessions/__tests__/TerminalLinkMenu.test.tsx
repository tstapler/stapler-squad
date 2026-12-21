import { act, fireEvent, render, screen } from "@testing-library/react";
import { clampToViewport, TerminalLinkMenu } from "../TerminalLinkMenu";

jest.mock("../TerminalContextMenu.css", () => ({ menu: "menu", menuItem: "menuItem" }));

describe("clampToViewport", () => {
  const vv = { offsetLeft: 0, offsetTop: 0, width: 400, height: 300 };

  it("should_KeepPoint_When_MenuFitsInsideViewport", () => {
    expect(clampToViewport(50, 60, 140, 80, vv)).toEqual({ left: 50, top: 60 });
  });

  it("should_PullMenuAboveKeyboard_When_VisualViewportIsShorterThanLayoutViewport", () => {
    expect(clampToViewport(50, 290, 140, 80, vv)).toEqual({ left: 50, top: 212 });
  });

  it("should_PullMenuInsideRightEdge_When_PointIsNearIt", () => {
    expect(clampToViewport(390, 20, 140, 80, vv).left).toBe(252);
  });
});

describe("TerminalLinkMenu dismissal", () => {
  let onDismiss: jest.Mock;
  let now: number;
  beforeEach(() => {
    onDismiss = jest.fn();
    now = 1_000_000;
    jest.spyOn(Date, "now").mockImplementation(() => now);
    jest.spyOn(console, "debug").mockImplementation(() => {});
    Object.defineProperty(window, "scrollY", { configurable: true, writable: true, value: 0 });
  });
  afterEach(() => jest.restoreAllMocks());

  const mount = () => render(<TerminalLinkMenu x={10} y={10} uri="https://example.com/a" onOpen={jest.fn()} onCopy={jest.fn()} onDismiss={onDismiss} />);
  const scrollTo = (y: number) => act(() => { (window as { scrollY: number }).scrollY = y; window.dispatchEvent(new Event("scroll")); });

  it("should_Dismiss_When_UserScrollsFarAfterViewportSettled", () => {
    mount();
    now += 2000;
    scrollTo(300);
    expect(onDismiss).toHaveBeenCalledTimes(1);
  });

  it("should_Survive_When_PageScrollsRightAfterAViewportResize", () => {
    const vv = new EventTarget();
    Object.defineProperty(window, "visualViewport", { configurable: true, value: Object.assign(vv, { offsetLeft: 0, offsetTop: 0, width: 400, height: 300 }) });
    mount();
    now += 2000;
    act(() => { vv.dispatchEvent(new Event("resize")); });
    now += 100;
    scrollTo(300);
    expect(onDismiss).not.toHaveBeenCalled();
    Object.defineProperty(window, "visualViewport", { configurable: true, value: undefined });
  });

  it("should_Survive_When_ScrollIsASmallNudge", () => {
    mount();
    now += 2000;
    scrollTo(10);
    expect(onDismiss).not.toHaveBeenCalled();
  });

  it("should_Dismiss_When_MouseDownLandsOutsideTheMenu", () => {
    mount();
    fireEvent.mouseDown(document.body);
    expect(onDismiss).toHaveBeenCalledTimes(1);
    expect(screen.getByTestId("terminal-link-menu")).toBeTruthy();
  });
});
