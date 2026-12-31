/**
 * Remotes list states for command-bearing remotes (remote-command-transport Story 5.1.3).
 */
import React from "react";
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import RemotesPage from "./page";
import { useRemotesService } from "@/lib/hooks/useRemotesService";
import { useFeatureFlag } from "@/lib/contexts/FeatureFlagsContext";
import { getAuthStatus } from "@/lib/auth/passkey";

jest.mock("@/lib/hooks/useRemotesService", () => ({ useRemotesService: jest.fn() }));
jest.mock("@/lib/hooks/useSshAliasApi", () => ({ useSshAliasApi: jest.fn() }));
jest.mock("@/lib/contexts/FeatureFlagsContext", () => ({ useFeatureFlag: jest.fn() }));
jest.mock("@/lib/auth/passkey", () => ({ getAuthStatus: jest.fn() }));
jest.mock("@/components/analytics/PageViewTracker", () => ({ PageViewTracker: () => null }));

const listRemotes = jest.fn();
const testSaved = jest.fn();
const trustSaved = jest.fn();

const stdioRemote = (overrides: object = {}) => ({
  name: "box",
  kind: "stdio",
  host: "",
  user: "",
  port: 0,
  basePath: "/srv/ws",
  target: "ws1",
  command: ["<wrapper>", "ssh", "--stdio", "{target}"],
  envPassthrough: [],
  commandRedacted: false,
  ...overrides,
});

function setup(opts: { remotes: object[]; flag?: boolean; auth?: { auth_enabled: boolean; authenticated: boolean } }) {
  (useFeatureFlag as jest.Mock).mockReturnValue(opts.flag ?? true);
  (getAuthStatus as jest.Mock).mockResolvedValue(opts.auth ?? { auth_enabled: true, authenticated: true });
  listRemotes.mockResolvedValue(opts.remotes);
  (useRemotesService as jest.Mock).mockReturnValue({
    listRemotes,
    deleteRemote: jest.fn(),
    testRemoteConnectionSaved: testSaved,
    trustRemoteHostKeySaved: trustSaved,
  });
  return render(<RemotesPage />);
}

beforeAll(() => {
  jest.spyOn(console, "error").mockImplementation(() => {});
});

beforeEach(() => jest.clearAllMocks());

describe("Remotes page, command-bearing rows", () => {
  it("shows the kind badge and, before any test, 'Saved, not yet verified' with Edit, Test and Delete", async () => {
    setup({ remotes: [stdioRemote()] });

    expect(await screen.findByTestId("remote-kind-box")).toHaveTextContent("SSH via command");
    expect(screen.getByTestId("remote-status-box")).toHaveTextContent("Saved, not yet verified");
    expect(screen.getByTestId("remote-edit-box")).toBeInTheDocument();
    expect(screen.getByTestId("remote-test-box")).toBeInTheDocument();
    expect(screen.getByTestId("remote-delete-box")).toBeInTheDocument();
  });

  it("labels a row Disabled with the reason when the flag is off and hides Test and Edit", async () => {
    setup({ remotes: [stdioRemote()], flag: false });

    expect(await screen.findByTestId("remote-disabled-box")).toHaveTextContent(/^Disabled\..*ssh_command_remotes/);
    expect(screen.queryByTestId("remote-test-box")).not.toBeInTheDocument();
    expect(screen.queryByTestId("remote-edit-box")).not.toBeInTheDocument();
  });

  it.each([
    [true, "Command hidden. Sign in to view it."],
    [false, "Command hidden. Turn on authentication (`require_local_auth`) or use the `:8444` listener to view it."],
  ])("redacted command with auth_enabled=%s explains how to view it and hides Edit and Test", async (authEnabled, text) => {
    setup({ remotes: [stdioRemote({ command: [], commandRedacted: true })], auth: { auth_enabled: authEnabled, authenticated: false } });

    await waitFor(() => expect(screen.getByTestId("remote-redacted-box")).toHaveTextContent(text));
    expect(screen.queryByTestId("remote-test-box")).not.toBeInTheDocument();
    expect(screen.queryByTestId("remote-edit-box")).not.toBeInTheDocument();
    expect(screen.getByTestId("remote-delete-box")).toBeInTheDocument();
  });

  it("shows Needs trust after a test finds an unknown host key, and Trust runs the dialog then re-tests", async () => {
    testSaved
      .mockResolvedValueOnce({ success: false, hostKeyUnknown: true, fingerprint: "SHA256:abc", errorMessage: "" })
      .mockResolvedValueOnce({ success: true, hostKeyUnknown: false, fingerprint: "", errorMessage: "" });
    trustSaved.mockResolvedValue({ success: true, errorMessage: "" });
    const user = userEvent.setup();
    setup({ remotes: [stdioRemote()] });

    await user.click(await screen.findByTestId("remote-test-box"));
    await waitFor(() => expect(screen.getByTestId("remote-status-box")).toHaveTextContent("Needs trust"));

    await user.click(screen.getByTestId("remote-trust-box"));
    expect(screen.getByTestId("host-key-trust-fingerprint")).toHaveTextContent("SHA256:abc");
    await user.click(screen.getByTestId("host-key-trust-confirm"));

    await waitFor(() => expect(trustSaved).toHaveBeenCalledWith("box", "SHA256:abc"));
    await waitFor(() => expect(screen.getByTestId("remote-status-box")).toHaveTextContent("Connected"));
  });

  it("offers the remote trust command instead of a Trust button when the caller cannot manage command remotes", async () => {
    testSaved.mockResolvedValue({ success: false, hostKeyUnknown: true, fingerprint: "SHA256:abc", errorMessage: "" });
    const user = userEvent.setup();
    setup({ remotes: [stdioRemote()], auth: { auth_enabled: false, authenticated: false } });

    await user.click(await screen.findByTestId("remote-test-box"));

    expect(await screen.findByTestId("remote-trust-hint-box")).toHaveTextContent("stapler-squad remote trust box");
    expect(screen.queryByTestId("remote-trust-box")).not.toBeInTheDocument();
  });

  it("opens the form in edit mode with the kind read-only", async () => {
    const user = userEvent.setup();
    setup({ remotes: [stdioRemote()] });

    await user.click(await screen.findByTestId("remote-edit-box"));

    expect(screen.getByTestId("add-remote-kind-readonly")).toHaveTextContent("delete it and add it again");
  });

  it("shows a failed status on a command remote row when the test RPC throws", async () => {
    testSaved.mockRejectedValue(new Error("network down"));
    const user = userEvent.setup();
    setup({ remotes: [stdioRemote()] });

    await user.click(await screen.findByTestId("remote-test-box"));

    await waitFor(() => expect(screen.getByTestId("remote-status-box")).toHaveTextContent("network down"));
  });
});
