"use client";

import { useExpiryWatcher } from "./useExpiryWatcher";

/** Component form of `useExpiryWatcher`, so AuthProvider can load it lazily once a session has been seen. */
export default function ExpiryWatcher(props: { authenticated: boolean; settled: boolean }) {
  useExpiryWatcher(props);
  return null;
}
