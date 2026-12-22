// Shared open / initial focus / Escape / backdrop / focus-restore coverage for dialogs migrated onto ModalFrame.
import React, { useRef, useState } from "react";
import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { HistoryMessagesModal } from "@/components/history/HistoryMessagesModal";
import { OnboardingModal } from "@/components/onboarding/OnboardingModal";
import { ShortcutHelpOverlay } from "@/components/shared/ShortcutHelpOverlay";
import { DebugMenu } from "../DebugMenu";
import { KeyboardShortcutOverlay } from "../KeyboardShortcutOverlay";

jest.mock("@connectrpc/connect", () => ({ createClient: jest.fn(() => ({})) }));
jest.mock("@/lib/api/transport", () => ({ getConnectTransport: () => ({}) }));
jest.mock("@connectrpc/connect-web", () => ({ createConnectTransport: jest.fn(() => ({})) }));
jest.mock("@/gen/session/v1/session_pb", () => ({ SessionService: {} }));
jest.mock("@/lib/config", () => ({ getApiBaseUrl: () => "http://localhost" }));
jest.mock("@/lib/contexts/OmnibarContext", () => ({ useOmnibar: () => ({ open: jest.fn() }) }));
jest.mock("@/lib/utils/notifications", () => ({
  getNotificationPreference: () => true,
  setNotificationPreference: jest.fn(),
  requestNotificationPermission: jest.fn(),
}));
jest.mock("@/lib/hooks/chordLabels", () => ({ useLayoutMap: () => ({}), chordLabel: () => ({ text: "x" }) }));
global.fetch = jest.fn(() => Promise.resolve({ json: () => Promise.resolve({ level: "INFO" }) })) as jest.Mock;

interface Case {
  name: string;
  dialogName: string | RegExp;
  overlayId: string;
  initialFocus: () => HTMLElement;
  render: (props: { onClose: () => void; triggerRef: React.RefObject<HTMLElement | null> }) => React.ReactElement;
}

const cases: Case[] = [
  {
    name: "HistoryMessagesModal",
    dialogName: /Conversation Messages/,
    overlayId: "history-messages-overlay",
    initialFocus: () => screen.getByPlaceholderText("Search in messages..."),
    render: ({ onClose }) => (
      <HistoryMessagesModal open messages={[]} messageSearchQuery="" onSearchChange={jest.fn()} onClose={onClose} />
    ),
  },
  {
    name: "OnboardingModal",
    dialogName: /One place for all your AI coding sessions/,
    overlayId: "onboarding-overlay",
    initialFocus: () => screen.getByLabelText("Skip onboarding"),
    render: ({ onClose }) => <OnboardingModal isOpen onClose={onClose} />,
  },
  {
    name: "KeyboardShortcutOverlay",
    dialogName: "Keyboard Shortcuts",
    overlayId: "keyboard-shortcuts-overlay",
    initialFocus: () => screen.getByLabelText("Search keyboard shortcuts"),
    render: ({ onClose }) => <KeyboardShortcutOverlay isOpen onClose={onClose} />,
  },
  {
    name: "ShortcutHelpOverlay",
    dialogName: "Keyboard Shortcuts",
    overlayId: "shortcut-help-overlay",
    initialFocus: () => screen.getByLabelText("Close shortcuts help"),
    render: ({ onClose }) => <ShortcutHelpOverlay isOpen onClose={onClose} />,
  },
  {
    name: "DebugMenu",
    dialogName: /Debug Menu/,
    overlayId: "debug-menu-overlay",
    initialFocus: () => screen.getByLabelText("Close debug menu"),
    render: ({ onClose, triggerRef }) => <DebugMenu isOpen onClose={onClose} triggerRef={triggerRef} />,
  },
];

const tick = () => act(async () => { await new Promise((r) => setTimeout(r, 0)); });

function Harness({ c }: { c: Case }) {
  const [open, setOpen] = useState(false);
  const ref = useRef<HTMLElement | null>(null);
  return (
    <>
      <button data-testid="opener" onClick={(e) => { ref.current = e.currentTarget; setOpen(true); }}>{/* analytics-exempt */}open</button>
      {open && c.render({ onClose: () => setOpen(false), triggerRef: ref })}
    </>
  );
}

describe.each(cases)("$name on ModalFrame", (c) => {
  it("opens as a named modal dialog with its initial focus", async () => {
    render(<Harness c={c} />);
    fireEvent.click(screen.getByTestId("opener"));
    expect(await screen.findByRole("dialog", { name: c.dialogName })).toHaveAttribute("aria-modal", "true");
    await waitFor(() => expect(c.initialFocus()).toHaveFocus());
  });

  it("closes on Escape and returns focus to the opener", async () => {
    render(<Harness c={c} />);
    const opener = screen.getByTestId("opener");
    opener.focus();
    fireEvent.click(opener);
    fireEvent.keyDown(await screen.findByRole("dialog"), { key: "Escape" });
    expect(screen.queryByRole("dialog")).toBeNull();
    await waitFor(() => expect(opener).toHaveFocus());
  });

  it("closes on a backdrop press", async () => {
    render(<Harness c={c} />);
    fireEvent.click(screen.getByTestId("opener"));
    await screen.findByRole("dialog");
    await tick();
    fireEvent.pointerDown(screen.getByTestId(c.overlayId));
    expect(screen.queryByRole("dialog")).toBeNull();
  });
});
