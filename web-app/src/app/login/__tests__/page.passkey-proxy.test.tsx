/**
 * @jest-environment-options {"url": "https://app.example.test/login"}
 */
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { loginWithPasskey } from "@/lib/auth/passkey";
import type { AuthContextValue } from "@/lib/contexts/AuthContext";
import LoginPage from "../page";
import { tokenModeAuth } from "./loginTestHarness";

let mockAuth: AuthContextValue;

jest.mock("@/lib/nav", () => ({
  ...jest.requireActual("@/lib/nav/impl.memory"),
  useRouter: () => ({ replace: jest.fn(), push: jest.fn() }),
}));
jest.mock("@/lib/analytics/usePageView", () => ({ usePageView: () => undefined }));
jest.mock("@/lib/contexts/AuthContext", () => ({ useAuth: () => mockAuth }));
jest.mock("@/lib/auth/passkey", () => ({ ...jest.requireActual("@/lib/auth/passkey"), loginWithPasskey: jest.fn(), registerPasskey: jest.fn() }));

const loginMock = loginWithPasskey as jest.MockedFunction<typeof loginWithPasskey>;

function setCapable(secure: boolean, withApi: boolean) {
  Object.defineProperty(window, "isSecureContext", { value: secure, configurable: true });
  if (withApi) Object.defineProperty(window, "PublicKeyCredential", { value: class {}, configurable: true });
  else Reflect.deleteProperty(window, "PublicKeyCredential");
}

beforeEach(() => {
  loginMock.mockReset();
  setCapable(true, true);
  mockAuth = tokenModeAuth({ loginMethods: ["local_code", "passkey"], hasCredentials: true });
});

describe("login page with passkey offered", () => {
  it("LoginPage_should_ShowPasskeyButtonAndSteps_When_BothMethodsOffered", async () => {
    render(<LoginPage />);

    expect(await screen.findByRole("button", { name: "Sign in with passkey" })).toBeInTheDocument();
    expect(screen.getByTestId("signin-command")).toBeInTheDocument();
    expect(screen.getAllByRole("listitem")).toHaveLength(3);
  });

  it("LoginPage_should_NotShowPasskeyButton_When_OnlyLocalCodeOffered", () => {
    mockAuth = tokenModeAuth({ loginMethods: ["local_code"] });
    render(<LoginPage />);

    expect(screen.queryByRole("button", { name: /sign in with passkey/i })).toBeNull();
  });

  it("LoginPage_should_NotShowPasskeyButton_When_NoPasskeyStored", () => {
    mockAuth = tokenModeAuth({ loginMethods: ["local_code", "passkey"], hasCredentials: false });
    render(<LoginPage />);

    expect(screen.queryByRole("button", { name: /sign in with passkey/i })).toBeNull();
    expect(screen.getByTestId("signin-command")).toBeInTheDocument();
  });

  it("LoginPage_should_KeepStepsAndNoteFallback_When_PasskeyRejectsWithNotAllowedError", async () => {
    const err = new Error("cancelled");
    err.name = "NotAllowedError";
    loginMock.mockRejectedValue(err);
    render(<LoginPage />);

    await userEvent.click(await screen.findByRole("button", { name: "Sign in with passkey" }));

    await waitFor(() => expect(screen.getByText("Passkey did not work. Use the command below, then add a passkey for this address in Account.")).toBeInTheDocument());
    expect(screen.getByTestId("signin-command")).toBeInTheDocument();
    expect(mockAuth.refresh).not.toHaveBeenCalled();
  });

  it("LoginPage_should_RefreshStatus_When_PasskeySucceeds", async () => {
    loginMock.mockResolvedValue(undefined);
    (mockAuth.refresh as jest.Mock).mockResolvedValue(true);
    render(<LoginPage />);

    await userEvent.click(await screen.findByRole("button", { name: "Sign in with passkey" }));

    await waitFor(() => expect(mockAuth.refresh).toHaveBeenCalledWith({ fresh: true }));
    expect(screen.queryByText(/Passkey did not work/)).toBeNull();
  });

  it.each([
    ["insecure context", false, true],
    ["no PublicKeyCredential", true, false],
  ])("LoginPage_should_HidePasskeyButtonAndExplain_When_%s", async (_name, secure, withApi) => {
    setCapable(secure, withApi);
    render(<LoginPage />);

    expect(await screen.findByText("Passkeys need HTTPS and a passkey-capable browser")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /sign in with passkey/i })).toBeNull();
    expect(screen.getByTestId("signin-command")).toBeInTheDocument();
  });
});
