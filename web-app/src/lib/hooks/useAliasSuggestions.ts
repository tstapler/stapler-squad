import { useMemo } from "react";
import type { AliasEntry } from "./useAliases";

/** Ungrouped first, then each group together in order of first appearance. */
function orderForBrowse(aliases: AliasEntry[]): AliasEntry[] {
  const groups = new Map<string, AliasEntry[]>([["", []]]);
  for (const alias of aliases) {
    const items = groups.get(alias.group);
    if (items) items.push(alias);
    else groups.set(alias.group, [alias]);
  }
  return Array.from(groups.values()).flat();
}

export function useAliasSuggestions(input: string, aliases: AliasEntry[]) {
  const isAliasBrowse = input === "@";
  const isAliasCompletion = /^@[\w-]+$/.test(input) && input.length > 1;

  const filteredAliases = useMemo(() => {
    if (!isAliasBrowse && !isAliasCompletion) return [];
    const partial = input.slice(1).toLowerCase();
    // Keyboard selection indexes this list, so the palette must show it in this order.
    if (!partial) return orderForBrowse(aliases);
    return aliases.filter(
      (a) =>
        a.name.toLowerCase().includes(partial) ||
        a.description.toLowerCase().includes(partial) ||
        a.group.toLowerCase().includes(partial)
    );
  }, [input, aliases, isAliasBrowse, isAliasCompletion]);

  function complete(alias: AliasEntry): string {
    return "@" + alias.name + " ";
  }

  return { isAliasBrowse, isAliasCompletion, filteredAliases, complete };
}
