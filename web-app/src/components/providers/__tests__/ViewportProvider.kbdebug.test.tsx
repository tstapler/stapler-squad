import { render, waitFor } from "@testing-library/react";
import { ViewportProvider } from "../ViewportProvider";

describe("ViewportProvider ?kbdebug=1", () => {
  const vv = { height: 706, offsetTop: 0, pageTop: 0, scale: 1, addEventListener: jest.fn(), removeEventListener: jest.fn() };
  beforeEach(() => {
    Object.defineProperty(window, "visualViewport", { configurable: true, value: vv });
    jest.spyOn(console, "warn").mockImplementation(() => {});
  });
  afterEach(() => {
    jest.restoreAllMocks();
    window.history.replaceState(null, "", "/");
  });

  it("mounts the diagnostic overlay only when asked, and removes it on unmount", async () => {
    window.history.replaceState(null, "", "/?kbdebug=1");
    const { unmount } = render(<ViewportProvider />);
    await waitFor(() => expect(document.querySelector('[data-testid="kbdebug-panel"]')).not.toBeNull());
    unmount();
    expect(document.querySelector('[data-testid="kbdebug-panel"]')).toBeNull();
  });

  it("does nothing without the param", async () => {
    render(<ViewportProvider />);
    await new Promise((r) => setTimeout(r, 20));
    expect(document.querySelector('[data-testid="kbdebug-panel"]')).toBeNull();
  });
});

describe("ViewportProvider ?kbdebug=lab", () => {
  afterEach(() => window.history.replaceState(null, "", "/"));

  it("mounts the lab controls and removes them on unmount", async () => {
    Object.defineProperty(window, "visualViewport", { configurable: true, value: { height: 706, offsetTop: 0, pageTop: 0, scale: 1, addEventListener: jest.fn(), removeEventListener: jest.fn() } });
    jest.spyOn(console, "warn").mockImplementation(() => {});
    window.history.replaceState(null, "", "/?kbdebug=lab");
    const { unmount } = render(<ViewportProvider />);
    await waitFor(() => expect(document.querySelector('[data-testid="kbdebug-lab"]')).not.toBeNull());
    unmount();
    expect(document.querySelector('[data-testid="kbdebug-lab"]')).toBeNull();
    jest.restoreAllMocks();
  });
});
