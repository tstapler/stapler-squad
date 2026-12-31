/**
 * Save-first test flow for the stdio kind (remote-command-transport Story 5.1.2): trust note, progress, the
 * structured probe report, Cancel test, and the host-key confirmation dialog.
 */
import React from "react";
import { act, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { Code, ConnectError } from "@connectrpc/connect";
import { AddRemoteForm } from "./AddRemoteForm";
import { ELAPSED_COUNTER_AFTER_MS } from "./ProbeResult";
import { useRemotesService } from "@/lib/hooks/useRemotesService";
import { useFeatureFlag } from "@/lib/contexts/FeatureFlagsContext";
import { getAuthStatus } from "@/lib/auth/passkey";

jest.mock("@/lib/hooks/useRemotesService", () => ({ useRemotesService: jest.fn() }));
jest.mock("@/lib/hooks/useSshAliasApi", () => ({ useSshAliasApi: jest.fn() }));
jest.mock("@/lib/contexts/FeatureFlagsContext", () => ({ useFeatureFlag: jest.fn() }));
jest.mock("@/lib/auth/passkey", () => ({ getAuthStatus: jest.fn() }));

const createRemote = jest.fn();
const updateRemote = jest.fn();
const testSaved = jest.fn();
const trustSaved = jest.fn();
const saved = { name: "box", kind: "stdio" };

const step = (id: string, outcome: string, cause = "") => ({ id, outcome, cause });
const reportOf = (steps: ReturnType<typeof step>[], stderrTail = "") => ({ steps, stderrTail, resolvedPath: "/usr/bin/wrapper", argvPreview: [] });

beforeAll(() => {
  jest.spyOn(console, "error").mockImplementation(() => {});
});

beforeEach(() => {
  jest.clearAllMocks();
  (useFeatureFlag as jest.Mock).mockReturnValue(true);
  (getAuthStatus as jest.Mock).mockResolvedValue({ auth_enabled: true, authenticated: true });
  createRemote.mockResolvedValue(saved);
  (useRemotesService as jest.Mock).mockReturnValue({
    createRemote,
    updateRemote,
    deleteRemote: jest.fn(),
    testRemoteConnectionSaved: testSaved,
    trustRemoteHostKeySaved: trustSaved,
  });
});

async function fillStdioForm(user: ReturnType<typeof userEvent.setup>) {
  await waitFor(() => expect(screen.getByTestId("add-remote-kind-stdio")).toBeEnabled());
  await user.click(screen.getByTestId("add-remote-kind-stdio"));
  await user.type(screen.getByTestId("add-remote-name"), "box");
  await user.click(screen.getByTestId("argv-paste-toggle"));
  await user.click(screen.getByTestId("argv-paste-input"));
  await user.paste("<wrapper> ssh --stdio {target}");
  await user.click(screen.getByTestId("argv-paste-apply"));
  await user.type(screen.getByTestId("add-remote-target"), "ws1");
  await user.type(screen.getByTestId("add-remote-env"), "A, B");
  await user.type(screen.getByTestId("add-remote-base-path"), "/srv/ws");
}

describe("AddRemoteForm stdio flow", () => {
  it("shows the inline trust note with an icon and no modal", async () => {
    const user = userEvent.setup();
    render(<AddRemoteForm onSaved={jest.fn()} onCancel={jest.fn()} />);
    await waitFor(() => expect(screen.getByTestId("add-remote-kind-stdio")).toBeEnabled());
    await user.click(screen.getByTestId("add-remote-kind-stdio"));

    const note = screen.getByTestId("trust-note");
    expect(note).toHaveTextContent(
      "Note: This command runs on this machine, as you, every time stapler-squad connects. Only enter a command you trust."
    );
    expect(note.querySelector("svg")).toHaveAttribute("aria-hidden", "true");
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
  });

  it("saves first, then renders every probe step at once with icon and text, stderr in a focusable pre, and Done", async () => {
    testSaved.mockResolvedValue({
      success: true,
      hostKeyUnknown: false,
      fingerprint: "",
      errorMessage: "",
      report: reportOf([step("wrapper_found", "pass"), step("ssh_auth", "pass"), step("approvals", "warn", "no socat")], "banner line"),
    });
    const onSaved = jest.fn();
    const user = userEvent.setup();
    render(<AddRemoteForm onSaved={onSaved} onCancel={jest.fn()} />);
    await fillStdioForm(user);
    await user.click(screen.getByTestId("add-remote-submit"));

    await waitFor(() =>
      expect(createRemote).toHaveBeenCalledWith({
        name: "box",
        host: "",
        user: "",
        port: 0,
        basePath: "/srv/ws",
        kind: "stdio",
        command: ["<wrapper>", "ssh", "--stdio", "{target}"],
        target: "ws1",
        alias: "",
        envPassthrough: ["A", "B"],
        acknowledgeTrust: true,
      })
    );
    expect(testSaved).toHaveBeenCalledWith("box", expect.objectContaining({ signal: expect.any(AbortSignal) }));
    expect(await screen.findByTestId("probe-summary")).toHaveTextContent("Connection test passed.");
    expect(screen.getByTestId("probe-step-wrapper_found")).toHaveTextContent("Command found: Passed");
    expect(screen.getByTestId("probe-step-approvals")).toHaveTextContent("Approvals: Warning. no socat");
    expect(screen.getByTestId("probe-summary")).toHaveAttribute("aria-live", "polite");
    const stderr = screen.getByLabelText(/stderr/);
    expect(stderr.tagName).toBe("PRE");
    expect(stderr).toHaveAttribute("tabindex", "0");
    expect(stderr).toHaveTextContent("banner line");

    await user.click(screen.getByTestId("add-remote-cancel"));
    expect(onSaved).toHaveBeenCalledWith(saved, { state: "connected" });
  });

  it("names the failed step in the announcement and keeps the remote saved", async () => {
    testSaved.mockResolvedValue({
      success: false,
      hostKeyUnknown: false,
      fingerprint: "",
      errorMessage: "",
      report: reportOf([step("wrapper_found", "pass"), step("stdout_clean", "fail", "wrapper printed a banner")]),
    });
    const user = userEvent.setup();
    render(<AddRemoteForm onSaved={jest.fn()} onCancel={jest.fn()} />);
    await fillStdioForm(user);
    await user.click(screen.getByTestId("add-remote-submit"));

    expect(await screen.findByTestId("probe-summary")).toHaveTextContent("Clean stdout: wrapper printed a banner");
    expect(screen.getByTestId("probe-step-stdout_clean")).toHaveTextContent("✗");
    expect(screen.getByTestId("probe-step-stdout_clean")).toHaveTextContent("Failed");
    expect(screen.getByTestId("add-remote-submit")).toHaveTextContent("Test again");
    expect(screen.getByTestId("add-remote-cancel")).toHaveTextContent("Close");
  });

  describe("while the unary RPC is in flight", () => {
    beforeEach(() => jest.useFakeTimers());
    afterEach(() => jest.useRealTimers());

    it("shows one status line, an elapsed counter only after 5 s, and no step list; Cancel aborts and keeps the remote", async () => {
      let signal: AbortSignal | undefined;
      testSaved.mockImplementation(
        (_name: string, opts: { signal: AbortSignal }) =>
          new Promise((_, reject) => {
            signal = opts.signal;
            opts.signal.addEventListener("abort", () => reject(new Error("aborted")));
          })
      );
      const onSaved = jest.fn();
      const user = userEvent.setup({ advanceTimers: jest.advanceTimersByTime });
      render(<AddRemoteForm onSaved={onSaved} onCancel={jest.fn()} />);
      await fillStdioForm(user);
      await user.click(screen.getByTestId("add-remote-submit"));

      expect(await screen.findByTestId("probe-running")).toHaveTextContent("Testing the connection…");
      expect(screen.queryByTestId("probe-elapsed")).not.toBeInTheDocument();
      expect(screen.queryByRole("list", { name: /steps/ })).not.toBeInTheDocument();

      await act(async () => {
        jest.advanceTimersByTime(ELAPSED_COUNTER_AFTER_MS + 1000);
      });
      expect(screen.getByTestId("probe-elapsed")).toHaveTextContent("6 s");

      await user.click(screen.getByTestId("probe-cancel"));

      expect(signal?.aborted).toBe(true);
      expect(await screen.findByTestId("probe-summary")).toHaveTextContent("Test cancelled. The remote is saved but not yet verified.");
      await user.click(screen.getByTestId("add-remote-cancel"));
      expect(onSaved).toHaveBeenCalledWith(saved, { state: "unverified" });
    });
  });

  it("uses the fingerprint dialog for host_key_unknown, trusts by remote name, then tests again", async () => {
    testSaved
      .mockResolvedValueOnce({
        success: false,
        hostKeyUnknown: true,
        fingerprint: "SHA256:abc",
        errorMessage: "",
        report: reportOf([step("host_key", "fail", "unknown host key")]),
      })
      .mockResolvedValueOnce({ success: true, hostKeyUnknown: false, fingerprint: "", errorMessage: "", report: reportOf([step("host_key", "pass")]) });
    trustSaved.mockResolvedValue({ success: true, errorMessage: "" });
    const user = userEvent.setup();
    render(<AddRemoteForm onSaved={jest.fn()} onCancel={jest.fn()} />);
    await fillStdioForm(user);
    await user.click(screen.getByTestId("add-remote-submit"));

    expect(await screen.findByTestId("host-key-trust-fingerprint")).toHaveTextContent("SHA256:abc");
    expect(screen.getByTestId("host-key-trust-host")).toHaveTextContent(/^ws1$/);
    await user.click(screen.getByTestId("host-key-trust-confirm"));

    await waitFor(() => expect(trustSaved).toHaveBeenCalledWith("box", "SHA256:abc"));
    await waitFor(() => expect(testSaved).toHaveBeenCalledTimes(2));
    expect(await screen.findByText("Connection test passed.")).toBeInTheDocument();
    expect(screen.queryByTestId("host-key-trust-overlay")).not.toBeInTheDocument();
  });

  it("saves without testing and reports the remote as not yet verified", async () => {
    const onSaved = jest.fn();
    const user = userEvent.setup();
    render(<AddRemoteForm onSaved={onSaved} onCancel={jest.fn()} />);
    await fillStdioForm(user);
    await user.click(screen.getByTestId("add-remote-save-untested"));

    await waitFor(() => expect(onSaved).toHaveBeenCalledWith(saved, { state: "unverified" }));
    expect(testSaved).not.toHaveBeenCalled();
  });

  it("leaves a remote saved as not yet trusted when the host key is unknown and the dialog is dismissed", async () => {
    testSaved.mockResolvedValue({ success: false, hostKeyUnknown: true, fingerprint: "SHA256:abc", errorMessage: "", report: reportOf([step("host_key", "fail")]) });
    const onSaved = jest.fn();
    const user = userEvent.setup();
    render(<AddRemoteForm onSaved={onSaved} onCancel={jest.fn()} />);
    await fillStdioForm(user);
    await user.click(screen.getByTestId("add-remote-submit"));
    await user.click(await screen.findByTestId("host-key-trust-cancel"));
    await user.click(screen.getByTestId("add-remote-cancel"));

    expect(onSaved).toHaveBeenCalledWith(saved, { state: "needs-trust", fingerprint: "SHA256:abc", justSaved: true });
  });

  describe("editing a saved remote", () => {
    const existing = {
      name: "box",
      kind: "stdio",
      command: ["<wrapper>", "ssh", "--stdio", "{target}"],
      target: "ws1",
      envPassthrough: ["A"],
      basePath: "/srv/ws",
    };

    it("shows the kind read-only with the delete-and-add text and updates instead of creating", async () => {
      updateRemote.mockResolvedValue(existing);
      testSaved.mockResolvedValue({ success: true, hostKeyUnknown: false, fingerprint: "", errorMessage: "", report: reportOf([step("wrapper_found", "pass")]) });
      const user = userEvent.setup();
      render(<AddRemoteForm editing={existing as never} onSaved={jest.fn()} onCancel={jest.fn()} />);

      expect(screen.queryByTestId("add-remote-kind")).not.toBeInTheDocument();
      expect(screen.getByTestId("add-remote-kind-readonly")).toHaveTextContent("To change how this remote connects, delete it and add it again.");
      expect(screen.getByTestId("add-remote-name")).toBeDisabled();
      expect(screen.getByTestId("argv-input-2")).toHaveValue("--stdio");

      await user.click(screen.getByTestId("add-remote-submit"));

      await waitFor(() => expect(updateRemote).toHaveBeenCalledWith(expect.objectContaining({ name: "box", kind: "stdio", target: "ws1", envPassthrough: ["A"] })));
      expect(createRemote).not.toHaveBeenCalled();
      expect(await screen.findByText("Connection test passed.")).toBeInTheDocument();
    });

    it("maps the server's kind-change InvalidArgument to the same text", async () => {
      updateRemote.mockRejectedValue(new ConnectError("kind cannot be changed; delete the remote and add it again", Code.InvalidArgument));
      const user = userEvent.setup();
      render(<AddRemoteForm editing={existing as never} onSaved={jest.fn()} onCancel={jest.fn()} />);
      await user.click(screen.getByTestId("add-remote-submit"));

      expect(await screen.findByTestId("add-remote-error")).toHaveTextContent("To change how this remote connects, delete it and add it again.");
    });
  });
});
