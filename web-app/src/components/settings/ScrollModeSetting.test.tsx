import { render, screen, waitFor, fireEvent } from "@testing-library/react";
import { ScrollModeSetting } from "./ScrollModeSetting";
import { scrollSettings } from "@/lib/terminal/scrollOverride";

const getSessionDefaults = jest.fn();
const updateGlobalDefaults = jest.fn();

jest.mock("@connectrpc/connect", () => ({
  createClient: () => ({ getSessionDefaults, updateGlobalDefaults }),
}));
jest.mock("@/lib/api/transport", () => ({ getConnectTransport: () => ({}) }));
jest.mock("@/gen/session/v1/session_pb", () => ({ SessionService: {} }));

beforeEach(() => {
  localStorage.clear();
  getSessionDefaults.mockReset().mockResolvedValue({ defaults: { program: "claude", tags: ["x"], scrollMode: "" } });
  updateGlobalDefaults.mockReset().mockResolvedValue({});
});

it("ScrollModeSetting_should_PersistLocalAndKeepOtherDefaults_When_Selected", async () => {
  render(<ScrollModeSetting />);
  const local = await screen.findByTestId("scroll-mode-option-local");
  await waitFor(() => expect(local).not.toBeDisabled());
  fireEvent.click(local);
  await waitFor(() => expect(updateGlobalDefaults).toHaveBeenCalled());
  const req = updateGlobalDefaults.mock.calls[0][0];
  expect(req.scrollMode).toBe("local");
  expect(req.program).toBe("claude");
  expect(req.tags).toEqual(["x"]);
  await waitFor(() => expect(scrollSettings.getOverride()).toBe("local"));
});

it("ScrollModeSetting_should_RevertAndShowError_When_SaveFails", async () => {
  updateGlobalDefaults.mockRejectedValue(new Error("boom"));
  render(<ScrollModeSetting />);
  const tui = await screen.findByTestId("scroll-mode-option-tui");
  await waitFor(() => expect(tui).not.toBeDisabled());
  fireEvent.click(tui);
  expect(await screen.findByRole("alert")).toBeTruthy();
  expect((screen.getByTestId("scroll-mode-option-auto") as HTMLInputElement).checked).toBe(true);
});
