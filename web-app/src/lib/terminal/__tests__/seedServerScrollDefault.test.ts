import { waitFor } from "@testing-library/react";
import { seedServerScrollDefault, resetServerScrollDefaultFetchedForTest } from "../seedServerScrollDefault";
import { scrollSettings } from "../scrollOverride";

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

it("seedServerScrollDefault_should_SeedScrollSettings_When_ServerSaysLocal", async () => {
  getSessionDefaults.mockResolvedValue({ defaults: { scrollMode: "local" } });
  seedServerScrollDefault();
  await waitFor(() => expect(scrollSettings.getOverride()).toBe("local"));
});

it("seedServerScrollDefault_should_FetchOnce_When_CalledTwice", async () => {
  getSessionDefaults.mockResolvedValue({ defaults: { scrollMode: "tui" } });
  seedServerScrollDefault();
  seedServerScrollDefault();
  await waitFor(() => expect(scrollSettings.getOverride()).toBe("tui"));
  expect(getSessionDefaults).toHaveBeenCalledTimes(1);
});

it("seedServerScrollDefault_should_KeepAuto_When_RpcFails", async () => {
  const spy = jest.spyOn(console, "error").mockImplementation(() => {});
  getSessionDefaults.mockRejectedValue(new Error("down"));
  seedServerScrollDefault();
  await waitFor(() => expect(spy).toHaveBeenCalled());
  expect(scrollSettings.getOverride()).toBe("auto");
  spy.mockRestore();
});
