import React from "react";
import { render, screen, waitFor, fireEvent } from "@testing-library/react";
import { Code, ConnectError } from "@connectrpc/connect";
import { SessionMovePanel } from "./SessionMovePanel";

const mockClient = {
  listSessionMoves: jest.fn(),
  checkSessionMove: jest.fn(),
  startSessionMove: jest.fn(),
  cancelSessionMove: jest.fn(),
};

jest.mock("@connectrpc/connect", () => ({
  ...jest.requireActual("@connectrpc/connect"),
  createClient: jest.fn(() => mockClient),
}));

jest.mock("@/lib/api/transport", () => ({
  getConnectTransport: jest.fn(() => ({})),
}));

const move = {
  moveId: "m1",
  sessionUuid: "u1",
  role: "source",
  peerHostId: "host-b",
  phase: "quiescing",
  transcriptMode: "resumed",
};

beforeEach(() => {
  jest.clearAllMocks();
  mockClient.listSessionMoves.mockResolvedValue({ moves: [] });
});

function fill(uuid: string, host: string) {
  fireEvent.change(screen.getByTestId("session-move-uuid"), { target: { value: uuid } });
  fireEvent.change(screen.getByTestId("session-move-host"), { target: { value: host } });
}

describe("SessionMovePanel", () => {
  it("disables Check and Move until both ids are filled", async () => {
    render(<SessionMovePanel />);
    await waitFor(() => expect(mockClient.listSessionMoves).toHaveBeenCalled());
    expect(screen.getByTestId("session-move-check")).toBeDisabled();
    expect(screen.getByTestId("session-move-start")).toBeDisabled();
    fill("u1", "host-b");
    expect(screen.getByTestId("session-move-check")).not.toBeDisabled();
    expect(screen.getByTestId("session-move-start")).not.toBeDisabled();
  });

  it("shows the preflight checks with their fix hints and starts nothing", async () => {
    mockClient.checkSessionMove.mockResolvedValue({ ok: false, checks: [{ id: "repo_known", status: "fail", fixHint: "clone o/r first" }] });
    render(<SessionMovePanel />);
    fill("u1", "host-b");
    fireEvent.click(screen.getByTestId("session-move-check"));
    await waitFor(() => expect(screen.getByTestId("session-move-checks")).toHaveTextContent("repo_known: fail (clone o/r first)"));
    expect(mockClient.startSessionMove).not.toHaveBeenCalled();
  });

  it("starts a move with the interrupt choice and lists it", async () => {
    mockClient.startSessionMove.mockResolvedValue(move);
    mockClient.listSessionMoves.mockResolvedValueOnce({ moves: [] }).mockResolvedValue({ moves: [move] });
    render(<SessionMovePanel />);
    fill(" u1 ", " host-b ");
    fireEvent.click(screen.getByTestId("session-move-interrupt"));
    fireEvent.click(screen.getByTestId("session-move-start"));
    await waitFor(() => expect(screen.getByTestId("session-move-list")).toHaveTextContent("u1 (source) → host-b: quiescing, conversation resumed"));
    expect(mockClient.startSessionMove).toHaveBeenCalledWith({ sessionUuid: "u1", targetHostId: "host-b", interrupt: true });
  });

  it("cancels a listed move", async () => {
    mockClient.listSessionMoves.mockResolvedValue({ moves: [move] });
    mockClient.cancelSessionMove.mockResolvedValue(move);
    render(<SessionMovePanel />);
    fireEvent.click(await screen.findByLabelText("Cancel move m1"));
    await waitFor(() => expect(mockClient.cancelSessionMove).toHaveBeenCalledWith({ moveId: "m1" }));
  });

  it("explains the flags when the server answers FailedPrecondition", async () => {
    mockClient.listSessionMoves.mockRejectedValue(new ConnectError("off", Code.FailedPrecondition));
    render(<SessionMovePanel />);
    await waitFor(() => expect(screen.getByRole("alert")).toHaveTextContent("turn on session_move and peer_write_channel".replace("turn", "Turn")));
  });
});
