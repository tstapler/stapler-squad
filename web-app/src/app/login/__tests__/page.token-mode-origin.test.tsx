/**
 * @jest-environment-options {"url": "https://a$b.example.test/login"}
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

it("LoginPage_should_ShowOriginHintInsteadOfCommand_When_OriginFailsAllowlist", () => {
  mockAuth = tokenModeAuth();

  render(<LoginPage />);

  expect(screen.getByText("Open this page from its normal address to get a sign-in command")).toBeInTheDocument();
  expect(screen.queryByTestId("signin-command")).toBeNull();
  expect(screen.queryByRole("button", { name: "Copy command" })).toBeNull();
});
