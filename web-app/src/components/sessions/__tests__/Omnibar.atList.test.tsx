/**
 * The "@" list shows aliases and reusable workflows: one keyboard cursor covers both, and
 * Escape closes the list before it closes the omnibar.
 */
import "./omnibarBaseMocks";
import React from "react";
import { render, screen, fireEvent, act } from "@testing-library/react";
import { resetDefaultRegistry } from "@/lib/omnibar";
import type { AliasEntry } from "@/lib/hooks/useAliases";
import { Omnibar } from "../Omnibar";
import {
  mockUsePathCompletions,
  mockUsePathHistory,
  mockUseAliases,
  defaultCompletions,
  makeHistoryFixture,
  typeAndDetect,
  SSQ_ALIAS,
} from "./omnibarTestFixtures";

const workflow = { id: "w1", slug: "ssq-plan", name: "Plan", description: "", command: "plan" };

beforeAll(() => {
  Element.prototype.scrollIntoView = jest.fn();
});

beforeEach(() => {
  jest
    .requireMock("@/lib/hooks/useAtCommandSuggestions")
    .useAtCommandSuggestions.mockImplementation(
      jest.requireActual("@/lib/hooks/useAtCommandSuggestions").useAtCommandSuggestions
    );
  jest.useFakeTimers();
  mockUsePathHistory.mockReturnValue(makeHistoryFixture());
  mockUsePathCompletions.mockReturnValue(defaultCompletions);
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

async function open(typed: string, aliases: AliasEntry[], workflows = [workflow]) {
  mockUseAliases.mockReturnValue({ aliases, loading: false, error: null, refetch: jest.fn() });
  const onClose = jest.fn();
  render(
    <Omnibar isOpen onClose={onClose} onCreateSession={jest.fn()} onNavigateToSession={jest.fn()} workflows={workflows} />
  );
  const input = screen.getByRole("combobox", { name: /session source input/i }) as HTMLInputElement;
  await typeAndDetect(input, typed);
  const press = async (key: string) => {
    await act(async () => {
      fireEvent.keyDown(input, { key });
      jest.advanceTimersByTime(200);
    });
  };
  return { input, onClose, press };
}

const selected = () => screen.queryAllByRole("option", { selected: true }).map((o) => o.textContent);

it.each([
  ["aliases only", [SSQ_ALIAS], []],
  ["workflows only", [], [workflow]],
  ["aliases and workflows", [SSQ_ALIAS], [workflow]],
])("Escape closes the @ list, then the omnibar (%s)", async (_, aliases, workflows) => {
  const { input, onClose, press } = await open("@", aliases, workflows);

  await press("Escape");
  expect(input.value).toBe("");
  expect(onClose).not.toHaveBeenCalled();

  await press("Escape");
  expect(onClose).toHaveBeenCalledTimes(1);
});

it("Escape on a partial @name widens back to the full list first", async () => {
  const { input, onClose, press } = await open("@ssq", []);

  await press("Escape");
  expect(input.value).toBe("@");
  expect(onClose).not.toHaveBeenCalled();
});

it("arrow keys move through aliases and then workflows", async () => {
  const { input, press } = await open("@ssq", [SSQ_ALIAS]);

  const onAlias = [expect.stringContaining(SSQ_ALIAS.description)];
  await press("ArrowDown");
  expect(selected()).toEqual(onAlias);
  await press("ArrowDown");
  expect(selected()).toEqual([expect.stringContaining("@ssq-plan")]);
  await press("ArrowUp");
  expect(selected()).toEqual(onAlias);
  await press("ArrowDown");
  await press("Enter");
  expect(input.value).toBe("@ssq-plan ");
});

it("Enter with nothing highlighted accepts the first suggestion", async () => {
  const { input, press } = await open("@ss", [SSQ_ALIAS]);

  await press("Enter");
  expect(input.value).toBe("@ssq ");
});
