import { act, fireEvent, render, screen } from "@testing-library/react";
import { InstallCard } from "./InstallCard";
import { PushNotificationSettings } from "@/components/settings/PushNotificationSettings";
import { resetInstallStateForTest } from "@/lib/pwa/useInstallState";
import { offerInstall as dispatchInstall } from "@/test-utils/offerInstall";

let flagOn = true;
jest.mock("@/lib/contexts/FeatureFlagsContext", () => ({
  useFeatureFlags: () => ({ flags: { pwa_install_prompt: flagOn } }),
}));
jest.mock("@/lib/hooks/usePushNotifications", () => ({
  usePushNotifications: () => ({
    isSupported: false,
    subscription: null,
    isLoading: false,
    error: null,
    permission: "default",
    subscribe: jest.fn(),
    unsubscribe: jest.fn(),
  }),
}));
jest.mock("@/lib/config", () => ({ getApiBaseUrl: () => "" }));

const desktopUa = navigator.userAgent;

function setUserAgent(value: string) {
  Object.defineProperty(navigator, "userAgent", { value, configurable: true });
}

function setStandalone(matches: boolean) {
  window.matchMedia = jest.fn().mockReturnValue({ matches }) as unknown as typeof window.matchMedia;
}

function offerInstall() {
  let offered!: ReturnType<typeof dispatchInstall>;
  act(() => {
    offered = dispatchInstall();
  });
  return offered;
}

beforeEach(() => {
  flagOn = true;
  localStorage.clear();
  setUserAgent(desktopUa);
  setStandalone(false);
  resetInstallStateForTest();
});

describe("InstallCard", () => {
  it("shows nothing on a browser that offers no install and is not iOS", () => {
    const { container } = render(<InstallCard />);
    expect(container).toBeEmptyDOMElement();
  });

  it("prompts from the Install button and hides once the prompt is used", async () => {
    render(<InstallCard />);
    const { prompt } = offerInstall();
    await act(async () => {
      fireEvent.click(screen.getByTestId("install-app"));
    });
    expect(prompt).toHaveBeenCalledTimes(1);
    expect(screen.queryByTestId("install-card")).toBeNull();
  });

  it("hides on appinstalled, and stays hidden if the event is offered again", () => {
    render(<InstallCard />);
    offerInstall();
    expect(screen.getByTestId("install-card")).toBeTruthy();
    act(() => {
      window.dispatchEvent(new Event("appinstalled"));
    });
    expect(screen.queryByTestId("install-card")).toBeNull();
    offerInstall();
    expect(screen.queryByTestId("install-card")).toBeNull();
  });

  it.each(["install-app", "install-not-now"])("moves focus to the previous control when %s removes the card", async (testId) => {
    render(
      <>
        <button type="button">before</button>
        <InstallCard />
        <input aria-label="after" />
      </>,
    );
    offerInstall();
    screen.getByTestId(testId).focus();
    await act(async () => {
      fireEvent.click(screen.getByTestId(testId));
    });
    expect(document.activeElement).toBe(screen.getByRole("button", { name: "before" }));
  });

  it("suppresses the browser banner only when the flag was seen on", () => {
    expect(offerInstall().event.defaultPrevented).toBe(false);
    localStorage.setItem("ssq:flag:pwa_install_prompt", "1");
    expect(offerInstall().event.defaultPrevented).toBe(true);
  });

  it("shows the iOS steps and keeps Not now across a reload", () => {
    setUserAgent("Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X)");
    const { unmount } = render(<InstallCard />);
    expect(screen.getAllByRole("listitem")).toHaveLength(3);
    fireEvent.click(screen.getByTestId("install-not-now"));
    expect(screen.queryByTestId("install-card")).toBeNull();
    unmount();
    resetInstallStateForTest();
    render(<InstallCard />);
    expect(screen.queryByTestId("install-card")).toBeNull();
  });

  it.each([
    ["installed", () => setStandalone(true)],
    ["flag off", () => (flagOn = false)],
  ])("is hidden when %s", (_name, arrange) => {
    setUserAgent("Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X)");
    arrange();
    render(<InstallCard />);
    expect(screen.queryByTestId("install-card")).toBeNull();
  });
});

describe("push settings on iOS outside the installed app", () => {
  beforeEach(() => setUserAgent("Mozilla/5.0 (iPad; CPU OS 17_0 like Mac OS X)"));

  it("replaces the toggle with the steps, even after Not now", () => {
    localStorage.setItem("ssq:pwa:install-dismissed", "1");
    render(<PushNotificationSettings />);
    expect(screen.getByTestId("install-card")).toBeTruthy();
    expect(screen.queryByRole("checkbox")).toBeNull();
    expect(screen.queryByText("Not supported")).toBeNull();
  });

  it("is unchanged with the flag off", () => {
    flagOn = false;
    render(<PushNotificationSettings />);
    expect(screen.queryByTestId("install-card")).toBeNull();
    expect(screen.getByText("Not supported")).toBeTruthy();
  });
});
