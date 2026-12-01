import type { makeAuthContextValue as MakeAuthContextValue } from "@/test-utils/authContextMock";
import type { AuthContextValue } from "@/lib/contexts/AuthContext";
import React from "react";
import * as fs from "fs";
import * as path from "path";
import { render, screen, fireEvent, within } from "@testing-library/react";
import { Header } from "../Header";

// Mock next/navigation
jest.mock("@/lib/nav", () =>
  require("@/lib/nav/testing-mock").navMockFromNext({
    navigation: () => ({
      usePathname: jest.fn(),
      useRouter: jest.fn(() => ({ push: jest.fn(), replace: jest.fn() })),
    }),
    link: () => {
      const MockLink = React.forwardRef<
        HTMLAnchorElement,
        React.AnchorHTMLAttributes<HTMLAnchorElement> & { href: string; prefetch?: boolean }
      >(function MockLink({ href, children, prefetch: _prefetch, ...rest }, ref) {
        return (
          <a href={href} ref={ref} {...rest}>
            {children}
          </a>
        );
      });
      MockLink.displayName = "MockLink";
      return MockLink;
    },
  }),
);

// Mock next/link as a plain anchor so href is directly testable
jest.mock("@/components/sessions/ReviewQueueNavBadge", () => ({
  ReviewQueueNavBadge: () => null,
}));
jest.mock("@/components/sessions/ApprovalNavBadge", () => ({
  ApprovalNavBadge: () => null,
}));
jest.mock("@/components/unfinished/UnfinishedNavBadge", () => ({
  UnfinishedNavBadge: () => null,
}));
jest.mock("@/components/backlog-stuck/StuckNavBadge", () => ({
  StuckNavBadge: () => null,
}));
jest.mock("@/components/ui/DebugMenu", () => ({
  DebugMenu: () => null,
}));
jest.mock("@/components/layout/WorkspaceSwitcher", () => ({
  WorkspaceSwitcher: () => null,
}));
jest.mock("@/components/layout/BottomNav", () => ({
  BottomNav: () => null,
}));
jest.mock("@/components/layout/ConnectionIndicator", () => ({
  ConnectionIndicator: () => null,
}));
jest.mock("@/components/sessions/ApprovalDrawer", () => ({
  ApprovalDrawer: () => null,
}));
jest.mock("@/lib/contexts/NotificationContext", () => ({
  useNotifications: () => ({ togglePanel: jest.fn(), getUnreadCount: () => 0 }),
}));
jest.mock("@/lib/contexts/OmnibarContext", () => ({
  useOmnibar: () => ({ open: jest.fn() }),
}));
let mockAuth: AuthContextValue | undefined;
jest.mock("@/lib/contexts/AuthContext", () => {
  const { makeAuthContextValue } = jest.requireActual("@/test-utils/authContextMock") as { makeAuthContextValue: typeof MakeAuthContextValue };
  const fallback = makeAuthContextValue();
  return { useAuth: () => mockAuth ?? fallback };
});

import { usePathname } from "@/lib/nav";

describe("Header nav links", () => {
  beforeEach(() => {
    jest.spyOn(window.history, "replaceState");
  });

  afterEach(() => {
    jest.restoreAllMocks();
  });

  it("Up Next link points to /unfinished", () => {
    (usePathname as jest.Mock).mockReturnValue("/");
    render(<Header />);

    const link = screen.getByRole("link", { name: /up next/i });
    expect(link).toHaveAttribute("href", "/unfinished");
  });

  it("Review Queue link points to /review-queue", () => {
    (usePathname as jest.Mock).mockReturnValue("/");
    render(<Header />);

    const link = screen.getByRole("link", { name: /review queue/i });
    expect(link).toHaveAttribute("href", "/review-queue");
  });

  it("does not call window.history.replaceState when clicking Up Next", () => {
    // Regression: replaceState was being called directly from the nav click handler,
    // which Next.js intercepts and turns into a "/" navigation, cancelling Link's target route.
    (usePathname as jest.Mock).mockReturnValue("/");
    render(<Header />);

    const link = screen.getByRole("link", { name: /up next/i });
    fireEvent.click(link);

    expect(window.history.replaceState).not.toHaveBeenCalled();
  });

  it("does not call window.history.replaceState when clicking Review Queue", () => {
    (usePathname as jest.Mock).mockReturnValue("/");
    render(<Header />);

    const link = screen.getByRole("link", { name: /review queue/i });
    fireEvent.click(link);

    expect(window.history.replaceState).not.toHaveBeenCalled();
  });

  it("marks Sessions as active on home route", () => {
    (usePathname as jest.Mock).mockReturnValue("/");
    render(<Header />);

    const link = screen.getByRole("link", { name: /^sessions$/i });
    expect(link).toHaveAttribute("aria-current", "page");
  });

  it("marks Up Next as active on /unfinished route", () => {
    (usePathname as jest.Mock).mockReturnValue("/unfinished");
    render(<Header />);

    const link = screen.getByRole("link", { name: /up next/i });
    expect(link).toHaveAttribute("aria-current", "page");
  });

  it("marks Review Queue as active on /review-queue route", () => {
    (usePathname as jest.Mock).mockReturnValue("/review-queue");
    render(<Header />);

    const link = screen.getByRole("link", { name: /review queue/i });
    expect(link).toHaveAttribute("aria-current", "page");
  });

  it("does not mark Sessions as active on /unfinished route", () => {
    (usePathname as jest.Mock).mockReturnValue("/unfinished");
    render(<Header />);

    const link = screen.getByRole("link", { name: /^sessions$/i });
    expect(link).not.toHaveAttribute("aria-current", "page");
  });
});

describe("Header auth chip", () => {
  const signedIn = () => {
    const { makeAuthContextValue } = jest.requireActual("@/test-utils/authContextMock") as { makeAuthContextValue: typeof MakeAuthContextValue };
    return makeAuthContextValue({ authEnabled: true, authenticated: true, hasLoaded: true, method: "local_code", expiresInSeconds: 2520 });
  };

  beforeEach(() => {
    (usePathname as jest.Mock).mockReturnValue("/");
  });

  afterEach(() => {
    mockAuth = undefined;
  });

  // jsdom has no media queries: the 768px/900px/1100px rules are asserted on the style sources.
  it("Header_should_ShowChipAbove768AndKeepAccountEntry_When_Widths768To900", () => {
    mockAuth = signedIn();
    render(<Header />);

    expect(screen.getByRole("button", { name: /Open account menu/ })).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: /Open account menu/ }));
    expect(within(screen.getByRole("group", { name: "Session" })).getByRole("link", { name: "Account" })).toHaveAttribute("href", "/account");
    const navAccount = within(screen.getByRole("navigation", { name: "Main navigation" })).getByRole("link", { name: "Account" });
    expect(navAccount.className).toContain("accountNavLink");

    const authCss = fs.readFileSync(path.join(__dirname, "..", "AuthIndicator.css.ts"), "utf8");
    const headerCss = fs.readFileSync(path.join(__dirname, "..", "Header.css.ts"), "utf8");
    expect(authCss).toMatch(/HIDE_BELOW = "\(max-width: 768px\)"/);
    expect(headerCss).toMatch(/accountNavLink = style\(\{\s*"@media": \{\s*"\(min-width: 1100px\)"/);
  });

  it("Header_should_RenderNoChip_When_AuthDisabled", () => {
    render(<Header />);

    expect(screen.queryByRole("button", { name: /Open account menu/ })).toBeNull();
    expect(screen.queryByRole("link", { name: "Account" })).toBeNull();
  });
});
