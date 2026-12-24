import React from "react";
import { act, fireEvent, render, screen } from "@testing-library/react";
import { registry } from "@/lib/shortcuts/shortcutRegistry";
import { setSingleCharEnabled } from "@/lib/shortcuts/singleCharConfig";
import { CockpitShell } from "../CockpitShell";

const mockToggleDrawer = jest.fn();

jest.mock("@/lib/nav", () => jest.requireActual("@/lib/nav/impl.memory"));

jest.mock("../DrawerNav", () => ({
  DrawerNav: () => <nav data-testid="drawer-nav" aria-label="Main navigation" />,
}));

jest.mock("../BottomNav", () => ({
  BottomNav: () => <nav data-testid="bottom-nav" aria-label="Bottom navigation" />,
}));

jest.mock("@/components/ui/KeyboardShortcutOverlay", () => ({
  KeyboardShortcutOverlay: ({ isOpen }: { isOpen: boolean }) => (isOpen ? <div data-testid="overlay" /> : null),
}));

jest.mock("@/lib/contexts/NavigationContext", () => ({
  useNavigation: () => ({ isDrawerOpen: true, toggleDrawer: mockToggleDrawer }),
}));

describe("CockpitShell", () => {
  it("renders BottomNav for mobile navigation", () => {
    render(<CockpitShell>children</CockpitShell>);
    expect(screen.getByTestId("bottom-nav")).toBeInTheDocument();
  });

  it("renders DrawerNav for desktop navigation", () => {
    render(<CockpitShell>children</CockpitShell>);
    expect(screen.getByTestId("drawer-nav")).toBeInTheDocument();
  });

  it("renders children inside the main content area", () => {
    render(<CockpitShell><span data-testid="child">content</span></CockpitShell>);
    expect(screen.getByTestId("child")).toBeInTheDocument();
  });

  it("renders both DrawerNav and BottomNav so mobile and desktop are both served", () => {
    render(<CockpitShell>test</CockpitShell>);
    // DrawerNav is CSS-hidden on mobile; BottomNav is CSS-hidden on desktop.
    // Both must be in the DOM so CSS can switch between them.
    expect(screen.getByTestId("drawer-nav")).toBeInTheDocument();
    expect(screen.getByTestId("bottom-nav")).toBeInTheDocument();
  });

  describe("single-character shortcuts setting", () => {
    beforeEach(() => {
      localStorage.clear();
      mockToggleDrawer.mockClear();
    });

    it("[ and ? fire while on", () => {
      render(<CockpitShell>x</CockpitShell>);
      fireEvent.keyDown(document.body, { key: "[" });
      fireEvent.keyDown(document.body, { key: "?" });
      expect(mockToggleDrawer).toHaveBeenCalledTimes(1);
      expect(screen.getByTestId("overlay")).toBeInTheDocument();
    });

    it("[ and ? lose their keys but keep their actions while off, and come back without a remount", () => {
      render(<CockpitShell>x</CockpitShell>);
      act(() => setSingleCharEnabled(false));
      fireEvent.keyDown(document.body, { key: "[" });
      fireEvent.keyDown(document.body, { key: "?" });
      expect(mockToggleDrawer).not.toHaveBeenCalled();
      expect(screen.queryByTestId("overlay")).not.toBeInTheDocument();
      expect(registry.getPalette().map((p) => p.id)).toEqual(expect.arrayContaining(["nav:toggle-drawer", "shortcuts:open"]));
      act(() => setSingleCharEnabled(true));
      fireEvent.keyDown(document.body, { key: "[" });
      fireEvent.keyDown(document.body, { key: "?" });
      expect(mockToggleDrawer).toHaveBeenCalledTimes(1);
      expect(screen.getByTestId("overlay")).toBeInTheDocument();
    });
  });
});
