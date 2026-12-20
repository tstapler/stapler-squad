import { formatKeyboardGeometry, installKeyboardDebug, kbdebugRequested, readKeyboardGeometry } from "../keyboardDebug";

describe("keyboardDebug", () => {
  it("is requested only by ?kbdebug=1", () => {
    expect(kbdebugRequested("?kbdebug=1")).toBe(true);
    expect(kbdebugRequested("?kbdebug=0")).toBe(false);
    expect(kbdebugRequested("")).toBe(false);
  });

  it("reads the visual viewport and our css variables", () => {
    Object.defineProperty(window, "visualViewport", { configurable: true, value: { height: 706, offsetTop: 0, pageTop: 0, scale: 1, addEventListener: jest.fn(), removeEventListener: jest.fn() } });
    document.documentElement.style.setProperty("--vv-height", "706px");
    const g = readKeyboardGeometry();
    expect(g.vvH).toBe("706");
    expect(g.vvHeightVar).toBe("706px");
    expect(formatKeyboardGeometry(g)).toContain("vvH=706");
  });

  it("draws the panel, ships a [kbdebug] line, and removes everything on uninstall", () => {
    const warn = jest.spyOn(console, "warn").mockImplementation(() => {});
    jest.spyOn(window, "requestAnimationFrame").mockImplementation((cb) => { cb(0); return 1; });
    const uninstall = installKeyboardDebug();
    expect(document.querySelector('[data-testid="kbdebug-panel"]')?.textContent).toContain("vvH=706");
    expect(warn.mock.calls.some(([m]) => String(m).startsWith("[kbdebug] "))).toBe(true);
    uninstall();
    expect(document.querySelector('[data-testid="kbdebug-panel"]')).toBeNull();
    jest.restoreAllMocks();
  });
});
