import { formatKeyboardGeometry, installKeyboardDebug, kbdebugRequested, readKeyboardGeometry } from "../keyboardDebug";

const vv = { height: 706, offsetTop: 0, pageTop: 0, scale: 1, addEventListener: jest.fn(), removeEventListener: jest.fn() };

describe("keyboardDebug", () => {
  beforeEach(() => {
    Object.defineProperty(window, "visualViewport", { configurable: true, value: vv });
    Object.defineProperty(window, "innerHeight", { configurable: true, value: 1119 });
    document.documentElement.style.setProperty("--vv-top", "0px");
    document.documentElement.style.setProperty("--vv-height", "706px");
    jest.spyOn(console, "warn").mockImplementation(() => {});
    jest.spyOn(window, "requestAnimationFrame").mockImplementation((cb) => { cb(0); return 1; });
  });
  afterEach(() => {
    jest.restoreAllMocks();
    document.documentElement.removeAttribute("style");
  });

  it("is requested only by ?kbdebug=1", () => {
    expect(kbdebugRequested("?kbdebug=1")).toBe(true);
    expect(kbdebugRequested("?kbdebug=0")).toBe(false);
    expect(kbdebugRequested("")).toBe(false);
  });

  it("reads the visual viewport and our css variables", () => {
    const g = readKeyboardGeometry();
    expect(g.vvH).toBe("706");
    expect(g.vvHeightVar).toBe("706px");
    expect(formatKeyboardGeometry(g)).toContain("vvH=706");
  });

  it("places the vv, inner and frame lines and ships a capped [kbdebug] stream", () => {
    const uninstall = installKeyboardDebug();
    const top = (id: string) => (document.querySelector(`[data-testid="kbdebug-line-${id}"]`) as HTMLElement).style.top;
    expect(top("vv-bottom")).toBe("704px");
    expect(top("inner-bottom")).toBe("1117px");
    expect(top("frame-bottom")).toBe("704px");
    expect(document.querySelector('[data-testid="kbdebug-panel"]')?.textContent).toContain("vvH=706");
    const shipped = () => (console.warn as jest.Mock).mock.calls.filter(([m]) => String(m).startsWith("[kbdebug] ")).length;
    expect(shipped()).toBe(1);
    for (let h = 600; h < 700; h += 1) {
      vv.height = h;
      window.dispatchEvent(new Event("resize"));
    }
    vv.height = 706;
    expect(shipped()).toBe(20);
    uninstall();
    expect(document.querySelector('[data-testid="kbdebug-panel"]')).toBeNull();
    expect(document.querySelector('[data-testid="kbdebug-line-vv-bottom"]')).toBeNull();
  });
});
