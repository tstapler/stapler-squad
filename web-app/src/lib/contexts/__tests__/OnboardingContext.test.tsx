import { render, screen, fireEvent, act } from "@testing-library/react";
import { OnboardingProvider, useOnboardingContext } from "../OnboardingContext";
import { ONBOARDED_KEY } from "@/components/onboarding/useOnboarding";

jest.mock("@/components/onboarding/OnboardingModal", () => ({
  OnboardingModal: ({ isOpen, onClose }: { isOpen: boolean; onClose: () => void }) =>
    isOpen ? <button onClick={onClose}>{/* analytics-exempt */}close tour</button> : <span>tour closed</span>,
}));

function Trigger() {
  const { triggerOnboarding } = useOnboardingContext();
  return <button onClick={triggerOnboarding}>{/* analytics-exempt */}replay</button>;
}

const mount = () => render(<OnboardingProvider><Trigger /></OnboardingProvider>);

describe("OnboardingProvider lazy tour", () => {
  beforeEach(() => {
    localStorage.clear();
    jest.useFakeTimers();
  });
  afterEach(() => jest.useRealTimers());

  it("does not mount the tour for an onboarded browser until asked", async () => {
    localStorage.setItem(ONBOARDED_KEY, "true");
    mount();
    act(() => jest.runAllTimers());
    expect(screen.queryByText(/tour/)).toBeNull();

    fireEvent.click(screen.getByText("replay"));
    expect(await screen.findByText("close tour")).toBeInTheDocument();
  });

  it("opens on first visit and stays mounted after closing", async () => {
    mount();
    act(() => jest.runAllTimers());
    fireEvent.click(await screen.findByText("close tour"));
    expect(screen.getByText("tour closed")).toBeInTheDocument();
  });
});
