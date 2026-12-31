import { act, render, screen, waitFor } from "@testing-library/react";
import { markSessionAuthenticated, runSessionExpired } from "@/lib/auth/authEvents";
import type { AuthContextValue } from "@/lib/contexts/AuthContext";
import { SessionExpiredOverlay } from "./SessionExpiredOverlay";
import { signedInAuth } from "./authTestSupport";

let mockAuth: AuthContextValue;
const mockDialogLoaded = jest.fn();

jest.mock("@/lib/contexts/AuthContext", () => ({ useAuth: () => mockAuth }));
jest.mock("./SessionExpiredDialog", () => {
  mockDialogLoaded();
  return { SessionExpiredDialog: () => <div role="alertdialog" aria-label="dialog" /> };
});

function Page() {
  return (
    <>
      <main data-testid="page" />
      <SessionExpiredOverlay />
    </>
  );
}

describe("SessionExpiredOverlay dialog prefetch", () => {
  beforeEach(() => {
    markSessionAuthenticated();
    mockDialogLoaded.mockClear();
  });

  it("SessionExpiredOverlay_should_LoadDialogChunkBeforeExpiry_When_SessionKnownToExpire", async () => {
    mockAuth = signedInAuth({ expiresInSeconds: 2520 });

    render(<Page />);

    await waitFor(() => expect(mockDialogLoaded).toHaveBeenCalledTimes(1));
    expect(screen.queryByRole("alertdialog")).toBeNull();
  });

  it("SessionExpiredOverlay_should_NotLoadDialogChunk_When_AuthDisabled", async () => {
    jest.useFakeTimers();
    mockAuth = signedInAuth({ authEnabled: false, expiresInSeconds: 2520 });

    render(<Page />);
    await act(async () => void jest.advanceTimersByTime(5000));
    jest.useRealTimers();

    expect(mockDialogLoaded).not.toHaveBeenCalled();
  });

  it("SessionExpiredOverlay_should_MakePageInertSynchronously_When_ExpiryFires", async () => {
    mockAuth = signedInAuth({ authenticated: false, expiresInSeconds: undefined });
    render(<Page />);

    act(() => {
      runSessionExpired("expired", "/sessions/sync", jest.fn());
    });

    expect(screen.getByTestId("page")).toHaveAttribute("inert");
    expect(await screen.findByRole("alertdialog")).toBeInTheDocument();
  });
});
