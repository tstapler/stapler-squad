import React from "react";
import { render, screen } from "@testing-library/react";
import { Priority } from "@/gen/session/v1/types_pb";
import { ReviewQueueNavBadge } from "../ReviewQueueNavBadge";

let mockItems: { priority: Priority }[] = [];
jest.mock("@/lib/nav", () => ({ ...jest.requireActual("@/lib/nav/impl.memory"), useRouter: () => ({ push: jest.fn() }) }));
jest.mock("@/lib/contexts/ReviewQueueContext", () => ({ useReviewQueueContext: () => ({ items: mockItems }) }));
jest.mock("@/lib/hooks/useReviewQueueNotifications", () => ({ useReviewQueueNotifications: jest.fn() }));

describe("ReviewQueueNavBadge counting", () => {
  test("shows 0 and says so when only informational items exist", () => {
    mockItems = [{ priority: Priority.LOW }, { priority: Priority.LOW }];
    render(<ReviewQueueNavBadge />);
    const badge = screen.getByTestId("review-queue-badge");
    expect(badge).toHaveTextContent("0");
    expect(badge).toHaveAttribute("aria-label", "Review queue: Nothing needs you, 2 informational");
  });

  test("counts only items that need a decision", () => {
    mockItems = [{ priority: Priority.HIGH }, { priority: Priority.LOW }];
    render(<ReviewQueueNavBadge />);
    expect(screen.getByTestId("review-queue-badge")).toHaveTextContent("1");
    expect(screen.getByTestId("review-queue-badge")).toHaveAttribute("title", "1 needs you, 1 informational");
  });
});
