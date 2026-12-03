/**
 * @jest-environment-options {"url": "https://app.example.test/account"}
 */
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { PasskeyHttpError, listCredentials, registerPasskey, revokeCredential, type CredentialInfo } from "@/lib/auth/passkey";
import type { AuthContextValue } from "@/lib/contexts/AuthContext";
import { makeAuthContextValue } from "@/test-utils/authContextMock";
import AccountPage from "../page";

let mockAuth: AuthContextValue;
const mockReplace = jest.fn();

jest.mock("@/lib/nav", () => ({ useRouter: () => ({ replace: mockReplace }) }));
jest.mock("@/lib/analytics/usePageView", () => ({ usePageView: () => {} }));
jest.mock("@/lib/contexts/AuthContext", () => ({ useAuth: () => mockAuth }));
jest.mock("@/lib/auth/passkey", () => ({
  ...jest.requireActual("@/lib/auth/passkey"),
  generateInvite: jest.fn(),
  listCredentials: jest.fn(),
  revokeCredential: jest.fn(),
  registerPasskey: jest.fn(),
}));
jest.mock("../account.css", () => new Proxy({}, { get: (_t, p) => (typeof p === "string" ? p : "") }));

const list = listCredentials as jest.MockedFunction<typeof listCredentials>;
const revoke = revokeCredential as jest.MockedFunction<typeof revokeCredential>;
const register = registerPasskey as jest.MockedFunction<typeof registerPasskey>;

const cred = (id: string, rp_id?: string): CredentialInfo => ({
  id,
  display_name: `key-${id}`,
  created_at: "2026-01-01T00:00:00Z",
  last_used_at: null,
  sign_count: 0,
  rp_id,
});

function signedIn(loginMethods: AuthContextValue["loginMethods"]) {
  mockAuth = makeAuthContextValue({ authEnabled: true, authenticated: true, method: "local_code", loginMethods });
}

beforeEach(() => {
  jest.resetAllMocks();
  mockReplace.mockReset();
  Object.defineProperty(window, "isSecureContext", { value: true, configurable: true });
  Object.defineProperty(window, "PublicKeyCredential", { value: class {}, configurable: true });
  list.mockResolvedValue([]);
  signedIn(["local_code", "passkey"]);
});

const addButton = () => screen.findByRole("button", { name: "Add a passkey for app.example.test" });
const namedError = (name: string) => Object.assign(new Error(name), { name });

describe("account page, add a passkey for this address", () => {
  it("AccountPage_should_ShowAddButton_When_PasskeyAndLocalCodeOffered", async () => {
    render(<AccountPage />);
    expect(await addButton()).toBeInTheDocument();
  });

  it("AccountPage_should_HideAddButton_When_PasskeyNotOffered", async () => {
    signedIn(["local_code"]);
    render(<AccountPage />);
    await screen.findByText("No passkeys registered.");
    expect(screen.queryByRole("button", { name: /Add a passkey for/ })).toBeNull();
  });

  it("AccountPage_should_NameOriginAndConsequence_When_DialogOpens", async () => {
    render(<AccountPage />);
    await userEvent.click(await addButton());

    const dialog = await screen.findByRole("dialog");
    expect(dialog).toHaveTextContent("works only at app.example.test");
    expect(dialog).toHaveTextContent("as long as you keep it");
    expect(dialog).toHaveTextContent("remove it from this page");
  });

  it("AccountPage_should_ShowCancelledWithoutAlert_When_NotAllowedError", async () => {
    register.mockRejectedValue(namedError("NotAllowedError"));
    render(<AccountPage />);
    await userEvent.click(await addButton());
    await userEvent.click(await screen.findByRole("button", { name: "Add passkey" }));

    expect(await screen.findByText("Cancelled, try again")).toBeInTheDocument();
    expect(screen.queryByRole("alert")).toBeNull();
  });

  it("AccountPage_should_ExplainSecurityError_When_BrowserRejectsSiteName", async () => {
    register.mockRejectedValue(namedError("SecurityError"));
    render(<AccountPage />);
    await userEvent.click(await addButton());
    await userEvent.click(await screen.findByRole("button", { name: "Add passkey" }));

    expect(await screen.findByRole("alert")).toHaveTextContent("This address cannot use passkeys (the browser rejected the site name)");
  });

  it("AccountPage_should_ExplainOrigin_When_ServerRejectsOrigin", async () => {
    register.mockRejectedValue(new Error("finish registration failed: registration failed: Error validating origin"));
    render(<AccountPage />);
    await userEvent.click(await addButton());
    await userEvent.click(await screen.findByRole("button", { name: "Add passkey" }));

    expect(await screen.findByRole("alert")).toHaveTextContent("This origin is not enabled for passkeys");
  });

  it("AccountPage_should_ReloadListAndAnnounce_When_RegistrationSucceeds", async () => {
    register.mockResolvedValue(undefined);
    render(<AccountPage />);
    await userEvent.click(await addButton());
    await userEvent.click(await screen.findByRole("button", { name: "Add passkey" }));

    await waitFor(() => expect(list).toHaveBeenCalledTimes(2));
    expect(screen.getByText("Passkey added for app.example.test.")).toBeInTheDocument();
    expect(screen.queryByRole("dialog")).toBeNull();
  });

  it("AccountPage_should_HideCeremonyAndExplain_When_NotCapable", async () => {
    Object.defineProperty(window, "isSecureContext", { value: false, configurable: true });
    render(<AccountPage />);

    expect(await screen.findByText("Passkeys need HTTPS and a passkey-capable browser")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /Add a passkey for/ })).toBeNull();
  });
});

