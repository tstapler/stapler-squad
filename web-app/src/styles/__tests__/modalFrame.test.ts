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
  "components/command-bar/CommandBar.tsx":
    "top-aligned palette that owns every key in a capture-phase listener (Escape means back one level, not dismiss); no top placement variant fits",
  "components/sessions/Omnibar.tsx":
    "top-aligned omnibar whose Escape is staged (dropdown, compose, creation mode, then close) and whose backdrop ignores clicks in compose mode",
};

const LEGACY = new Set<string>([
  "app/account/ModalDialog.tsx",
  "app/backlog/page.tsx",
  "app/history/page.tsx",
  "app/insights/SessionDetailDrawer.tsx",
  "app/review-queue/page.tsx",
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
  "components/history/HistoryMessagesModal.tsx",
  "components/onboarding/OnboardingModal.tsx",
  "components/rules/TemplateLibrary.tsx",
  "components/sessions/BoardCompleteConfirmDialog.tsx",
  "components/sessions/BrowserTab.tsx",
  "components/sessions/CreatePullRequestModal.tsx",
  "components/sessions/files/GoToLineDialog.tsx",
  "components/sessions/files/OpenTabsBar.tsx",
  "components/sessions/files/OutlinePanel.tsx",
  "components/sessions/files/TabSwitcherSheet.tsx",
  "components/sessions/ImportPreviewDialog.tsx",
  "components/sessions/MinimalInputDiagnostics.tsx",
  "components/sessions/NewShellDialog.tsx",
  "components/sessions/PathConfirmDialog.tsx",
  "components/sessions/queue/QueueFilterSheet.tsx",
  "components/sessions/ReviewQueuePanel.tsx",
  "components/sessions/SessionActionsOverflow.tsx",
  "components/sessions/SessionPeekModal.tsx",
  "components/sessions/TagEditor.tsx",
  "components/sessions/WorkspaceSwitchModal.tsx",
  "components/settings/BackwardSyncConfirmDialog.tsx",
  "components/settings/HostKeyTrustDialog.tsx",
  "components/settings/PiDisableWarningDialog.tsx",
  "components/shared/PullRequestDialogs.tsx",
  "components/shared/ShortcutHelpOverlay.tsx",
  "components/system/RestartTmuxServerConfirmDialog.tsx",
  "components/ui/DebugMenu.tsx",
  "components/ui/KeyboardShortcutOverlay.tsx",
  "components/ui/NotificationPanel.tsx",
  "components/unfinished/BacklogQueueSection.tsx",
  "components/unfinished/CommitPushModal.tsx",
  "components/unfinished/prs/PRActionBar.tsx",
  "components/unfinished/WorktreeDiffModal.tsx",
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
