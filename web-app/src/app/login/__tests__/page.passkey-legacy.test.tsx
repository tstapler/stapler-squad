/**
 * @jest-environment-options {"url": "https://app.example.test/login"}
 */
import { render, screen } from "@testing-library/react";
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
jest.mock("@/lib/auth/passkey", () => ({ loginWithPasskey: jest.fn(), registerPasskey: jest.fn() }));

describe("passkey login (login_methods absent)", () => {
  it("LoginPage_should_RenderExistingPasskeyUi_When_LoginMethodsAbsentAndHasCredentials", () => {
    mockAuth = tokenModeAuth({ loginMethods: undefined, hasCredentials: true });

    render(<LoginPage />);

    expect(screen.getByRole("heading", { level: 1 })).toHaveTextContent("Stapler Squad");
    expect(screen.getByText("Sign in to continue")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Sign in with Passkey" })).toBeInTheDocument();
    expect(screen.getByText(/Download CA Certificate/)).toBeInTheDocument();
    expect(screen.queryByTestId("signin-command")).toBeNull();
    expect(screen.queryByRole("list")).toBeNull();
  });

  it("LoginPage_should_RenderSetupBranch_When_LoginMethodsAbsentAndNoCredentials", () => {
    mockAuth = tokenModeAuth({ loginMethods: undefined, hasCredentials: false });

    render(<LoginPage />);

    expect(screen.getByText("Set up remote access")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Register Passkey" })).toBeInTheDocument();
    expect(screen.getByText("To register, use the setup URL printed in the server console.")).toBeInTheDocument();
  });
});
