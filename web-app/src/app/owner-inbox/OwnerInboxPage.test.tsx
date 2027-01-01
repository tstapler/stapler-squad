import React from "react";
import { render, screen, fireEvent, waitFor, act } from "@testing-library/react";
import { OwnerInboxPage } from "./OwnerInboxPage";

let mockPending: Array<Record<string, unknown>> = [];
const mockAnswer = jest.fn().mockImplementation(() => {
  const p = Promise.resolve({ applied: true });
  return { unwrap: () => p };
});
const mockMutation = [mockAnswer, {}];

let mockNeedsYou = false;
jest.mock("@/lib/hooks/useFeatureFlagValue", () => ({
  useFeatureFlagValue: (name: string, scope?: string) => name === "ask_owner" && scope === "stage:ui" && mockNeedsYou,
}));
jest.mock("@/lib/nav", () => ({
  Redirect: ({ to }: { to: string }) => <div data-testid="redirect">{to}</div>,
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
  beforeEach(() => {
    mockAnswer.mockClear();
    mockNeedsYou = false;
  });

  it("redirects to the Review Queue when ask_owner stage:ui is on", () => {
    mockNeedsYou = true;
    mockPending = [req({})];
    render(<OwnerInboxPage />);
    expect(screen.getByTestId("redirect")).toHaveTextContent("/review-queue");
    expect(screen.queryByTestId("owner-inbox")).not.toBeInTheDocument();
  });

  it("stays as it is with the flag off", () => {
    mockPending = [req({})];
    render(<OwnerInboxPage />);
    expect(screen.queryByTestId("redirect")).not.toBeInTheDocument();
    expect(screen.getByTestId("owner-inbox-item-g1")).toBeInTheDocument();
  });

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

  it("submits typed text on Ctrl+Enter as free-form", async () => {
    mockPending = [req({})];
    render(<OwnerInboxPage />);
    const input = screen.getByTestId("guidance-answer-input-g1");
    fireEvent.change(input, { target: { value: "via keyboard" } });
    fireEvent.keyDown(input, { key: "Enter", ctrlKey: true });
    await waitFor(() => expect(mockAnswer).toHaveBeenCalledWith({ id: "g1", answer: "via keyboard", freeForm: true }));
  });

  it("keeps each card busy until its own submit settles", async () => {
    const settle: Array<() => void> = [];
    const hold = () => ({
      unwrap: () => new Promise<{ applied: boolean }>((resolve) => settle.push(() => resolve({ applied: true }))),
    });
    mockAnswer.mockImplementationOnce(hold).mockImplementationOnce(hold);
    mockPending = [req({}), req({ id: "g2" })];
    render(<OwnerInboxPage />);
    const first = screen.getByTestId("guidance-answer-option-g1-reject");
    const second = screen.getByTestId("guidance-answer-option-g2-reject");
    fireEvent.click(first);
    fireEvent.click(second);
    expect(first).toBeDisabled();
    expect(second).toBeDisabled();
    await act(async () => settle[1]());
    expect(first).toBeDisabled();
    expect(second).toBeEnabled();
    await act(async () => settle[0]());
    expect(first).toBeEnabled();
  });

  it("keeps each request's error, named by its question, until that request is resubmitted", async () => {
    const unapplied = () => ({ unwrap: () => Promise.resolve({ applied: false }) });
    mockAnswer.mockImplementationOnce(unapplied).mockImplementationOnce(unapplied);
    mockPending = [req({}), req({ id: "g2", questionText: "[Owner action] pick a region?" })];
    const { rerender } = render(<OwnerInboxPage />);
    fireEvent.click(screen.getByTestId("guidance-answer-option-g1-reject"));
    fireEvent.click(screen.getByTestId("guidance-answer-option-g2-reject"));
    await waitFor(() => expect(screen.getAllByRole("alert")).toHaveLength(2));

    mockPending = [mockPending[1]];
    rerender(<OwnerInboxPage />);
    expect(screen.getByTestId("guidance-answer-error-g1")).toHaveTextContent("waive mac proof?");

    fireEvent.click(screen.getByTestId("guidance-answer-option-g2-reject"));
    await waitFor(() => expect(screen.queryByTestId("guidance-answer-error-g2")).not.toBeInTheDocument());
    expect(screen.getByTestId("guidance-answer-error-g1")).toBeInTheDocument();
  });

  it("dismisses an error whose card is gone", async () => {
    mockAnswer.mockImplementationOnce(() => ({ unwrap: () => Promise.resolve({ applied: false }) }));
    mockPending = [req({})];
    const { rerender } = render(<OwnerInboxPage />);
    fireEvent.click(screen.getByTestId("guidance-answer-option-g1-reject"));
    await screen.findByRole("alert");

    mockPending = [];
    rerender(<OwnerInboxPage />);
    fireEvent.click(screen.getByTestId("guidance-answer-error-dismiss-g1"));
    expect(screen.queryByRole("alert")).not.toBeInTheDocument();
  });

  it("shows an empty state when nothing is waiting", () => {
    mockPending = [];
    render(<OwnerInboxPage />);
    expect(screen.getByTestId("owner-inbox-empty")).toBeInTheDocument();
  });
});
