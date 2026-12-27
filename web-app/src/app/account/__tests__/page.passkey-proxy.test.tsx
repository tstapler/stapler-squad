/**
 * @jest-environment-options {"url": "https://app.example.test/account"}
 */
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import {
  PasskeyHttpError,
  generateInvite,
  listCredentials,
  registerPasskey,
  revokeCredential,
  type CredentialInfo,
  type InviteResponse,
} from "@/lib/auth/passkey";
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

const invite = generateInvite as jest.MockedFunction<typeof generateInvite>;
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

function signedIn(loginMethods: AuthContextValue["loginMethods"], passkeyRpId: string | null = "app.example.test") {
  mockAuth = makeAuthContextValue({ authEnabled: true, authenticated: true, method: "local_code", loginMethods, passkeyRpId: passkeyRpId ?? undefined });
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

  it("AccountPage_should_HideAddButton_When_NoProxyAddressInStatus", async () => {
    signedIn(["local_code", "passkey"], null);
    render(<AccountPage />);
    await screen.findByText("No passkeys registered.");
    expect(screen.queryByRole("button", { name: /Add a passkey for/ })).toBeNull();
  });

  it("AccountPage_should_NameTheStatusAddress_When_AddressBarDiffers", async () => {
    signedIn(["local_code", "passkey"], "other.example.test");
    render(<AccountPage />);
    expect(await screen.findByRole("button", { name: "Add a passkey for other.example.test" })).toBeInTheDocument();
  });

  it("AccountPage_should_HideAddButton_When_PasskeyNotOffered", async () => {
    signedIn(["local_code"], null);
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
    list.mockResolvedValueOnce([cred("c1", "app.example.test"), cred("c2", "app.example.test")]).mockResolvedValue([cred("c2", "app.example.test")]);
    revoke.mockResolvedValue({ ok: true, last_credential: false });
    render(<AccountPage />);

    const labels = await screen.findAllByTestId("credential-address");
    expect(labels.map((l) => l.textContent)).toEqual(["app.example.test", "app.example.test"]);

    await userEvent.click(screen.getAllByRole("button", { name: "Revoke" })[0]);
    await userEvent.click(within_dialog("Revoke"));

    await waitFor(() => expect(screen.getAllByTestId("credential-address")).toHaveLength(1));
    expect(screen.getByTestId("credential-address")).toHaveTextContent("app.example.test");
    expect(screen.getByText("Passkey removed.")).toBeInTheDocument();
    expect(mockReplace).not.toHaveBeenCalled();
  });

  it("AccountPage_should_ShowEmptyStateWithoutList_When_NoCredentials", async () => {
    render(<AccountPage />);

    expect(await screen.findByText("No passkeys yet. Add one for this address above.")).toBeInTheDocument();
    expect(screen.queryByTestId("credential-address")).toBeNull();
  });

  it("AccountPage_should_ShowRemovingAndSendOneRequest_When_ConfirmActivatedTwice", async () => {
    list.mockResolvedValue([cred("c1", "app.example.test"), cred("c2", "app.example.test")]);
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
    list.mockResolvedValue([cred("c1", "app.example.test"), cred("c2", "app.example.test")]);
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
    expect(dialog.parentElement).toHaveTextContent(
      "This is your last passkey for app.example.test. Removing it ends your sessions at this address only. You can sign in again with the sign-in command.",
    );
  });
});