describe("account page, per-origin credential list", () => {
  it("AccountPage_should_LabelAddressAndKeepOthers_When_OneCredentialRemoved", async () => {
    list.mockResolvedValueOnce([cred("c1", "app.example.test"), cred("c2")]).mockResolvedValue([cred("c2")]);
    revoke.mockResolvedValue({ ok: true, last_credential: false });
    render(<AccountPage />);

    const labels = await screen.findAllByTestId("credential-address");
    expect(labels.map((l) => l.textContent)).toEqual(["app.example.test", "Older passkey (address not recorded)"]);

    await userEvent.click(screen.getAllByRole("button", { name: "Revoke" })[0]);
    await userEvent.click(within_dialog("Revoke"));

    await waitFor(() => expect(screen.getAllByTestId("credential-address")).toHaveLength(1));
    expect(screen.getByTestId("credential-address")).toHaveTextContent("Older passkey");
    expect(screen.getByText("Passkey removed.")).toBeInTheDocument();
    expect(mockReplace).not.toHaveBeenCalled();
  });

  it("AccountPage_should_ShowEmptyStateWithoutList_When_NoCredentials", async () => {
    render(<AccountPage />);

    expect(await screen.findByText("No passkeys yet. Add one for this address above.")).toBeInTheDocument();
    expect(screen.queryByTestId("credential-address")).toBeNull();
  });

  it("AccountPage_should_ShowRemovingAndSendOneRequest_When_ConfirmActivatedTwice", async () => {
    list.mockResolvedValue([cred("c1", "app.example.test"), cred("c2")]);
    let finish: (v: { ok: boolean; last_credential: boolean }) => void = () => {};
    revoke.mockReturnValue(new Promise((resolve) => (finish = resolve)));
    render(<AccountPage />);

    await userEvent.click((await screen.findAllByRole("button", { name: "Revoke" }))[0]);
    const confirm = within_dialog("Revoke");
    await userEvent.click(confirm);
    await userEvent.click(confirm);

    expect(await screen.findByRole("button", { name: "Removing..." })).toHaveAttribute("aria-disabled", "true");
    expect(revoke).toHaveBeenCalledTimes(1);
    expect(screen.getAllByTestId("credential-address")).toHaveLength(2);
    finish({ ok: true, last_credential: false });
    await waitFor(() => expect(screen.getByText("Passkey removed.")).toBeInTheDocument());
  });

  it("AccountPage_should_KeepRowAndAlert_When_RemoveFails", async () => {
    list.mockResolvedValue([cred("c1", "app.example.test"), cred("c2")]);
    revoke.mockRejectedValue(new Error("boom"));
    render(<AccountPage />);

    await userEvent.click((await screen.findAllByRole("button", { name: "Revoke" }))[0]);
    await userEvent.click(within_dialog("Revoke"));

    expect(await screen.findByRole("alert")).toHaveTextContent("Couldn't remove the passkey. Try again.");
    expect(screen.getAllByTestId("credential-address")).toHaveLength(2);
    expect(within_dialog("Revoke")).toHaveAttribute("aria-disabled", "false");
  });

  it("AccountPage_should_MentionCommandRecovery_When_LastPasskeyRemoved", async () => {
    list.mockResolvedValue([cred("c1", "app.example.test")]);
    render(<AccountPage />);

    await userEvent.click(await screen.findByRole("button", { name: "Revoke" }));

    const dialog = await screen.findByRole("heading", { name: "Revoke passkey?" });
    expect(dialog.parentElement).toHaveTextContent("Removing it ends all sessions. You can sign in again with the sign-in command.");
  });
});

