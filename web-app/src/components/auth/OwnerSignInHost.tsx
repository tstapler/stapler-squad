"use client";

import { useCallback, useEffect, useRef, useState } from "react";
import { onOwnerSignInNeeded } from "@/lib/auth/ownerSignIn";
import { lazyComponent } from "@/lib/lazy";

const OwnerSignInDialog = lazyComponent(() => import("./OwnerSignInDialog"));

/** Mounts the owner sign-in prompt the first time an owner-only action is refused. */
export function OwnerSignInHost() {
  const [open, setOpen] = useState(false);
  const settle = useRef<((signedIn: boolean) => void) | null>(null);

  useEffect(
    () =>
      onOwnerSignInNeeded(
        () =>
          new Promise<boolean>((resolve) => {
            settle.current = resolve;
            setOpen(true);
          }),
      ),
    [],
  );

  const done = useCallback((signedIn: boolean) => {
    setOpen(false);
    settle.current?.(signedIn);
    settle.current = null;
  }, []);

  return open ? <OwnerSignInDialog onDone={done} /> : null;
}
