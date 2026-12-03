/**
 * @jest-environment-options {"url": "https://app.example.test/login"}
 */
import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { assignedLocations } from "@/lib/nav/impl.memory";
import { WORKSPACE_LABEL_KEY, signInCommand } from "@/lib/auth/signInCommand";
import type { AuthContextValue } from "@/lib/contexts/AuthContext";
import { axeViolations } from "@/test-utils/axeCheck";
import LoginPage from "../page";
import { tokenModeAuth } from "./loginTestHarness";

const mockReplace = jest.fn();
let mockAuth: AuthContextValue;
let mockSearch = "";

jest.mock("@/lib/nav", () => {
  const memory = jest.requireActual("@/lib/nav/impl.memory");
  return {
    ...memory,
    useRouter: () => ({ replace: mockReplace, push: jest.fn() }),
    useSearchParams: () => new URLSearchParams(mockSearch),
  };
});
jest.mock("@/lib/analytics/usePageView", () => ({ usePageView: () => undefined }));
jest.mock("@/lib/contexts/AuthContext", () => ({ useAuth: () => mockAuth }));
jest.mock("@/lib/auth/passkey", () => ({ loginWithPasskey: jest.fn(), registerPasskey: jest.fn() }));

const ORIGIN = "https://app.example.test";
const command = () => screen.getByTestId("signin-command").textContent ?? "";

function setClipboard(value: unknown) {
  Object.defineProperty(navigator, "clipboard", { value, configurable: true });
}

beforeEach(() => {
  mockReplace.mockClear();
  assignedLocations.length = 0;
  mockSearch = "";
  mockAuth = tokenModeAuth();
  window.localStorage.clear();
  window.sessionStorage.clear();
});

