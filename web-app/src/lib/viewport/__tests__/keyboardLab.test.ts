import { detectZoom, installKeyboardLab, withInteractiveWidget } from "../keyboardLab";

describe("keyboardLab", () => {
  it("computes page zoom as screen.width / innerWidth", () => {
    expect(detectZoom({ innerWidth: 662, screen: { width: 444 } as Screen })).toBe(0.67);
    expect(detectZoom({ innerWidth: 0, screen: { width: 444 } as Screen })).toBe(0);
  });

  it("replaces interactive-widget and keeps the other viewport tokens", () => {
    expect(withInteractiveWidget("width=device-width, interactive-widget=resizes-visual", "overlays-content")).toBe("width=device-width, interactive-widget=overlays-content");
    expect(withInteractiveWidget("width=device-width", "resizes-content")).toBe("width=device-width, interactive-widget=resizes-content");
  });

  describe("installed", () => {
    const vv = { height: 700, offsetTop: 0, pageTop: 0, scale: 1, addEventListener: jest.fn(), removeEventListener: jest.fn() };
    beforeEach(() => {
      Object.defineProperty(window, "visualViewport", { configurable: true, value: vv });
      document.head.innerHTML = '<meta name="viewport" content="width=device-width, initial-scale=1">';
      jest.spyOn(console, "warn").mockImplementation(() => {});
    });
    afterEach(() => jest.restoreAllMocks());

    it("switches the viewport meta on tap, ships a line per mode, and cleans up", () => {
      const off = installKeyboardLab();
      const btn = document.querySelector<HTMLButtonElement>('[data-testid="kbdebug-lab-meta-resizes-content"]');
      btn?.click();
      expect(document.querySelector('meta[name="viewport"]')?.getAttribute("content")).toContain("interactive-widget=resizes-content");
      expect((console.warn as jest.Mock).mock.calls.some((c) => String(c[0]).includes("[kbdebug-lab]") && String(c[0]).includes("mode=meta:resizes-content/vk:default"))).toBe(true);
      document.querySelector<HTMLButtonElement>('[data-testid="kbdebug-lab-log-now"]')?.click();
      const lines = (console.warn as jest.Mock).mock.calls.map((c) => String(c[0]));
      expect(lines[lines.length - 1]).toContain("mode=meta:resizes-content/vk:default");
      off();
      expect(document.querySelector('[data-testid="kbdebug-lab"]')).toBeNull();
      expect(document.querySelector('[data-testid="kbdebug-line-vk-top"]')).toBeNull();
    });
  });
});
