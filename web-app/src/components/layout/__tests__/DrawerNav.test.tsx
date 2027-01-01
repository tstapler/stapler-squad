import React from "react";
import { act, fireEvent, render, screen } from "@testing-library/react";
import { offerInstall } from "@/test-utils/offerInstall";
import { DrawerNav } from "../DrawerNav";
import type { AuthContextValue } from "@/lib/contexts/AuthContext";
import { makeAuthContextValue } from "@/test-utils/authContextMock";

let mockAuth: AuthContextValue = makeAuthContextValue();
jest.mock("@/lib/contexts/AuthContext", () => ({ useAuth: () => mockAuth }));

// Mock next/navigation — writable so individual tests can override usePathname
const mockUsePathname = jest.fn(() => "/");
jest.mock("@/lib/nav", () =>
  require("@/lib/nav/testing-mock").navMockFromNext({
    navigation: () => ({
      usePathname: () => mockUsePathname(),
    }),
    link: () => ({
      __esModule: true,
      default: ({
        href,
        children,
        className,
        ...props
      }: {
        href: string;
        children: React.ReactNode;
        className?: string;
        [key: string]: unknown;
      }) => (
        <a href={href} className={className} {...props}>
          {children}
        </a>
      ),
    }),
  }),
);

// Mock next/link
// Mock NavigationContext
jest.mock("@/lib/contexts/NavigationContext", () => ({
  useNavigation: () => ({ isDrawerOpen: true, toggleDrawer: jest.fn() }),
}));

// Mock badge components
jest.mock("@/components/sessions/ReviewQueueNavBadge", () => ({
  ReviewQueueNavBadge: () => <span data-testid="review-badge" />,
}));
jest.mock("@/components/unfinished/UnfinishedNavBadge", () => ({
  UnfinishedNavBadge: () => <span data-testid="unfinished-badge" />,
}));
jest.mock("@/components/backlog-stuck/StuckNavBadge", () => ({
  StuckNavBadge: () => <span data-testid="stuck-badge" />,
}));
jest.mock("@/components/ui/NotificationsNavBadge", () => ({
  NotificationsNavBadge: () => <span data-testid="notifications-badge" />,
}));

// Mock FeatureFlagsContext — default: no flags
const mockUseFeatureFlags = jest.fn(() => ({ flags: {} }));
jest.mock("@/lib/contexts/FeatureFlagsContext", () => ({
  useFeatureFlags: () => mockUseFeatureFlags(),
}));

// Mock DrawerNav.css — return class name strings
jest.mock("../DrawerNav.css", () => ({
  drawer: jest.fn(() => "drawer"),
  navList: "navList",
  navItem: jest.fn(() => "navItem"),
  navIcon: "navIcon",
  navLabel: jest.fn(() => "navLabel"),
  sectionHeader: jest.fn(() => "sectionHeader"),
  sectionSpacer: "sectionSpacer",
  navBadgeWrapper: jest.fn(() => "navBadgeWrapper"),
  toggleButton: "toggleButton",
  drawerDivider: "drawerDivider",
  installSlot: "installSlot",
}));

