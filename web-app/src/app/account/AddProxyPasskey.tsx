"use client";
// +feature: auth:passkey-proxy-register

import { useEffect, useRef, useState } from "react";
import { registerPasskey } from "@/lib/auth/passkey";
import * as s from "./account.css";

// Local to this file on purpose: a helper module shared with the login page would become its own chunk and grow the initial bundle.
const PASSKEY_UNSUPPORTED = "Passkeys need HTTPS and a passkey-capable browser";

/** WebAuthn needs a secure context and `PublicKeyCredential`; without both the passkey buttons stay hidden. */
function passkeyCapable(): boolean {
  return typeof window !== "undefined" && window.isSecureContext && typeof PublicKeyCredential !== "undefined";
}

export interface RegistrationFailure {
  /** `cancelled` is the user dismissing the browser prompt: not an error, so no alert styling. */
  kind: "cancelled" | "failed";
  message: string;
}

// The server answers an unknown or mismatched origin with 403 "origin mismatch", "registration failed: ...validating origin" or "no valid rpID".
const ORIGIN_REJECTED = /origin mismatch|validating origin|no valid rpid/i;

/** Maps a thrown registration error to the message shown to the user. */
export function describeRegistrationError(error: unknown): RegistrationFailure {
  const name = error instanceof Error ? error.name : "";
  const message = error instanceof Error ? error.message : String(error);
  if (name === "NotAllowedError") return { kind: "cancelled", message: "Cancelled, try again" };
  if (name === "SecurityError") {
    return { kind: "failed", message: "This address cannot use passkeys (the browser rejected the site name)" };
  }
  if (ORIGIN_REJECTED.test(message)) return { kind: "failed", message: "This origin is not enabled for passkeys" };
  return { kind: "failed", message };
}

interface AddProxyPasskeyProps {
  /** Called after the server stored the passkey, so the list can reload. */
  onAdded: () => void;
}

/** Adds a passkey for the address in the address bar. Needs an existing signed-in session; no setup token. */
export function AddProxyPasskey({ onAdded }: AddProxyPasskeyProps) {
  const host = window.location.hostname;
  const [open, setOpen] = useState(false);
  const [working, setWorking] = useState(false);
  const [failure, setFailure] = useState<RegistrationFailure | null>(null);
  const [added, setAdded] = useState(false);
  const headingRef = useRef<HTMLHeadingElement>(null);
  const inFlight = useRef(false);

  useEffect(() => {
    if (open) headingRef.current?.focus();
  }, [open]);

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
      setOpen(false);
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
        <div className={s.modalOverlay} onClick={(e) => e.target === e.currentTarget && !working && close()}>
          <div className={s.modal} role="dialog" aria-modal="true" aria-labelledby="add-proxy-passkey-title">
            <h2 id="add-proxy-passkey-title" ref={headingRef} tabIndex={-1} className={s.modalTitle}>
              Add a passkey for {host}
            </h2>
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
          </div>
        </div>
      )}
    </div>
  );
}