describe("account page, dialog accessibility and revoke feedback", () => {
  it("AccountPage_should_CloseAndReturnFocusToOpener_When_EscapePressed", async () => {
    render(<AccountPage />);
    const opener = await addButton();
    await userEvent.click(opener);
    expect(await screen.findByRole("dialog")).toHaveAttribute("aria-labelledby", "add-proxy-passkey-title");

    await userEvent.keyboard("{Escape}");

    expect(screen.queryByRole("dialog")).toBeNull();
    expect(opener).toHaveFocus();
  });

  it("AccountPage_should_StayOpen_When_EscapePressedMidRequest", async () => {
    register.mockReturnValue(new Promise(() => {}));
    render(<AccountPage />);
    await userEvent.click(await addButton());
    await userEvent.click(await screen.findByRole("button", { name: "Add passkey" }));

    await userEvent.keyboard("{Escape}");

    expect(screen.getByRole("dialog")).toBeInTheDocument();
  });

  it("AccountPage_should_ShowServerText_When_RevokeFailsWithDetail", async () => {
    list.mockResolvedValue([cred("c1", "app.example.test"), cred("c2", "app.example.test")]);
    revoke.mockRejectedValue(new PasskeyHttpError(404, "revoke credential failed: credential not found", "credential not found"));
    render(<AccountPage />);

    await userEvent.click((await screen.findAllByRole("button", { name: "Revoke" }))[0]);
    await userEvent.click(within_dialog("Revoke"));

    expect(await screen.findByRole("alert")).toHaveTextContent("credential not found");
  });

  it("AccountPage_should_ClearRemovedNotice_When_PasskeyLaterAdded", async () => {
    list.mockResolvedValue([cred("c1", "app.example.test"), cred("c2", "app.example.test")]);
    revoke.mockResolvedValue({ ok: true, last_credential: false });
    register.mockResolvedValue(undefined);
    render(<AccountPage />);

    await userEvent.click((await screen.findAllByRole("button", { name: "Revoke" }))[0]);
    await userEvent.click(within_dialog("Revoke"));
    expect(await screen.findByText("Passkey removed.")).toBeInTheDocument();

    await userEvent.click(await addButton());
    await userEvent.click(await screen.findByRole("button", { name: "Add passkey" }));

    await screen.findByText("Passkey added for app.example.test.");
    expect(screen.queryByText("Passkey removed.")).toBeNull();
  });

  it("AccountPage_should_DisableRevoke_When_PasskeyBelongsToAnotherAddress", async () => {
    list.mockResolvedValue([cred("c1", "app.example.test"), cred("c2", "other.example.test")]);
    render(<AccountPage />);

    const buttons = await screen.findAllByRole("button", { name: "Revoke" });
    expect(buttons[0]).toBeEnabled();
    expect(buttons[1]).toBeDisabled();
    expect(buttons[1]).toHaveAttribute("title", "Remove it while signed in at other.example.test");
  });

  it("AccountPage_should_LabelConfirmRevoke_When_LastPasskeyAndCommandAvailable", async () => {
    list.mockResolvedValue([cred("c1", "app.example.test")]);
    render(<AccountPage />);

    await userEvent.click(await screen.findByRole("button", { name: "Revoke" }));

    expect(within_dialog("Revoke")).toHaveTextContent(/^Revoke$/);
  });
});

/** The confirm button inside the revoke dialog (the row button has the same name). */
function within_dialog(name: string): HTMLElement {
  const heading = screen.getByRole("heading", { name: "Revoke passkey?" });
  const buttons = Array.from(heading.parentElement?.querySelectorAll("button") ?? []);
  const match = buttons.find((b) => b.textContent === name || b.textContent === "Removing...");
  if (!match) throw new Error(`no ${name} button in the dialog`);
  return match;
}
