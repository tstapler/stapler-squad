import { renderHook } from "@testing-library/react";
import { useNavPageFilter } from "../useNavPageFilter";
import { NAV_PAGES } from "@/lib/nav-pages";
import { routes } from "@/lib/routes";

let mockNeedsYou = false;
jest.mock("@/lib/hooks/useFeatureFlagValue", () => ({
  useFeatureFlagValue: (name: string, scope?: string) => name === "ask_owner" && scope === "stage:ui" && mockNeedsYou,
}));
jest.mock("@/lib/contexts/FeatureFlagsContext", () => ({
  useFeatureFlags: () => ({ flags: { backlog: true } }),
}));

const visible = () => NAV_PAGES.filter(renderHook(() => useNavPageFilter()).result.current).map((p) => p.href);

describe("useNavPageFilter", () => {
  it("offers the Owner Inbox while ask_owner stage:ui is off", () => {
    mockNeedsYou = false;
    expect(visible()).toContain(routes.ownerInbox);
    expect(visible()).toContain(routes.backlog);
    expect(visible()).not.toContain(routes.changelog);
  });

  it("drops only the Owner Inbox when stage:ui is on", () => {
    mockNeedsYou = false;
    const before = visible();
    mockNeedsYou = true;
    expect(visible()).toEqual(before.filter((href) => href !== routes.ownerInbox));
  });
});
