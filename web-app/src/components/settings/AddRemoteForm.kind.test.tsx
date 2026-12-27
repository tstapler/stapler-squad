/**
 * Kind selector and stdio fields of AddRemoteForm (remote-command-transport Story 5.1.1). The direct-SSH flow is
 * covered, unchanged, by AddRemoteForm.test.tsx.
 */
import React from "react";
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { AddRemoteForm } from "./AddRemoteForm";
import { useRemotesService } from "@/lib/hooks/useRemotesService";
import { useFeatureFlag } from "@/lib/contexts/FeatureFlagsContext";
import { getAuthStatus } from "@/lib/auth/passkey";

jest.mock("@/lib/hooks/useRemotesService", () => ({ useRemotesService: jest.fn() }));
jest.mock("@/lib/hooks/useSshAliasApi", () => ({ useSshAliasApi: jest.fn() }));
jest.mock("@/lib/contexts/FeatureFlagsContext", () => ({ useFeatureFlag: jest.fn() }));
jest.mock("@/lib/auth/passkey", () => ({ getAuthStatus: jest.fn() }));

const mockFlag = useFeatureFlag as jest.Mock;
const mockAuth = getAuthStatus as jest.Mock;

beforeAll(() => {
  jest.spyOn(console, "error").mockImplementation(() => {});
});

beforeEach(() => {
  jest.clearAllMocks();
  mockFlag.mockReturnValue(true);
  mockAuth.mockResolvedValue({ auth_enabled: true, authenticated: true });
  (useRemotesService as jest.Mock).mockReturnValue({ createRemote: jest.fn(), deleteRemote: jest.fn() });
});

describe("AddRemoteForm kind selector", () => {
  it("shows only the direct fields, with no radios, when the flag is off", () => {
    mockFlag.mockReturnValue(false);
    render(<AddRemoteForm onSaved={jest.fn()} onCancel={jest.fn()} />);

    expect(screen.queryByTestId("add-remote-kind")).not.toBeInTheDocument();
    expect(screen.getByTestId("add-remote-host")).toBeInTheDocument();
    expect(mockAuth).not.toHaveBeenCalled();
  });

  it("enables the stdio radio for a signed-in caller and swaps in the command fields", async () => {
    const user = userEvent.setup();
    render(<AddRemoteForm onSaved={jest.fn()} onCancel={jest.fn()} />);

    const radio = screen.getByTestId("add-remote-kind-stdio");
    await waitFor(() => expect(radio).toBeEnabled());
    expect(screen.getByTestId("add-remote-kind-ssh")).toBeChecked();

    await user.click(radio);

    expect(screen.queryByTestId("add-remote-host")).not.toBeInTheDocument();
    expect(screen.getByTestId("argv-editor")).toBeInTheDocument();
    expect(screen.getByTestId("add-remote-target")).toBeInTheDocument();
    expect(screen.getByTestId("add-remote-env")).toBeInTheDocument();
  });

  it("disables the stdio radio with the sign-in reason when auth is on and the caller is anonymous", async () => {
    mockAuth.mockResolvedValue({ auth_enabled: true, authenticated: false });
    render(<AddRemoteForm onSaved={jest.fn()} onCancel={jest.fn()} />);

    const reason = await screen.findByText(/Sign in to add a remote/);
    expect(screen.getByTestId("add-remote-kind-stdio")).toBeDisabled();
    expect(screen.getByTestId("add-remote-kind-stdio")).toHaveAccessibleDescription(reason.textContent ?? "");
  });

  it("disables the stdio radio with the config.json and remote trust reason when auth is off", async () => {
    mockAuth.mockResolvedValue({ auth_enabled: false, authenticated: false });
    render(<AddRemoteForm onSaved={jest.fn()} onCancel={jest.fn()} />);

    const reason = await screen.findByTestId("add-remote-kind-stdio-reason");
    await waitFor(() => expect(reason).toHaveTextContent("config.json"));
    expect(reason).toHaveTextContent("stapler-squad remote trust <name>");
    expect(screen.getByTestId("add-remote-kind-stdio")).toBeDisabled();
  });

  it("keeps submit disabled while the argv has a field with whitespace", async () => {
    const user = userEvent.setup();
    render(<AddRemoteForm onSaved={jest.fn()} onCancel={jest.fn()} />);
    await waitFor(() => expect(screen.getByTestId("add-remote-kind-stdio")).toBeEnabled());
    await user.click(screen.getByTestId("add-remote-kind-stdio"));

    await user.type(screen.getByTestId("add-remote-name"), "box");
    await user.type(screen.getByTestId("argv-input-0"), "a b");
    await user.type(screen.getByTestId("add-remote-target"), "ws1");
    await user.type(screen.getByTestId("add-remote-base-path"), "/srv/ws");

    expect(screen.getByTestId("argv-input-0")).toHaveAttribute("aria-invalid", "true");
    expect(screen.getByTestId("add-remote-submit")).toBeDisabled();
  });

  it("explains why submit is disabled, tied to the button with aria-describedby", async () => {
    const user = userEvent.setup();
    render(<AddRemoteForm onSaved={jest.fn()} onCancel={jest.fn()} />);
    await waitFor(() => expect(screen.getByTestId("add-remote-kind-stdio")).toBeEnabled());
    await user.click(screen.getByTestId("add-remote-kind-stdio"));

    const submit = screen.getByTestId("add-remote-submit");
    expect(submit).toBeDisabled();
    expect(submit).toHaveAccessibleDescription(/Enter a name/);

    await user.type(screen.getByTestId("add-remote-name"), "box");
    expect(submit).toHaveAccessibleDescription(/Argument 1/);
  });

  it("reports the workspace and environment errors politely while typing", async () => {
    const user = userEvent.setup();
    render(<AddRemoteForm onSaved={jest.fn()} onCancel={jest.fn()} />);
    await waitFor(() => expect(screen.getByTestId("add-remote-kind-stdio")).toBeEnabled());
    await user.click(screen.getByTestId("add-remote-kind-stdio"));

    await user.type(screen.getByTestId("add-remote-target"), "bad target!");
    await user.type(screen.getByTestId("add-remote-env"), "A=1");

    expect(screen.queryByRole("alert")).not.toBeInTheDocument();
    const statuses = screen.getAllByRole("status").map((el) => el.textContent);
    expect(statuses).toEqual(expect.arrayContaining([expect.stringMatching(/Use letters/), expect.stringMatching(/not a valid variable name/)]));
    expect(screen.getByTestId("add-remote-target")).toHaveAccessibleDescription(/\S/);
    expect(screen.getByTestId("add-remote-env")).toHaveAccessibleDescription(/\S/);
  });
});
