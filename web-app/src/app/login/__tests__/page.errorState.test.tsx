import type { makeAuthContextValue as MakeAuthContextValue } from "@/test-utils/authContextMock";
import { fireEvent, render, screen } from "@testing-library/react";
import type { AuthContextValue } from "@/lib/contexts/AuthContext";
import LoginPage from "../page";

const mockReplace = jest.fn();
let mockAuth: AuthContextValue;

jest.mock("@/lib/nav", () => ({
  ...jest.requireActual("@/lib/nav/impl.memory"),
  useRouter: () => ({ replace: mockReplace, push: jest.fn() }),
}));
jest.mock("@/lib/analytics/usePageView", () => ({ usePageView: () => undefined }));
jest.mock("@/lib/contexts/AuthContext", () => ({ useAuth: () => mockAuth }));
jest.mock("@/lib/auth/passkey", () => ({ loginWithPasskey: jest.fn(), registerPasskey: jest.fn() }));

function auth(overrides: Partial<AuthContextValue>): AuthContextValue {
  const { makeAuthContextValue } = jest.requireActual("@/test-utils/authContextMock") as { makeAuthContextValue: typeof MakeAuthContextValue };
  return makeAuthContextValue(overrides);
}

describe("login page and a failed status fetch", () => {
  beforeEach(() => mockReplace.mockClear());

  it("loginPage_should_NotReplaceToRoot_When_StatusFetchFailed", () => {
    mockAuth = auth({ loadState: "error", authEnabled: false });

    render(<LoginPage />);

    expect(mockReplace).not.toHaveBeenCalled();
  });

  it("loginPage_should_ReplaceToRoot_When_StatusReadyAndAuthOff", () => {
    mockAuth = auth({ loadState: "ready", authEnabled: false });

    render(<LoginPage />);

    expect(mockReplace).toHaveBeenCalledWith("/");
  });

  it("loginPage_should_ShowErrorAndRetryNotSetupCard_When_StatusFetchFailed", () => {
    mockAuth = auth({ loadState: "error" });

    render(<LoginPage />);
    fireEvent.click(screen.getByRole("button", { name: "Retry" }));

    expect(screen.getByRole("alert").textContent).toMatch(/can.t reach the sign-in status check/i);
    expect(mockAuth.refresh).toHaveBeenCalledTimes(1);
    expect(screen.queryByRole("button", { name: /passkey/i })).toBeNull();
  });
});
