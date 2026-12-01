import React from "react";
import { render, screen } from "@testing-library/react";
import * as fs from "fs";
import * as path from "path";
import { CockpitShell } from "../CockpitShell";
import type { AuthContextValue } from "@/lib/contexts/AuthContext";
import { makeAuthContextValue } from "@/test-utils/authContextMock";

let mockAuth: AuthContextValue = makeAuthContextValue();
jest.mock("@/lib/nav", () => jest.requireActual("@/lib/nav/impl.memory"));
jest.mock("@/lib/contexts/AuthContext", () => ({ useAuth: () => mockAuth }));

jest.mock("../DrawerNav", () => ({
  DrawerNav: () => <nav data-testid="drawer-nav" aria-label="Main navigation" />,
}));

jest.mock("../BottomNav", () => ({
  BottomNav: () => <nav data-testid="bottom-nav" aria-label="Bottom navigation" />,
}));

jest.mock("@/components/ui/KeyboardShortcutOverlay", () => ({
  KeyboardShortcutOverlay: () => null,
}));

jest.mock("@/lib/shortcuts/useShortcut", () => ({
  useShortcut: jest.fn(),
}));

jest.mock("@/lib/contexts/NavigationContext", () => ({
  useNavigation: () => ({ isDrawerOpen: true, toggleDrawer: jest.fn() }),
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

  describe("auth chip (real AuthIndicator, not mocked)", () => {
    beforeEach(() => {
      mockAuth = makeAuthContextValue({ authEnabled: true, authenticated: true, hasLoaded: true, method: "local_code", expiresInSeconds: 2520 });
    });

    it("CockpitShell_should_MountAuthChipInLiveShell_When_SignedIn", () => {
      render(<CockpitShell>content</CockpitShell>);
      const slot = screen.getByTestId("auth-chip-slot");
      expect(slot).toContainElement(screen.getByRole("button", { name: /Open account menu/ }));
    });

    it("CockpitShell_should_RenderNoChip_When_AuthDisabled", () => {
      mockAuth = makeAuthContextValue({ authEnabled: false });
      render(<CockpitShell>content</CockpitShell>);
      expect(screen.queryByRole("button", { name: /Open account menu/ })).not.toBeInTheDocument();
    });

    it("CockpitShell_should_HideChipSlotAt768AndBelow_When_StyleSourceRead", () => {
      const css = fs.readFileSync(path.join(__dirname, "../AuthIndicator.css.ts"), "utf8");
      const slotBlock = css.slice(css.indexOf("export const shellSlot"), css.indexOf("export const wrapper"));
      expect(slotBlock).toContain("HIDE_BELOW");
      expect(css).toContain('HIDE_BELOW = "(max-width: 768px)"');
    });
  });
});
