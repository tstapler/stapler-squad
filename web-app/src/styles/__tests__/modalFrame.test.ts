/**
 * Ratchet: a modal, dialog, drawer or sheet is a `ModalFrame` (components/ui/ModalFrame.tsx), not a hand-rolled
 * `role="dialog"` / `aria-modal` / Radix Dialog. LEGACY lists files still on bespoke overlay code; it may only
 * shrink. Migrating a file means removing it here (the second test fails if a listed file no longer offends).
 * A justified permanent exception goes in ALLOWED with a one-line reason. See docs/how-to/add-a-modal.md.
 */
import * as fs from "fs";
import * as path from "path";

const SRC = path.resolve(__dirname, "../..");
const BESPOKE = /role=(?:"|\{[^}]*)dialog|aria-modal|@radix-ui\/react-(?:alert-)?dialog|from "vaul"/;
const PRIMITIVES = new Set(["components/ui/ModalFrame.tsx", "components/ui/Modal.tsx"]);

const ALLOWED: Record<string, string> = {
  "components/sessions/MinimalInputDiagnostics.tsx": "inline, non-modal diagnostics panel in the page flow (no backdrop, no focus trap); not an overlay",
  "components/sessions/BrowserTab.tsx": "in-flow result panel inside the tab body; role=dialog without aria-modal, never covers the page",
  "components/sessions/files/GoToLineDialog.tsx": "non-modal prompt anchored to the file toolbar (desktop dropdown); the outline panel shares its panel style",
  "components/sessions/files/OutlinePanel.tsx": "non-modal dropdown anchored under the file toolbar; the page behind stays interactive",
  "components/sessions/files/OpenTabsBar.tsx": "non-modal tab-list popover anchored to the tab strip",
  "app/review-queue/page.tsx": "the session-detail modal sits under the app header with the --rq-modal-* geometry from QueueModeFrame and routes Escape around the terminal; no ModalFrame variant expresses that",
};

const LEGACY = new Set<string>([
  "app/account/ModalDialog.tsx",
  "app/backlog/page.tsx",
  "app/history/page.tsx",
  "app/insights/SessionDetailDrawer.tsx",
  "components/artifacts/ArtifactsFilters.tsx",
  "components/auth/SessionExpiredDialog.tsx",
  "components/backlog/BacklogBulkActions.tsx",
  "components/backlog/BacklogFileBrowserModal.tsx",
  "components/backlog/BacklogTourModal.tsx",
  "components/backlog-flow/FlowDialog.tsx",
  "components/backlog/GateVerdictBox.tsx",
  "components/backlog/JulesDispatchDialog.tsx",
  "components/backlog/ReviewChangesModal.tsx",
  "components/backlog/VaguenessPromptModal.tsx",
  "components/command-bar/CommandBar.tsx",
  "components/history/HistoryMessagesModal.tsx",
  "components/onboarding/OnboardingModal.tsx",
  "components/pane/MobilePaneTabStrip.tsx",
  "components/pane/PaneTilingContainer.tsx",
  "components/pane/SessionPickerDialog.tsx",
  "components/rules/TemplateLibrary.tsx",
  "components/sessions/Omnibar.tsx",
  "components/shared/PullRequestDialogs.tsx",
  "components/shared/ShortcutHelpOverlay.tsx",
  "components/ui/DebugMenu.tsx",
  "components/ui/KeyboardShortcutOverlay.tsx",
  "components/ui/NotificationPanel.tsx",
  "components/unfinished/BacklogQueueSection.tsx",
  "components/unfinished/CommitPushModal.tsx",
  "components/unfinished/prs/PRActionBar.tsx",
  "components/unfinished/WorktreeDiffModal.tsx",
  "components/window/WindowOverview.tsx",
  "components/window/WorkspaceSessionSwitcher.tsx",
  "components/workflows/WorkflowRunDialog.tsx",
  "lib/hooks/useFocusTrap.ts",
]);

function sourceFiles(dir: string): string[] {
  return fs.readdirSync(dir, { withFileTypes: true }).flatMap((entry) => {
    const full = path.join(dir, entry.name);
    if (entry.isDirectory()) return entry.name === "node_modules" || entry.name === "__tests__" || entry.name === "gen" ? [] : sourceFiles(full);
    return /\.tsx?$/.test(entry.name) && !/\.(test|stories)\.tsx?$/.test(entry.name) ? [full] : [];
  });
}

const stripComments = (code: string): string => code.replace(/\/\*[\s\S]*?\*\//g, "").replace(/^\s*\/\/.*$/gm, "");

function bespokeFiles(): string[] {
  return sourceFiles(SRC)
    .map((file) => path.relative(SRC, file))
    .filter((rel) => !PRIMITIVES.has(rel) && BESPOKE.test(stripComments(fs.readFileSync(path.join(SRC, rel), "utf8"))));
}

describe("ModalFrame ratchet", () => {
  it("has no new hand-rolled modal outside the legacy and allowed lists", () => {
    const fresh = bespokeFiles().filter((rel) => !LEGACY.has(rel) && !(rel in ALLOWED));
    expect(fresh).toEqual([]);
  });

  it("has no stale legacy or allowed entry (remove files once they use ModalFrame)", () => {
    const found = new Set(bespokeFiles());
    const stale = [...LEGACY, ...Object.keys(ALLOWED)].filter((rel) => !found.has(rel));
    expect(stale).toEqual([]);
  });

  it.each([
    ['role="dialog"', '<div role="dialog" aria-labelledby="t" />'],
    ["aria-modal", '<div aria-modal="true" />'],
    ["a Radix Dialog import", 'import * as Dialog from "@radix-ui/react-dialog";'],
  ])("detects %s (the ratchet itself works)", (_label, source) => {
    expect(BESPOKE.test(source)).toBe(true);
  });
});
