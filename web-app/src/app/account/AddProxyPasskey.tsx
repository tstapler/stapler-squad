"use client";
// +feature: auth:passkey-proxy-register

import { useRef, useState } from "react";
import { PASSKEY_UNSUPPORTED, PasskeyHttpError, passkeyCapable, registerPasskey } from "@/lib/auth/passkey";
import * as s from "./account.css";
import { ModalHeading } from "@/components/ui/ModalFrame";
import { ModalDialog } from "./ModalDialog";

export interface RegistrationFailure {
  /** `cancelled` is the user dismissing the browser prompt: not an error, so no alert styling. */
  kind: "cancelled" | "failed";
  message: string;
}

// Text fallback for an origin rejection that did not arrive as a 403 (the finish step reports "...validating origin").
const ORIGIN_REJECTED = /origin mismatch|validating origin|no valid rpid/i;

/** Maps a thrown registration error to the message shown to the user. */
export function describeRegistrationError(error: unknown): RegistrationFailure {
  const name = error instanceof Error ? error.name : "";
  const message = error instanceof Error ? error.message : String(error);
  if (name === "NotAllowedError") return { kind: "cancelled", message: "Cancelled, try again" };
  if (name === "SecurityError") {
    return { kind: "failed", message: "This address cannot use passkeys (the browser rejected the site name)" };
  }
  if (error instanceof PasskeyHttpError && error.status === 401) {
    return { kind: "failed", message: "Your session ended, sign in again" };
  }
  const rejected = error instanceof PasskeyHttpError ? error.status === 403 : ORIGIN_REJECTED.test(message);
  if (rejected || ORIGIN_REJECTED.test(message)) return { kind: "failed", message: "This origin is not enabled for passkeys" };
  return { kind: "failed", message: "Couldn't add the passkey. Try again." };
}

interface AddProxyPasskeyProps {
  /** The proxy address the passkey is stored under (`passkey_rp_id`), not the address bar. */
  host: string;
  /** Called after the server stored the passkey, so the list can reload. */
  onAdded: () => void;
}

/** Adds a passkey for the proxy address `host`. Needs an existing signed-in session; no setup token. */
export function AddProxyPasskey({ host, onAdded }: AddProxyPasskeyProps) {
  const [open, setOpen] = useState(false);
  const [working, setWorking] = useState(false);
  const [failure, setFailure] = useState<RegistrationFailure | null>(null);
  const [added, setAdded] = useState(false);
  const inFlight = useRef(false);

  if (!passkeyCapable()) return <p className={s.emptyState}>{PASSKEY_UNSUPPORTED}</p>;

  const close = () => {
    setOpen(false);
    setFailure(null);
  };

  const add = async () => {
    if (inFlight.current) return;
    inFlight.current = true;
    setWorking(true);
    setFailure(null);
    try {
      await registerPasskey();
      setAdded(true);
      close();
      onAdded();
    } catch (e) {
      setFailure(describeRegistrationError(e));
    } finally {
      inFlight.current = false;
      setWorking(false);
    }
  };

  return (
    <div>
      <button
        type="button"
        className={s.primaryButton}
        onClick={() => {
          setAdded(false);
          setOpen(true);
        }}
      >{/* analytics-exempt */}
        Add a passkey for {host}
      </button>
      <p role="status" className={s.emptyState}>{added ? `Passkey added for ${host}.` : ""}</p>
      {open && (
        <ModalDialog onClose={close} canClose={!working}>
          <ModalHeading className={s.modalTitle}>
            Add a passkey for {host}
          </ModalHeading>
          <p className={s.stepDesc}>
            This passkey works only at {host}. It lasts as long as you keep it, and you can remove it from this page.
          </p>
          {failure?.kind === "cancelled" && <p className={s.stepDesc} role="status">{failure.message}</p>}
          {failure?.kind === "failed" && <p className={s.errorText} role="alert">{failure.message}</p>}
          <div className={s.modalActions}>
            <button type="button" className={s.ghostButton} onClick={close} disabled={working}>{/* analytics-exempt */}
              Cancel
            </button>
            <button type="button" className={s.primaryButton} onClick={() => void add()} aria-disabled={working}>{/* analytics-exempt */}
              {working ? "Adding..." : "Add passkey"}
            </button>
          </div>
        </ModalDialog>
      )}
    </div>
  );
}
