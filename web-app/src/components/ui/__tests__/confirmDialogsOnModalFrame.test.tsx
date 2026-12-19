/**
 * The small confirmation dialogs that moved onto ModalFrame (cluster A): each opens as a named modal, starts focus
 * where it always did, closes on Escape and a backdrop press, and gives focus back to its opener.
 */
import { useState } from "react";
import { act, fireEvent, render, screen } from "@testing-library/react";
import { BackwardSyncConfirmDialog } from "@/components/settings/BackwardSyncConfirmDialog";
import { PiDisableWarningDialog } from "@/components/settings/PiDisableWarningDialog";
import { HostKeyTrustDialog } from "@/components/settings/HostKeyTrustDialog";
import { RestartTmuxServerConfirmDialog } from "@/components/system/RestartTmuxServerConfirmDialog";
import { BoardCompleteConfirmDialog } from "@/components/sessions/BoardCompleteConfirmDialog";

jest.mock("@/lib/analytics", () => ({ useAnalytics: () => ({ track: jest.fn() }) }));

const settle = () => act(async () => { await new Promise((r) => setTimeout(r, 0)); });

interface Case {
  name: string;
  role: "dialog" | "alertdialog";
  heading: RegExp;
  overlay: string;
  initialFocus: string;
  render: (onClose: () => void) => React.ReactElement;
}

const cases: Case[] = [
  {
    name: "BackwardSyncConfirmDialog",
    role: "alertdialog",
    heading: /Reflect GitHub status back for Acme/,
    overlay: "backward-sync-confirm-overlay",
    initialFocus: "backward-sync-confirm-confirm",
    render: (onClose) => (
      <BackwardSyncConfirmDialog sourceDisplayName="Acme" itemCount={2} sampleTitles={["a", "b"]} possiblyIncomplete={false} onConfirm={jest.fn()} onCancel={onClose} />
    ),
  },
  {
    name: "PiDisableWarningDialog",
    role: "alertdialog",
    heading: /pi approval extension stays installed/,
    overlay: "pi-disable-warning-overlay",
    initialFocus: "pi-disable-warning-acknowledge",
    render: (onClose) => <PiDisableWarningDialog onAcknowledge={jest.fn()} onCancel={onClose} />,
  },
  {
    name: "HostKeyTrustDialog",
    role: "alertdialog",
    heading: /Verify host identity/,
    overlay: "host-key-trust-overlay",
    initialFocus: "host-key-trust-cancel",
    render: (onClose) => <HostKeyTrustDialog host="h" port={22} fingerprint="SHA256:x" onTrust={jest.fn()} onCancel={onClose} />,
  },
  {
    name: "RestartTmuxServerConfirmDialog",
    role: "alertdialog",
    heading: /Restart the tmux server\?/,
    overlay: "restart-tmux-confirm-overlay",
    initialFocus: "restart-tmux-confirm-confirm",
    render: (onClose) => (
      <RestartTmuxServerConfirmDialog sessionCount={2} clientVersion="3.5" serverVersion="3.4" busy={false} onConfirm={jest.fn()} onCancel={onClose} />
    ),
  },
  {
    name: "BoardCompleteConfirmDialog",
    role: "alertdialog",
    heading: /Stop .*Job.*\?/,
    overlay: "board-complete-confirm-overlay",
    initialFocus: "board-complete-confirm-confirm",
    render: (onClose) => <BoardCompleteConfirmDialog sessionTitle="Job" onConfirm={jest.fn()} onCancel={onClose} />,
  },
];

describe.each(cases)("$name on ModalFrame", (c) => {
  function Harness() {
    const [open, setOpen] = useState(false);
    return (
      <>
        <button onClick={() => setOpen(true)}>{/* analytics-exempt */}opener</button>
        {open && c.render(() => setOpen(false))}
      </>
    );
  }
  const open = async () => {
    render(<Harness />);
    const opener = screen.getByText("opener");
    opener.focus();
    fireEvent.click(opener);
    await settle();
    return opener;
  };

  it("opens as a named modal with initial focus on its safe or primary button", async () => {
    await open();
    const dialog = screen.getByRole(c.role, { name: c.heading });
    expect(dialog).toHaveAttribute("aria-modal", "true");
    expect(screen.getByTestId(c.initialFocus)).toHaveFocus();
  });

  it("closes on Escape and returns focus to the opener", async () => {
    const opener = await open();
    fireEvent.keyDown(screen.getByRole(c.role), { key: "Escape" });
    await settle();
    expect(screen.queryByRole(c.role)).toBeNull();
    expect(opener).toHaveFocus();
  });

  it("closes on a backdrop press but not on a press inside the panel", async () => {
    await open();
    fireEvent.pointerDown(screen.getByRole(c.role));
    expect(screen.queryByRole(c.role)).not.toBeNull();
    fireEvent.pointerDown(screen.getByTestId(c.overlay));
    await settle();
    expect(screen.queryByRole(c.role)).toBeNull();
  });
});

describe("RestartTmuxServerConfirmDialog while restarting", () => {
  it("ignores Escape and a backdrop press until the request ends", async () => {
    const onCancel = jest.fn();
    render(<RestartTmuxServerConfirmDialog sessionCount={1} clientVersion="3.5" serverVersion="3.4" busy onConfirm={jest.fn()} onCancel={onCancel} />);
    await settle();
    fireEvent.keyDown(screen.getByRole("alertdialog"), { key: "Escape" });
    fireEvent.pointerDown(screen.getByTestId("restart-tmux-confirm-overlay"));
    expect(onCancel).not.toHaveBeenCalled();
  });
});

describe("HostKeyTrustDialog on a phone", () => {
  it("is a bottom sheet at 600px and below", () => {
    window.matchMedia = jest.fn().mockReturnValue({ matches: true, addEventListener: jest.fn(), removeEventListener: jest.fn() }) as unknown as typeof window.matchMedia;
    render(<HostKeyTrustDialog host="h" port={22} fingerprint="SHA256:x" onTrust={jest.fn()} onCancel={jest.fn()} />);
    expect(screen.getByRole("alertdialog").className).toContain("sheet");
  });
});
