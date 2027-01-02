import { act, renderHook } from "@testing-library/react";
import {
  clearSlashCommandsCache,
  SLASH_COMMANDS_DEBOUNCE_MS,
  SLASH_COMMANDS_TTL_MS,
  useSlashCommands,
} from "../useSlashCommands";

// jest.setup.js mocks this hook for every other suite.
jest.unmock("../useSlashCommands");

const mockList = jest.fn();
jest.mock("@connectrpc/connect", () => ({ createClient: () => ({ listSlashCommands: mockList }) }));
jest.mock("@/lib/api/transport", () => ({ getConnectTransport: () => ({}) }));

const reply = (name: string) => ({ commands: [{ name }] });
const names = (r: { current: ReturnType<typeof useSlashCommands> }) => r.current.commands.map((c) => c.name);
const wait = (ms: number) => act(async () => jest.advanceTimersByTime(ms));

beforeEach(() => {
  jest.useFakeTimers();
  clearSlashCommandsCache();
  mockList.mockReset().mockImplementation(async ({ targetDirectory }) => reply(targetDirectory));
});
afterEach(() => jest.useRealTimers());

function render(initial: string) {
  return renderHook(({ dir }) => useSlashCommands(dir), { initialProps: { dir: initial } });
}

it("scans once after typing stops", async () => {
  const { result, rerender } = render("/a");
  await wait(0);
  mockList.mockClear();

  for (const dir of ["/a/b", "/a/bc", "/a/bcd"]) {
    rerender({ dir });
    await wait(SLASH_COMMANDS_DEBOUNCE_MS - 1);
  }
  expect(mockList).not.toHaveBeenCalled();
  await wait(1);

  expect(mockList).toHaveBeenCalledTimes(1);
  expect(names(result)).toEqual(["/a/bcd"]);
});

it("reuses a listing until it expires", async () => {
  const first = render("/a");
  await wait(0);
  first.unmount();

  const second = render("/a");
  await wait(0);
  expect(names(second.result)).toEqual(["/a"]);
  expect(mockList).toHaveBeenCalledTimes(1);
  second.unmount();

  await wait(SLASH_COMMANDS_TTL_MS);
  render("/a");
  await wait(0);
  expect(mockList).toHaveBeenCalledTimes(2);
});

it("drops a reply for a directory that is no longer current", async () => {
  let answerOld: (v: unknown) => void = () => {};
  mockList.mockImplementationOnce(() => new Promise((resolve) => (answerOld = resolve)));
  const { result, rerender } = render("/old");

  rerender({ dir: "/new" });
  await wait(SLASH_COMMANDS_DEBOUNCE_MS);
  await act(async () => answerOld(reply("/old")));

  expect(names(result)).toEqual(["/new"]);
});

it("does not offer the previous directory's commands while loading the next", async () => {
  const { result, rerender } = render("/old");
  await wait(0);
  mockList.mockImplementation(() => new Promise(() => {}));

  rerender({ dir: "/new" });
  await wait(SLASH_COMMANDS_DEBOUNCE_MS);

  expect(names(result)).toEqual([]);
});
