import { renderHook, waitFor } from "@testing-library/react";
import { useServerScrollDefault, resetServerScrollDefaultFetchedForTest } from "./useServerScrollDefault";
import { scrollSettings } from "@/lib/terminal/scrollOverride";

const getSessionDefaults = jest.fn();
jest.mock("@connectrpc/connect", () => ({ createClient: () => ({ getSessionDefaults }) }));
jest.mock("@/lib/api/transport", () => ({ getConnectTransport: () => ({}) }));
jest.mock("@/gen/session/v1/session_pb", () => ({ SessionService: {} }));

beforeEach(() => {
  localStorage.clear();
  resetServerScrollDefaultFetchedForTest();
  scrollSettings.setServerDefault("auto");
  getSessionDefaults.mockReset();
});

it("useServerScrollDefault_should_SeedScrollSettings_When_ServerSaysLocal", async () => {
  getSessionDefaults.mockResolvedValue({ defaults: { scrollMode: "local" } });
  renderHook(() => useServerScrollDefault());
  await waitFor(() => expect(scrollSettings.getOverride()).toBe("local"));
});

it("useServerScrollDefault_should_FetchOnce_When_MountedTwice", async () => {
  getSessionDefaults.mockResolvedValue({ defaults: { scrollMode: "tui" } });
  renderHook(() => useServerScrollDefault());
  renderHook(() => useServerScrollDefault());
  await waitFor(() => expect(scrollSettings.getOverride()).toBe("tui"));
  expect(getSessionDefaults).toHaveBeenCalledTimes(1);
});

it("useServerScrollDefault_should_KeepAuto_When_RpcFails", async () => {
  const spy = jest.spyOn(console, "error").mockImplementation(() => {});
  getSessionDefaults.mockRejectedValue(new Error("down"));
  renderHook(() => useServerScrollDefault());
  await waitFor(() => expect(spy).toHaveBeenCalled());
  expect(scrollSettings.getOverride()).toBe("auto");
  spy.mockRestore();
});