describe("token-mode login page", () => {
  it("LoginPage_should_ShowStepsAndCopyButtonAndNoPasskeyButton_When_LoginMethodsLocalCode", () => {
    render(<LoginPage />);

    expect(screen.getByRole("heading", { level: 1, name: "Sign in to Stapler Squad" })).toBeInTheDocument();
    expect(screen.getAllByRole("listitem")).toHaveLength(3);
    expect(screen.getByRole("button", { name: "Copy command" })).toBeInTheDocument();
    expect(screen.getByTestId("signin-command").tagName).toBe("PRE");
    expect(screen.getByTestId("signin-command")).toHaveAttribute("tabindex", "0");
    expect(screen.queryByRole("button", { name: /register passkey/i })).toBeNull();
    expect(screen.queryByText(/setup URL printed in the server console/)).toBeNull();
    expect(screen.queryByText(/CA certificate/i)).toBeNull();
  });

  it("ux02_should_ContainNoSecretAndNoNext_When_Rendered", () => {
    mockSearch = "next=%2Fsessions%2Fabc";
    render(<LoginPage />);

    expect(command()).not.toMatch(/Bearer|[0-9a-f]{32}|next|\/sessions\/abc/);
    expect(command()).toContain("local-api-token.header");
    expect(command()).toContain(`${ORIGIN}/auth/local-login?code=`);
  });

  it("ux03_should_HidePlaceholderAndStoreLabel_When_WorkspaceNameTyped", async () => {
    render(<LoginPage />);
    expect(screen.getByTestId("workspace-placeholder")).toHaveTextContent("WORKSPACE_NAME");
    expect(screen.getByText("Replace WORKSPACE_NAME with your workspace name before running")).toBeVisible();

    await userEvent.type(screen.getByLabelText("Workspace name"), "ws1");

    expect(screen.queryByTestId("workspace-placeholder")).toBeNull();
    expect(command()).toBe(signInCommand(ORIGIN, "ws1", undefined));
    expect(window.localStorage.getItem(WORKSPACE_LABEL_KEY)).toBe("ws1");
    expect(screen.queryByText(/Replace WORKSPACE_NAME/)).toBeNull();
  });

  it("ux03_should_RefuseHostileNamesWithHintAndKeepPlaceholder_When_Typed", () => {
    render(<LoginPage />);
    const input = screen.getByLabelText("Workspace name");

    // A newline cannot be typed into a text input (the DOM strips it), so it is covered by the builder tests.
    for (const hostile of ["a'b", "$(id)", "`", "a;b", 'a"b', "a b", "ws’x", "ws＇x", "a".repeat(64), "-N", "-F", "--"]) {
      fireEvent.change(input, { target: { value: hostile } });
      expect(screen.getByTestId("workspace-placeholder")).toBeInTheDocument();
      expect(command()).toBe(signInCommand(ORIGIN));
      expect(screen.getByText(/Use letters, digits, dot, dash or underscore/)).toBeVisible();
    }
    expect(window.localStorage.getItem(WORKSPACE_LABEL_KEY)).toBeNull();
  });

  it("ux03_should_DiscardPoisonedStoredLabel_When_PageMounts", () => {
    window.localStorage.setItem(WORKSPACE_LABEL_KEY, "a'b;x");

    render(<LoginPage />);

    expect(screen.getByTestId("workspace-placeholder")).toBeInTheDocument();
    expect(window.localStorage.getItem(WORKSPACE_LABEL_KEY)).toBeNull();
  });

  it("LoginPage_should_UseServerHeaderHint_When_HintIsSafe", () => {
    const hint = ".stapler-squad/workspaces/ab12cd/auth/local-api-token.header";
    mockAuth = tokenModeAuth({ localTokenHeaderHint: hint });

    render(<LoginPage />);

    expect(command()).toContain(`"$HOME/${hint}"`);
    expect(command()).not.toContain(".stapler-squad/auth/");
    expect(screen.queryByTestId("header-path-note")).toBeNull();
  });

  it.each(["a'b", "$(id)", "`id`", "a\nb", "a b", "../x", "a/../b", "/etc/x", "a".repeat(300), undefined])(
    "LoginPage_should_UseDefaultPathAndNote_When_HeaderHintIsHostileOrAbsent %j",
    (hint) => {
      mockAuth = tokenModeAuth({ localTokenHeaderHint: hint });

      render(<LoginPage />);

      expect(command()).toContain('"$HOME/.stapler-squad/auth/local-api-token.header"');
      expect(screen.getByTestId("header-path-note")).toHaveTextContent(
        "Using the default location. If the command fails, your config directory may differ.",
      );
    },
  );

  it("SignInSteps_should_ShowCopiedAndAnnounce_When_ClipboardAvailable", async () => {
    const writeText = jest.fn().mockResolvedValue(undefined);
    setClipboard({ writeText });
    render(<LoginPage />);
    const button = screen.getByRole("button", { name: "Copy command" });
    button.focus();

    await userEvent.click(button);

    expect(writeText).toHaveBeenCalledWith(command());
    expect(screen.getByRole("button", { name: "Copied" })).toHaveFocus();
    expect(screen.getByTestId("copy-status")).toHaveTextContent("Command copied");
  });

  it("SignInSteps_should_SelectTextAndShowFallbackMessage_When_ClipboardUndefined", async () => {
    setClipboard(undefined);
    render(<LoginPage />);

    await userEvent.click(screen.getByRole("button", { name: "Copy command" }));

    expect(screen.getByTestId("copy-status")).toHaveTextContent("Press Ctrl/Cmd+C to copy");
    expect(window.getSelection()?.toString()).toBe(command());
  });

  it("SignInSteps_should_SelectTextAndShowFallbackMessage_When_ClipboardRejects", async () => {
    setClipboard({ writeText: jest.fn().mockRejectedValue(new Error("denied")) });
    render(<LoginPage />);

    await userEvent.click(screen.getByRole("button", { name: "Copy command" }));

    expect(screen.getByTestId("copy-status")).toHaveTextContent("Press Ctrl/Cmd+C to copy");
  });

  it("LoginPage_should_ReplaceOnceWithSafeNextPath_When_FocusFollowsAuthenticatedStatus", async () => {
    mockSearch = "next=%2Fsessions%2Fabc";
    const view = render(<LoginPage />);
    (mockAuth.refresh as jest.Mock).mockImplementation(async () => {
      mockAuth = tokenModeAuth({ authenticated: true });
      view.rerender(<LoginPage />);
    });

    await act(async () => {
      window.dispatchEvent(new Event("focus"));
    });
    await act(async () => {
      window.dispatchEvent(new Event("focus"));
    });

    expect(mockReplace).toHaveBeenCalledTimes(1);
    expect(mockReplace).toHaveBeenCalledWith("/sessions/abc");
  });

  it("LoginPage_should_FallBackToRoot_When_NextIsUnsafe", async () => {
    for (const next of ["%2F%2Fevil.example.test", "%2Flogin", "%2Fauth%2Flocal-login%3Fcode%3Dx"]) {
      mockReplace.mockClear();
      mockSearch = `next=${next}`;
      mockAuth = tokenModeAuth({ authenticated: true });

      const { unmount } = render(<LoginPage />);

      expect(mockReplace).toHaveBeenCalledWith("/");
      unmount();
    }
  });

  it("LoginPage_should_ShowNotSignedInYet_When_CheckAgainReturnsUnauthenticated", async () => {
    let finish: () => void = () => undefined;
    (mockAuth.refresh as jest.Mock).mockImplementation(() => new Promise<void>((resolve) => { finish = resolve; }));
    render(<LoginPage />);
    const button = screen.getByRole("button", { name: "Check again" });
    button.focus();
    expect(button).not.toHaveAttribute("aria-busy", "true");

    await userEvent.click(button);
    expect(screen.getByRole("button", { name: "Checking..." })).toHaveAttribute("aria-busy", "true");

    await act(async () => finish());

    await waitFor(() => expect(screen.getByTestId("check-status")).toHaveTextContent("Not signed in yet. Run the command, then open the link."));
    expect(screen.getByRole("button", { name: "Check again" })).toHaveAttribute("aria-busy", "false");
    expect(screen.getByRole("button", { name: "Check again" })).toHaveFocus();
  });

  it("ux09_should_FocusH1AndTabToInputOrCopy_When_Loaded", async () => {
    render(<LoginPage />);

    expect(screen.getByRole("heading", { level: 1 })).toHaveFocus();
    await userEvent.tab();

    expect(screen.getByLabelText("Workspace name")).toHaveFocus();
  });

  it("ux10_should_TellPhonesToPasteTheLink_When_TokenMode", () => {
    render(<LoginPage />);

    expect(screen.getByText(/paste it into the field "Paste the sign-in link"/)).toBeInTheDocument();
    expect(screen.getByTestId("phone-hint")).toHaveTextContent("On a phone? Use a computer for step 1, then paste the link here. If you have no other device you cannot sign in on this phone yet.");
  });

  it("LoginPage_should_AssignLocationOnceAndNeverStorePastedText_When_OpenLinkPressed", async () => {
    const setItem = jest.spyOn(Storage.prototype, "setItem");
    const log = jest.spyOn(console, "log").mockImplementation(() => undefined);
    render(<LoginPage />);

    fireEvent.change(screen.getByLabelText("Paste the sign-in link"), {
      target: { value: `${ORIGIN}/auth/local-login?code=abc123_-XYZ` },
    });
    await userEvent.click(screen.getByRole("button", { name: "Open link" }));

    expect(assignedLocations).toEqual(["/auth/local-login?code=abc123_-XYZ"]);
    expect(setItem).not.toHaveBeenCalled();
    expect(log).not.toHaveBeenCalled();
    expect(window.sessionStorage.length).toBe(0);
    expect(screen.queryByTestId("paste-link-hint")).toBeNull();
    setItem.mockRestore();
    log.mockRestore();
  });

  it.each([
    "https://evil.example.test/auth/local-login?code=a",
    "/api/x?code=a",
    `${ORIGIN}/auth/local-login`,
    `${ORIGIN}/auth/local-login?code=a&b=c`,
    `${ORIGIN}/auth/local-login?code=a#x`,
    `${ORIGIN}/auth/local-login?code=a b`,
    `${ORIGIN}/auth/local-login?code=a\u0007b`,
    `${ORIGIN}/auth/local-login?code=${"a".repeat(257)}`,
    "javascript:alert(1)",
    "",
  ])("ux70_should_ShowNeutralHintAndNotNavigate_When_PastedLinkIsBad %j", async (bad) => {
    render(<LoginPage />);

    fireEvent.change(screen.getByLabelText("Paste the sign-in link"), { target: { value: bad } });
    await userEvent.click(screen.getByRole("button", { name: "Open link" }));

    expect(assignedLocations).toEqual([]);
    const hint = screen.getByTestId("paste-link-hint");
    expect(hint).toHaveTextContent("That doesn't look like a sign-in link from this page. Copy the whole link the command printed.");
    expect(hint).not.toHaveAttribute("role", "alert");
  });

  it("ux64_should_ReportZeroAxeViolations_When_TokenModeRenders", async () => {
    const { container } = render(<LoginPage />);

    expect(await axeViolations(container)).toEqual([]);
  });
});
