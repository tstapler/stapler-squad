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
    mockUnread = 0;
    mockInformational = 0;
  });

  it("restores the plain title on unmount", () => {
    mockUnread = 3;
    const { unmount } = render(<AttentionIndicator />);
    expect(document.title).toBe("(3) Review Queue - Stapler Squad");
    unmount();
    expect(document.title).toBe("Review Queue - Stapler Squad");
  });

  it("adds a badge favicon while something needs a decision and removes it at zero", () => {
    const ctx = { fillStyle: "", font: "", textAlign: "", textBaseline: "", beginPath: jest.fn(), arc: jest.fn(), fill: jest.fn(), fillText: jest.fn() };
    const getContext = jest.spyOn(HTMLCanvasElement.prototype, "getContext").mockReturnValue(ctx as unknown as CanvasRenderingContext2D);
    const toDataURL = jest.spyOn(HTMLCanvasElement.prototype, "toDataURL").mockReturnValue("data:image/png;base64,AAAA");
    mockUnread = 2;
    const { rerender } = render(<AttentionIndicator />);
    expect(document.getElementById("ssq-attention-favicon")).toHaveAttribute("href", "data:image/png;base64,AAAA");
    mockUnread = 0;
    rerender(<AttentionIndicator />);
    expect(document.getElementById("ssq-attention-favicon")).toBeNull();
    getContext.mockRestore();
    toDataURL.mockRestore();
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
