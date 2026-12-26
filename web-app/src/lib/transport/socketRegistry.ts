// One place that can close this tab's own sockets. No auth imports: logout (AuthContext) calls it.

type SocketCloser = () => void;

const closers = new Set<SocketCloser>();

/** Registers a close path; returns the function that unregisters it. */
export function registerSocketCloser(fn: SocketCloser): () => void {
  // A fresh wrapper keeps two registrations of the same fn independent.
  const entry: SocketCloser = () => fn();
  closers.add(entry);
  return () => {
    closers.delete(entry);
  };
}

/** Calls every registered closer once; a throwing closer is logged and never stops the rest. */
export function closeAllClientSockets(): void {
  for (const closer of [...closers]) {
    try {
      closer();
    } catch (err) {
      console.error("socket closer failed", err);
    }
  }
}
