import { render } from "@testing-library/react";
import { AttentionIndicator } from "../AttentionIndicator";
import { titleWithCount } from "@/lib/utils/attentionIndicator";

let mockUnread = 0;
let mockInformational = 0;
jest.mock("@/lib/contexts/notificationContexts", () => ({
  useNotificationState: () => ({
    notificationHistory: [
      ...Array.from({ length: mockUnread }, () => ({ isRead: false, isPendingDecision: true })),
      ...Array.from({ length: mockInformational }, () => ({ isRead: false, isPendingDecision: false })),
    ],
  }),
}));

describe("titleWithCount", () => {
  it("prefixes once and strips when empty", () => {
    expect(titleWithCount("Review Queue", 3)).toBe("(3) Review Queue");
    expect(titleWithCount("(3) Review Queue", 5)).toBe("(5) Review Queue");
    expect(titleWithCount("(3) Review Queue", 0)).toBe("Review Queue");
    expect(titleWithCount("Review Queue", 120)).toBe("(99+) Review Queue");
  });
});

describe("AttentionIndicator", () => {
  beforeEach(() => {
    document.title = "Review Queue - Stapler Squad";
  });

  it("shows the unread count in the tab title and drops it at zero", () => {
    mockUnread = 4;
    const { rerender } = render(<AttentionIndicator />);
    expect(document.title).toBe("(4) Review Queue - Stapler Squad");
    mockUnread = 0;
    rerender(<AttentionIndicator />);
    expect(document.title).toBe("Review Queue - Stapler Squad");
  });

  it("does not count informational unread records", () => {
    mockUnread = 1;
    mockInformational = 5;
    render(<AttentionIndicator />);
    expect(document.title).toBe("(1) Review Queue - Stapler Squad");
    mockInformational = 0;
  });

  it("re-applies the count after a navigation rewrites the title", async () => {
    mockUnread = 2;
    render(<AttentionIndicator />);
    document.title = "Sessions - Stapler Squad";
    await Promise.resolve();
    await new Promise((r) => setTimeout(r, 0));
    expect(document.title).toBe("(2) Sessions - Stapler Squad");
  });
});