describe("DrawerNav", () => {
  beforeEach(() => {
    mockAuth = makeAuthContextValue();
    mockUseFeatureFlags.mockReturnValue({ flags: {} });
    mockUsePathname.mockReturnValue("/");
  });

  it("DrawerNav_should_renderAllFourGroupHeaders_When_drawerIsOpen", () => {
    render(<DrawerNav />);
    // Group headers are rendered in aria-hidden <li> elements; use getAllByText to handle
    // pages that share a name with their group (e.g., "Insights" page inside "Insights" group).
    expect(screen.getAllByText("Work").length).toBeGreaterThanOrEqual(1);
    expect(screen.getAllByText("Automation").length).toBeGreaterThanOrEqual(1);
    expect(screen.getAllByText("Insights").length).toBeGreaterThanOrEqual(1);
    expect(screen.getAllByText("Settings & Tools").length).toBeGreaterThanOrEqual(1);
  });

  it("DrawerNav_should_renderSessionsInWorkGroup_When_drawerIsOpen", () => {
    render(<DrawerNav />);
    expect(screen.getByText("Sessions")).toBeInTheDocument();
  });

  it("DrawerNav_should_filterFeatureFlaggedItem_When_flagIsOff", () => {
    mockUseFeatureFlags.mockReturnValue({ flags: {} });
    render(<DrawerNav />);
    expect(screen.queryByText("Backlog")).not.toBeInTheDocument();
  });

  it("DrawerNav_should_showFeatureFlaggedItem_When_flagIsOn", () => {
    mockUseFeatureFlags.mockReturnValue({ flags: { backlog: true } });
    render(<DrawerNav />);
    expect(screen.getByText("Backlog")).toBeInTheDocument();
  });

  it("DrawerNav_should_markActiveItem_When_pathnameMatches", () => {
    mockUsePathname.mockReturnValue("/review-queue");
    render(<DrawerNav />);
    const reviewLink = screen.getByText("Review Queue").closest("a");
    expect(reviewLink).toHaveAttribute("aria-current", "page");
  });

  it("DrawerNav_should_ShowInstallCardInItsOwnSlot_When_BrowserOffersInstall", async () => {
    mockUseFeatureFlags.mockReturnValue({ flags: { pwa_install_prompt: true } });
    render(<DrawerNav />);
    act(offerInstall);
    await screen.findByTestId("install-card");
    const card = screen.getByRole("group", { name: "Install Stapler Squad" });
    expect(card.parentElement).toHaveClass("installSlot");
    fireEvent.click(screen.getByRole("button", { name: "Not now" }));
    expect(screen.queryByTestId("install-card")).toBeNull();
    // focus lands on the control before the card: the last nav link
    expect(document.activeElement?.tagName).toBe("A");
  });

  describe("auth chip (real AuthIndicator, only useAuth mocked)", () => {
    const chip = () => screen.queryByRole("button", { name: /Open account menu/ });

    it("DrawerNav_should_ShowChipInFooter_When_SignedIn", async () => {
      mockAuth = makeAuthContextValue({ authEnabled: true, authenticated: true, hasLoaded: true, method: "local_code", expiresInSeconds: 2520 });
      render(<DrawerNav />);
      await screen.findByRole("button", { name: /Open account menu/ }, { timeout: 5000 });
      expect(screen.getByTestId("auth-chip-slot")).toContainElement(chip());
    });

    it("DrawerNav_should_PlaceChipAfterNavLinksAndBeforeToggle_When_SignedIn", () => {
      mockAuth = makeAuthContextValue({ authEnabled: true, authenticated: true, hasLoaded: true, method: "token" });
      render(<DrawerNav />);
      const order = Array.from(document.querySelectorAll<HTMLElement>("a[href], button")).filter((e) => !e.closest("[hidden]"));
      const chipIdx = order.indexOf(chip() as HTMLElement);
      const lastLink = order.map((e) => e.tagName).lastIndexOf("A");
      const toggleIdx = order.indexOf(screen.getByRole("button", { name: "Toggle navigation" }));
      expect(lastLink).toBeLessThan(chipIdx);
      expect(chipIdx).toBeLessThan(toggleIdx);
    });

    it("DrawerNav_should_RenderNoChip_When_AuthDisabled", () => {
      mockAuth = makeAuthContextValue({ authEnabled: false, hasLoaded: true });
      render(<DrawerNav />);
      expect(chip()).not.toBeInTheDocument();
    });

    it("DrawerNav_should_RenderNoChip_When_SignedOut", () => {
      mockAuth = makeAuthContextValue({ authEnabled: true, authenticated: false, hasLoaded: true });
      render(<DrawerNav />);
      expect(chip()).not.toBeInTheDocument();
    });

    it("DrawerNav_should_RenderNothingInFooter_When_StatusStillLoading", () => {
      mockAuth = makeAuthContextValue({ authEnabled: true, hasLoaded: false, loadState: "loading" });
      render(<DrawerNav />);
      expect(screen.getByTestId("auth-chip-slot")).toBeEmptyDOMElement();
    });
  });
});
