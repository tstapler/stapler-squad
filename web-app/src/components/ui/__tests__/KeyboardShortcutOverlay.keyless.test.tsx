import { render, screen } from "@testing-library/react";
import { registry } from "@/lib/shortcuts/shortcutRegistry";
import { KeyboardShortcutOverlay } from "../KeyboardShortcutOverlay";

it("renders no kbd for a keyless shortcut", () => {
  const cleanup = registry.register("test:keyless", { label: "Keyless probe", context: "global", action: () => {} });
  render(<KeyboardShortcutOverlay isOpen onClose={() => {}} />);
  expect(screen.getByText("Keyless probe").parentElement!.querySelector("kbd")).toBeNull();
  cleanup();
});
