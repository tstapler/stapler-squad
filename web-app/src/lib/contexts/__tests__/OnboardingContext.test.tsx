import { render, screen, fireEvent, act } from "@testing-library/react";
import { OnboardingProvider, useOnboardingContext } from "../OnboardingContext";
import { ONBOARDED_KEY } from "@/components/onboarding/useOnboarding";

let mockTourFails = false;

jest.mock("@/components/onboarding/OnboardingModal", () => ({
  OnboardingModal: ({ isOpen, onClose }: { isOpen: boolean; onClose: () => void }) => {
    if (mockTourFails) throw new Error("tour failed to load");
    return isOpen ? <button onClick={onClose}>{/* analytics-exempt */}close tour</button> : <span>tour closed</span>;
  },
}));

function Trigger() {
  const { triggerOnboarding } = useOnboardingContext();
  return <button onClick={triggerOnboarding}>{/* analytics-exempt */}replay</button>;
}

const mount = () => render(<OnboardingProvider><Trigger /></OnboardingProvider>);

describe("OnboardingProvider lazy tour", () => {
  beforeEach(() => {
    mockTourFails = false;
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

  it("keeps the app up when the tour fails", async () => {
    mockTourFails = true;
    const error = jest.spyOn(console, "error").mockImplementation(() => {});
    mount();
    act(() => jest.runAllTimers());
    await act(async () => {});
    expect(screen.getByText("replay")).toBeInTheDocument();
    expect(screen.queryByText("Something went wrong")).toBeNull();
    expect(error).toHaveBeenCalledWith("Error caught by boundary:", expect.any(Error), expect.anything());
    error.mockRestore();
  });
});
