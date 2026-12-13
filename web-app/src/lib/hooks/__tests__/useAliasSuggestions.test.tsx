import { render, renderHook, screen } from "@testing-library/react";
import { AliasPalette } from "@/components/ui/AliasPalette";
import type { AliasEntry } from "../useAliases";
import { useAliasSuggestions } from "../useAliasSuggestions";

const alias = (name: string, group = ""): AliasEntry =>
  ({ name, group, description: "", path: "", program: "" }) as AliasEntry;

// Ungrouped and grouped entries interleaved, as a config file may list them.
const aliases = [alias("api", "work"), alias("squad"), alias("blog", "home"), alias("web", "work"), alias("dotfiles")];

describe("useAliasSuggestions in bare @ browse mode", () => {
  it("highlights the alias that Enter and Tab accept at every index", () => {
    const { result } = renderHook(() => useAliasSuggestions("@", aliases));
    const accepted = result.current.filteredAliases;
    expect(accepted.map((a) => a.name)).toEqual(["squad", "dotfiles", "api", "web", "blog"]);

    const props = { aliases: accepted, input: "@", onSelect: () => {} };
    const { rerender } = render(<AliasPalette {...props} selectedIndex={0} />);
    accepted.forEach((expected, index) => {
      rerender(<AliasPalette {...props} selectedIndex={index} />);
      const rows = screen.getAllByTestId("alias-row");
      expect(rows[index].getAttribute("aria-selected")).toBe("true");
      expect(rows[index].textContent).toContain(`@${expected.name}`);
    });
    expect(screen.getAllByTestId("alias-group-header").map((h) => h.textContent)).toEqual(["WORK", "HOME"]);
  });
});
