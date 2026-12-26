import React from "react";
import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import HistoryPage from "../page";

const entry = { id: "e1", name: "Fix login", project: "/repo/app", messageCount: 3 };
const createSession = jest.fn();

jest.mock("@/lib/nav", () => ({
  useRouter: () => ({ push: jest.fn(), replace: jest.fn() }),
  useSearchParams: () => new URLSearchParams("sessionId=e1"),
}));
jest.mock("@/lib/analytics/usePageView", () => ({ usePageView: () => {} }));
jest.mock("@/lib/contexts/AnalyticsContext", () => ({ useAnalytics: () => ({ track: jest.fn() }) }));
jest.mock("@/lib/config", () => ({
  getApiBaseUrl: () => "http://localhost",
  createAuthInterceptor: () => (next: unknown) => next,
}));
jest.mock("@connectrpc/connect-web", () => ({ createConnectTransport: () => ({}) }));
jest.mock("@connectrpc/connect", () => ({
  createClient: () => ({
    listClaudeHistory: jest.fn().mockResolvedValue({ entries: [entry], nextPageToken: "" }),
    getClaudeHistoryDetail: jest.fn().mockResolvedValue({ entry }),
    getClaudeHistoryMessages: jest.fn().mockResolvedValue({ messages: [] }),
    createSession: (...args: unknown[]) => createSession(...args),
  }),
}));
jest.mock("../history.css", () => new Proxy({}, { get: (_t, p) => (typeof p === "string" ? p : "") }));
// The Proxy above also stands in for ModalFrame.css (all .css.ts share one mapped stub).

async function openResumeDialog() {
  render(<HistoryPage />);
  fireEvent.click(await screen.findByRole("button", { name: /Resume/ }));
  return screen.findByRole("dialog", { name: "Resume Session" });
}

describe("History resume dialog (ModalFrame)", () => {
  it("opens named, focuses the session name, and closes on Escape", async () => {
    const dialog = await openResumeDialog();
    await waitFor(() => expect(screen.getByLabelText("Session name")).toHaveFocus());
    expect(dialog).toHaveAttribute("aria-modal", "true");

    fireEvent.keyDown(dialog, { key: "Escape" });

    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
  });

  it("closes on a backdrop press and on Cancel", async () => {
    await openResumeDialog();
    await act(async () => { await new Promise((r) => setTimeout(r, 0)); });
    fireEvent.pointerDown(screen.getByTestId("history-resume-overlay"));
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());

    fireEvent.click(await screen.findByRole("button", { name: /Resume/ }));
    await screen.findByRole("dialog", { name: "Resume Session" });
    fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
  });
});