describe("account page, dialog accessibility and revoke feedback", () => {
  it("AccountPage_should_CloseAndReturnFocusToOpener_When_EscapePressed", async () => {
    render(<AccountPage />);
    const opener = await addButton();
    await userEvent.click(opener);
    expect(await screen.findByRole("dialog", { name: /^Add a passkey for/ })).toBeInTheDocument();

    await userEvent.keyboard("{Escape}");

    expect(screen.queryByRole("dialog")).toBeNull();
    await waitFor(() => expect(opener).toHaveFocus());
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

  it("AccountPage_should_EnableEveryRevoke_When_ServerListsOnlyThisAddress", async () => {
    list.mockResolvedValue([cred("c1", "app.example.test"), cred("c2", "app.example.test")]);
    render(<AccountPage />);

    for (const button of await screen.findAllByRole("button", { name: "Revoke" })) expect(button).toBeEnabled();
  });

  it("AccountPage_should_MoveFocusToStatus_When_RevokedRowOpenerIsGone", async () => {
    list.mockResolvedValueOnce([cred("c1", "app.example.test"), cred("c2", "app.example.test")]).mockResolvedValue([cred("c2", "app.example.test")]);
    revoke.mockResolvedValue({ ok: true, last_credential: false });
    render(<AccountPage />);

    await userEvent.click((await screen.findAllByRole("button", { name: "Revoke" }))[0]);
    await userEvent.click(within_dialog("Revoke"));

    const status = await screen.findByText("Passkey removed.");
    await waitFor(() => expect(status).toHaveFocus());
  });

  it("AccountPage_should_GoToLogin_When_LastPasskeyRemovedAndSessionEnded", async () => {
    list.mockResolvedValue([cred("c1", "app.example.test")]);
    revoke.mockResolvedValue({ ok: true, last_credential: true });
    (mockAuth.refresh as jest.Mock).mockResolvedValue(false);
    render(<AccountPage />);

    await userEvent.click(await screen.findByRole("button", { name: "Revoke" }));
    await userEvent.click(within_dialog("Revoke"));

    await waitFor(() => expect(mockReplace).toHaveBeenCalledWith("/login"));
  });

  it("AccountPage_should_StayAndAnnounce_When_LastPasskeyRemovedButSessionSurvives", async () => {
    list.mockResolvedValueOnce([cred("c1", "app.example.test")]).mockResolvedValue([]);
    revoke.mockResolvedValue({ ok: true, last_credential: true });
    (mockAuth.refresh as jest.Mock).mockResolvedValue(true);
    render(<AccountPage />);

    await userEvent.click(await screen.findByRole("button", { name: "Revoke" }));
    await userEvent.click(within_dialog("Revoke"));

    expect(await screen.findByText("Passkey removed.")).toBeInTheDocument();
    expect(mockReplace).not.toHaveBeenCalled();
  });

  it("AccountPage_should_ReturnFocusToAddNewDevice_And_ReFocusDialog_When_InviteViewReplacesForm", async () => {
    invite.mockResolvedValue({
      token: "t",
      registration_url: "https://x/login",
      ca_url: "",
      reg_qr_data_url: "data:,",
      ca_qr_data_url: "data:,",
      expires_at: "",
      ttl_seconds: 60,
    } satisfies InviteResponse);
    render(<AccountPage />);

    await userEvent.click(await screen.findByRole("button", { name: "Add New Device" }));
    await userEvent.click(await screen.findByRole("button", { name: "Generate Invite" }));

    await screen.findByText("Install the CA certificate on the new device");
    await waitFor(() => expect(screen.getByRole("dialog")).toContainElement(document.activeElement as HTMLElement));
    await userEvent.keyboard("{Escape}");
    await waitFor(() => expect(screen.getByRole("button", { name: "Add New Device" })).toHaveFocus());
  });

  it("AccountPage_should_LabelConfirmRevoke_When_LastPasskeyAndCommandAvailable", async () => {
    list.mockResolvedValue([cred("c1", "app.example.test")]);
    render(<AccountPage />);

    await userEvent.click(await screen.findByRole("button", { name: "Revoke" }));

    expect(within_dialog("Revoke")).toHaveTextContent(/^Revoke$/);
  });
});

describe("account page, session ended during registration", () => {
  it("AccountPage_should_SaySessionEnded_When_RegistrationAnswers401", async () => {
    register.mockRejectedValue(new PasskeyHttpError(401, "begin registration failed: unauthorized", "unauthorized"));
    render(<AccountPage />);
    await userEvent.click(await addButton());
    await userEvent.click(await screen.findByRole("button", { name: "Add passkey" }));

    expect(await screen.findByRole("alert")).toHaveTextContent("Your session ended, sign in again");
  });
});

describe("account page, modal keyboard handling", () => {
  it("AccountPage_should_WrapFocusToFirstElement_When_TabPressedOnLastElement", async () => {
    render(<AccountPage />);
    await userEvent.click(await addButton());
    const dialog = await screen.findByRole("dialog");
    const buttons = Array.from(dialog.querySelectorAll<HTMLElement>("button:not([disabled]), input:not([disabled])"));
    buttons[buttons.length - 1].focus();

    await userEvent.keyboard("{Tab}");

    expect(buttons[0]).toHaveFocus();
    await userEvent.keyboard("{Shift>}{Tab}{/Shift}");
    expect(buttons[buttons.length - 1]).toHaveFocus();
  });

  it("AccountPage_should_PreventDefaultOnEscape_When_DialogCloses", async () => {
    render(<AccountPage />);
    await userEvent.click(await addButton());
    await screen.findByRole("dialog");

    const event = new KeyboardEvent("keydown", { key: "Escape", bubbles: true, cancelable: true });
    document.dispatchEvent(event);

    expect(event.defaultPrevented).toBe(true);
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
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
