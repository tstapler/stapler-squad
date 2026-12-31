import { zoomedTouchTargetPx } from "../touchTarget";

function fakeWindow(inner: [number, number], screen: [number, number], coarse = true, orientation?: string): Window {
  return {
    innerWidth: inner[0],
    innerHeight: inner[1],
    screen: { width: screen[0], height: screen[1], orientation: orientation ? { type: orientation } : undefined },
    matchMedia: () => ({ matches: coarse }),
  } as unknown as Window;
}

describe("zoomedTouchTargetPx", () => {
  it.each<[string, Window, number | null]>([
    ["the owner phone, zoomed out to ~67%", fakeWindow([662, 1119], [444, 961]), 66],
    ["a phone at 100%", fakeWindow([390, 844], [390, 844]), null],
    ["iOS landscape, where screen.width stays portrait", fakeWindow([844, 390], [390, 844]), null],
    ["a keyboard that resizes the layout viewport to wider than tall", fakeWindow([662, 500], [444, 961], true, "portrait-primary"), 66],
    ["a mouse pointer", fakeWindow([1280, 800], [800, 600], false), null],
  ])("%s", (_name, win, expected) => {
    expect(zoomedTouchTargetPx(win)).toBe(expected);
  });
});
