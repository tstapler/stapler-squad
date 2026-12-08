/**
 * "Run as variants" must reach onCreateSession even when it is the last field changed:
 * handleSubmit's useCallback deps once omitted formState.fanoutCount.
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

beforeEach(() => {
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

it("submits the variant count when it is the last field changed", async () => {
  const onCreateSession = jest.fn().mockResolvedValue(undefined);
  const { input } = renderOmnibar({ onCreateSession });

  await typeAndDetect(input, "/home/user/projects");
  fireEvent.change(screen.getByPlaceholderText("my-feature-session"), { target: { value: "variants" } });
  await act(async () => {});
  fireEvent.change(screen.getByTestId("omnibar-fanout-count"), { target: { value: "3" } });
  await act(async () => {
    fireEvent.keyDown(input, { key: "Enter", ctrlKey: true });
  });

  expect(onCreateSession).toHaveBeenCalledWith(
    expect.objectContaining({ sessionType: "new_worktree", fanoutCount: 3 })
  );
});
