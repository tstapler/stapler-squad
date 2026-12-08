import { act, render, screen, waitFor } from "@testing-library/react";

const mockGetProviderLimits = jest.fn();
jest.mock("@connectrpc/connect", () => ({ createClient: () => ({ getProviderLimits: mockGetProviderLimits }) }));
jest.mock("@/lib/api/transport", () => ({ getConnectTransport: () => ({}) }));

import { ProviderCapacityBadge } from "./ProviderCapacityBadge";

describe("ProviderCapacityBadge", () => {
  it("badge_should_showNotConfigured_When_ProviderHasNoCredential", async () => {
    mockGetProviderLimits.mockResolvedValue({ limits: { provider: "google", notConfigured: true } });
    render(<ProviderCapacityBadge sessionId="s1" />);
    expect(await screen.findByText("google: not configured")).toBeInTheDocument();
  });

  it("badge_should_renderNothing_When_ProviderConfigured", async () => {
    mockGetProviderLimits.mockResolvedValue({ limits: { provider: "anthropic", notConfigured: false } });
    mockGetProviderLimits.mockClear();
    render(<ProviderCapacityBadge sessionId="s1" />);
    await waitFor(() => expect(mockGetProviderLimits).toHaveBeenCalledTimes(1));
    await act(async () => {});
    expect(screen.queryByTestId("provider-capacity-not-configured")).toBeNull();
  });
});
