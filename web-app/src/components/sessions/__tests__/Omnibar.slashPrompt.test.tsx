/**
 * Keys consumed by the First Prompt slash-command dropdown must not also reach the
 * omnibar modal handler (Tab cycles Session Type, Enter submits, Escape resets).
 */
import "./omnibarBaseMocks";
import React from "react";
import { screen, fireEvent, act } from "@testing-library/react";
import { resetDefaultRegistry } from "@/lib/omnibar";
import {
  mockUsePathCompletions,
  mockUsePathHistory,
  mockUseAliases,
  defaultCompletions,
  makeHistoryFixture,
  renderOmnibar,
  typeAndDetect,
} from "./omnibarTestFixtures";

jest.mock("@/lib/hooks/useAliasSuggestions", () => require("./omnibarTestFixtures").mockUseAliasSuggestionsWithLabelModule());

const slashResult = { commands: [{ name: "review", description: "Review", source: "builtin" }], isLoading: false };

beforeAll(() => {
  Element.prototype.scrollIntoView = jest.fn();
});

beforeEach(() => {
  // omnibarBaseMocks stubs both slash hooks inert; use real matching over one command.
  jest.requireMock("@/lib/hooks/useSlashCommands").useSlashCommands.mockReturnValue(slashResult);
  jest
    .requireMock("@/lib/hooks/useSlashCommandSuggestions")
    .useSlashCommandSuggestions.mockImplementation(
      jest.requireActual("@/lib/hooks/useSlashCommandSuggestions").useSlashCommandSuggestions
    );
  jest.useFakeTimers();
  mockUsePathHistory.mockReturnValue(makeHistoryFixture());
  mockUsePathCompletions.mockReturnValue({ ...defaultCompletions, pathExists: true, baseDirExists: true });
  mockUseAliases.mockReturnValue({ aliases: [], loading: false, error: null, refetch: jest.fn() });
  resetDefaultRegistry();
});

afterEach(() => {
  act(() => {
    jest.runOnlyPendingTimers();
  });
  jest.useRealTimers();
  jest.clearAllMocks();
  resetDefaultRegistry();
});

async function typeSlashPrompt() {
  const onCreateSession = jest.fn().mockResolvedValue(undefined);
  const onClose = jest.fn();
  const { input } = renderOmnibar({ onCreateSession, onClose });
  await typeAndDetect(input, "/home/user/projects");
  fireEvent.change(screen.getByPlaceholderText("my-feature-session"), { target: { value: "slash" } });
  const prompt = screen.getByLabelText(/First Prompt/) as HTMLTextAreaElement;
  fireEvent.change(prompt, { target: { value: "/rev" } });
  await act(async () => {});
  expect(screen.getByRole("listbox")).toBeInTheDocument();
  return { prompt, onCreateSession, onClose };
}

async function press(el: Element, key: string, init: object = {}) {
  await act(async () => {
    fireEvent.keyDown(el, { key, ...init });
  });
}

// The variants field only renders for the new_worktree session type.
const stillNewWorktree = () => expect(screen.getByTestId("omnibar-fanout-count")).toBeInTheDocument();

it("Tab accepts the command without cycling Session Type", async () => {
  const { prompt } = await typeSlashPrompt();
  await press(prompt, "Tab");
  expect(prompt.value).toBe("/review ");
  stillNewWorktree();
});

it("Enter accepts the highlighted command without submitting", async () => {
  const { prompt, onCreateSession } = await typeSlashPrompt();
  await press(prompt, "ArrowDown");
  await press(prompt, "Enter");
  expect(prompt.value).toBe("/review ");
  expect(onCreateSession).not.toHaveBeenCalled();
});

it("Enter with nothing highlighted accepts the top command without submitting", async () => {
  const { prompt, onCreateSession } = await typeSlashPrompt();
  await press(prompt, "Enter");
  expect(prompt.value).toBe("/review ");
  expect(onCreateSession).not.toHaveBeenCalled();
});

it("Cmd+Enter still submits and Shift+Enter is left to the textarea", async () => {
  const { prompt, onCreateSession } = await typeSlashPrompt();
  await press(prompt, "Enter", { shiftKey: true });
  expect(prompt.value).toBe("/rev");
  onCreateSession.mockClear();
  await press(prompt, "Enter", { metaKey: true });
  expect(onCreateSession).toHaveBeenCalledTimes(1);
});

it("Enter after a path that ends in a slash is not taken as a command", async () => {
  const { prompt } = await typeSlashPrompt();
  fireEvent.change(prompt, { target: { value: "tidy up src/" } });
  await act(async () => {});
  expect(screen.queryByRole("listbox")).not.toBeInTheDocument();
});

it("Escape only dismisses the dropdown", async () => {
  const { prompt, onClose } = await typeSlashPrompt();
  await press(prompt, "Escape");
  expect(screen.queryByRole("listbox")).not.toBeInTheDocument();
  expect(prompt).toBeInTheDocument();
  expect(prompt.value).toBe("/rev");
  expect(onClose).not.toHaveBeenCalled();
});
