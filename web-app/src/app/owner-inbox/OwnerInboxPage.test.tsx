import React from "react";
import { render, screen, fireEvent, waitFor } from "@testing-library/react";
import { OwnerInboxPage } from "./OwnerInboxPage";

let mockPending: Array<Record<string, unknown>> = [];
const mockAnswer = jest.fn().mockImplementation(() => {
  const p = Promise.resolve({ applied: true });
  return { unwrap: () => p };
});
const mockMutation = [mockAnswer, {}];

jest.mock("@/lib/nav", () => ({
  Link: ({ href, children }: { href: string; children: React.ReactNode }) => <a href={href}>{children}</a>,
}));
jest.mock("@/lib/api/guidanceApi", () => ({
  useListAllPendingGuidanceRequestsQuery: () => ({ data: mockPending, isLoading: false, error: undefined }),
  useAnswerGuidanceRequestMutation: () => mockMutation,
}));

const req = (over: Record<string, unknown>) => ({
  id: "g1", scope: "backlog-item", itemId: "item-1", questionText: "[Owner action] waive mac proof?",
  options: ["record waiver", "reject"], questionType: "multiple-choice", ...over,
});

describe("OwnerInboxPage", () => {
  beforeEach(() => mockAnswer.mockClear());

  it("lists only owner-action requests and answers with the chosen response", async () => {
    mockPending = [req({}), req({ id: "g2", questionText: "ordinary" })];
    render(<OwnerInboxPage />);
    expect(screen.getByTestId("owner-inbox-item-g1")).toHaveTextContent("waive mac proof?");
    expect(screen.queryByTestId("owner-inbox-item-g2")).not.toBeInTheDocument();
    fireEvent.click(screen.getByTestId("guidance-answer-option-g1-record waiver"));
    await waitFor(() => expect(mockAnswer).toHaveBeenCalledWith({ id: "g1", answer: "record waiver" }));
  });

  it("sends typed text as a free-form answer", async () => {
    mockPending = [req({})];
    render(<OwnerInboxPage />);
    expect(screen.queryByTestId("guidance-waiver-hint-g1")).not.toBeInTheDocument();
    fireEvent.change(screen.getByTestId("guidance-answer-input-g1"), { target: { value: " use the fixture " } });
    fireEvent.click(screen.getByTestId("guidance-answer-submit-g1"));
    await waitFor(() => expect(mockAnswer).toHaveBeenCalledWith({ id: "g1", answer: "use the fixture", freeForm: true }));
  });

  it("says typed text waives nothing on a waiver request", () => {
    mockPending = [req({ questionText: "[Owner action] [waive criterion 2] no mac?" })];
    render(<OwnerInboxPage />);
    expect(screen.getByTestId("guidance-waiver-hint-g1")).toHaveTextContent("No agent is waiting");
    expect(screen.getByTestId("guidance-waiver-hint-g1")).toHaveTextContent("waives nothing");
  });

  it("shows an empty state when nothing is waiting", () => {
    mockPending = [];
    render(<OwnerInboxPage />);
    expect(screen.getByTestId("owner-inbox-empty")).toBeInTheDocument();
  });
});
