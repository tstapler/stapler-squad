"use client";
// analytics-exempt
// +feature: ui-modal
// E2E fixture (tests/e2e/modal-cluster-a.spec.ts): each dialog migrated to ModalFrame in cluster A, opened by a button
// with static props so the layout can be checked in a real browser without the data each dialog normally needs.
import { useRef, useState, type ReactNode } from "react";
import { BackwardSyncConfirmDialog } from "@/components/settings/BackwardSyncConfirmDialog";
import { PiDisableWarningDialog } from "@/components/settings/PiDisableWarningDialog";
import { HostKeyTrustDialog } from "@/components/settings/HostKeyTrustDialog";
import { RestartTmuxServerConfirmDialog } from "@/components/system/RestartTmuxServerConfirmDialog";
import { BoardCompleteConfirmDialog } from "@/components/sessions/BoardCompleteConfirmDialog";
import { PathConfirmDialog } from "@/components/sessions/PathConfirmDialog";
import { NewShellDialog } from "@/components/sessions/NewShellDialog";
import { ImportPreviewDialog } from "@/components/sessions/ImportPreviewDialog";
import { TagEditor } from "@/components/sessions/TagEditor";
import { CreatePullRequestModal } from "@/components/sessions/CreatePullRequestModal";
import { WorkspaceSwitchModal } from "@/components/sessions/WorkspaceSwitchModal";
import { SessionActionDialog } from "@/components/sessions/SessionActionDialog";
import { TabSwitcherSheet } from "@/components/sessions/files/TabSwitcherSheet";
import { bufferReducer, initialBufferState, type BufferAction } from "@/lib/files/bufferReducer";
import type { Session } from "@/gen/session/v1/types_pb";
import type { ExternalSessionCandidateRef } from "@/gen/session/v1/import_pb";

const session = { id: "fixture-1", title: "Fixture session", branch: "feature/x", tags: ["a"] } as unknown as Session;
const candidate = { path: "/tmp/p", program: "claude", pid: 1, tmuxSession: "t", socketPath: "" } as unknown as ExternalSessionCandidateRef;
const open = (path: string): BufferAction[] => [
  { type: "open", path, sessionId: "fixture-1", pinned: true },
  { type: "markLoaded", path, token: "v1:1:1:x", readOnly: "none" },
];
const buffers = ["a.go", "pkg/b.go", "c.go", "d.go", "e.go", "f.go", "g.go", "h.go"].flatMap(open).reduce(bufferReducer, initialBufferState(10)).buffers;

type Id = "backward-sync" | "pi-disable" | "host-key" | "restart-tmux" | "board-complete" | "path-confirm" | "new-shell" | "import-preview"
  | "tag-editor" | "create-pr" | "workspace-switch" | "action-dialog" | "tab-switcher";
const IDS: Id[] = ["backward-sync", "pi-disable", "host-key", "restart-tmux", "board-complete", "path-confirm", "new-shell", "import-preview", "tag-editor", "create-pr", "workspace-switch", "action-dialog", "tab-switcher"];

export default function ModalClusterAPage() {
  const [openId, setOpenId] = useState<Id | null>(null);
  const [text, setText] = useState("");
  const actionOpener = useRef<HTMLButtonElement>(null);
  const close = () => setOpenId(null);
  const dialogs: Record<Id, ReactNode> = {
    "backward-sync": <BackwardSyncConfirmDialog sourceDisplayName="acme/widgets" itemCount={12} sampleTitles={["Fix flaky login test", "Update docs", "Bump deps", "Rename flag", "Drop shim"]} possiblyIncomplete onConfirm={close} onCancel={close} />,
    "pi-disable": <PiDisableWarningDialog onAcknowledge={close} onCancel={close} />,
    "host-key": <HostKeyTrustDialog host="build.example.internal" port={22} fingerprint="SHA256:k3jd93kfDJKS93kdjfKSJDF93kdjf93kk3jd93kfDJKS93kdjfKSJDF93kdjf93k" onTrust={close} onCancel={close} />,
    "restart-tmux": <RestartTmuxServerConfirmDialog sessionCount={7} clientVersion="3.5a" serverVersion="3.2" busy={false} onConfirm={close} onCancel={close} />,
    "board-complete": <BoardCompleteConfirmDialog sessionTitle="A session with a fairly long title that wraps" onConfirm={close} onCancel={close} />,
    "path-confirm": <PathConfirmDialog path="/home/user/code/a/very/long/path/that/does/not/exist/yet" onConfirm={close} onCancel={close} />,
    "new-shell": <NewShellDialog onSubmit={async () => close()} onCancel={close} defaultWorkingDir="/tmp" />,
    "import-preview": <ImportPreviewDialog candidate={candidate} onConfirm={close} onCancel={close} />,
    "tag-editor": <TagEditor tags={["alpha", "beta", "gamma", "delta", "epsilon", "zeta", "eta", "theta", "iota", "kappa"]} onSave={close} onCancel={close} sessionTitle="Fixture session" />,
    "create-pr": <CreatePullRequestModal session={session} isOpen onClose={close} draftPullRequest={async () => ({ title: "Add the thing", body: "Line one\n\nLine two\n\nLine three", baseBranch: "main", existingPrUrl: "", existingPrNumber: 0 }) as never} createPullRequest={async () => null} />,
    "workspace-switch": <WorkspaceSwitchModal sessionId="fixture-1" sessionName="Fixture session" baseUrl="" onClose={close} />,
    "action-dialog": (
      <SessionActionDialog title="Create Checkpoint" onClose={close} restoreFocusRef={actionOpener}>
        <p>Enter a label for this checkpoint:</p>
        <input aria-label="Checkpoint label" value={text} onChange={(e) => setText(e.target.value)} data-testid="action-dialog-input" />
        <div style={{ display: "flex", gap: 8, justifyContent: "flex-end", marginTop: 12 }}>
          {// analytics-exempt
          <button type="button" data-testid="action-dialog-save" onClick={close}>Save Checkpoint</button>}
        </div>
      </SessionActionDialog>
    ),
    "tab-switcher": <TabSwitcherSheet buffers={buffers} activeIndex={0} refusal={null} onSelect={close} onClose={() => undefined} onPin={() => undefined} onUnpin={() => undefined} onCloseOthers={() => undefined} onCopyPath={() => undefined} onDismiss={close} onGoToFiles={close} />,
  };
  return (
    <main style={{ padding: 16, minHeight: "200vh" }}>
      {IDS.map((id) => (
        // analytics-exempt
        <button key={id} ref={id === "action-dialog" ? actionOpener : undefined} type="button" data-testid={`open-${id}`} onClick={() => setOpenId(id)} style={{ display: "block", margin: 8 }}>
          Open {id}
        </button>
      ))}
      {openId && dialogs[openId]}
    </main>
  );
}
