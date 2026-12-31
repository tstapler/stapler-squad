"use client";

import { lazyComponent } from "@/lib/lazy";
import { useAuth } from "@/lib/contexts/AuthContext";

const MoreSheetAuthRowBody = lazyComponent(() => import("./MoreSheetAuthRow").then((m) => ({ default: m.MoreSheetAuthRow })));

/** Loads the More sheet's session row only for a signed-in user with auth on (it renders nothing otherwise). */
export function MoreSheetAuthRow({ onSignedOut }: { onSignedOut: () => void }) {
  const { authEnabled, authenticated } = useAuth();
  if (!authEnabled || !authenticated) return null;
  return <MoreSheetAuthRowBody onSignedOut={onSignedOut} />;
}
