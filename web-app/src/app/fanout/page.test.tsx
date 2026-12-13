import React from "react";
import { render, screen, fireEvent, act } from "@testing-library/react";
import { create } from "@bufbuild/protobuf";
import { SessionSchema, SessionStatus } from "@/gen/session/v1/types_pb";
import FanoutRoute from "./page";

const listFanoutMembers = jest.fn();
const pickFanoutWinner = jest.fn();

jest.mock("@/lib/hooks/useFanoutService", () => ({
  listFanoutMembers: (...args: unknown[]) => listFanoutMembers(...args),
  pickFanoutWinner: (...args: unknown[]) => pickFanoutWinner(...args),
}));
jest.mock("@/lib/nav", () => ({
  ...jest.requireActual("@/lib/nav/impl.memory"),
  useSearchParams: () => new URLSearchParams("groupId=g1"),
}));
jest.mock("@/lib/analytics/usePageView", () => ({ usePageView: () => {} }));
jest.mock("@/lib/contexts/SessionVcsContext", () => ({
  SessionVcsProvider: ({ children }: { children: React.ReactNode }) => <>{children}</>,
}));
jest.mock("@/components/sessions/DiffViewer", () => ({ DiffViewer: () => null }));

const member = create(SessionSchema, { id: "s1", title: "variant 1", status: SessionStatus.PAUSED });

async function pickFirst() {
  render(<FanoutRoute />);
  await act(async () => {});
  fireEvent.click(screen.getByTestId("fanout-pick-s1"));
  await act(async () => {
    fireEvent.click(screen.getByTestId("fanout-confirm-s1"));
  });
}

const poll = () =>
  act(async () => {
    await jest.advanceTimersByTimeAsync(5000);
  });

describe("fan-out compare page errors", () => {
  beforeEach(() => {
    jest.useFakeTimers();
    listFanoutMembers.mockReset().mockResolvedValue([member]);
    pickFanoutWinner.mockReset();
  });
  afterEach(() => jest.useRealTimers());

  it("keeps a pick-winner error across successful polls", async () => {
    pickFanoutWinner.mockRejectedValue(new Error("merge conflict"));
    await pickFirst();
    expect(screen.getByTestId("fanout-error")).toHaveTextContent("merge conflict");

    await poll();
    await poll();

    expect(screen.getByTestId("fanout-error")).toHaveTextContent("merge conflict");
  });

  it("clears a poll error once a later poll succeeds", async () => {
    listFanoutMembers.mockRejectedValueOnce(new Error("server unavailable"));
    render(<FanoutRoute />);
    await act(async () => {});
    expect(screen.getByTestId("fanout-error")).toHaveTextContent("server unavailable");

    await poll();

    expect(screen.queryByTestId("fanout-error")).not.toBeInTheDocument();
  });
});
