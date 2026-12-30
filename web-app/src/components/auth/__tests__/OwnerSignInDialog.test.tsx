import { act, fireEvent, render, screen } from "@testing-library/react";
import OwnerSignInDialog, { OWNER_SIGN_IN_POLL_MS } from "../OwnerSignInDialog";
import { getAuthStatus } from "@/lib/auth/passkey";

jest.mock("@/lib/auth/passkey", () => ({ getAuthStatus: jest.fn() }));
jest.mock("@/lib/contexts/AuthContext", () => ({
  useAuth: () => ({
    localTokenHeaderHint: ".stapler-squad/auth/local-api-token.header",
    refresh: jest.fn(async () => true),
  }),
}));

const status = getAuthStatus as jest.Mock;
const open = { authenticated: true, auth_enabled: false };

describe("OwnerSignInDialog", () => {
  beforeEach(() => jest.useFakeTimers());
  afterEach(() => jest.useRealTimers());

  const tick = () => act(async () => void (await jest.advanceTimersByTimeAsync(OWNER_SIGN_IN_POLL_MS)));

  it("shows a local sign-in command and finishes once the server sees the session", async () => {
    status.mockResolvedValue(open);
    const onDone = jest.fn();
    render(<OwnerSignInDialog onDone={onDone} />);

    expect(screen.getByTestId("owner-command").textContent).toContain("/auth/local-login/code");
    expect(screen.getByTestId("owner-command").textContent).not.toContain("work ssh");
    await tick();
    expect(onDone).not.toHaveBeenCalled();

    status.mockResolvedValue({ ...open, owner_signed_in: true });
    await tick();
    await tick();
    expect(onDone).toHaveBeenCalledTimes(1);
    expect(onDone).toHaveBeenCalledWith(true);
  });

  it("reports a cancel", () => {
    status.mockResolvedValue(open);
    const onDone = jest.fn();
    render(<OwnerSignInDialog onDone={onDone} />);
    fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
    expect(onDone).toHaveBeenCalledWith(false);
  });
});
