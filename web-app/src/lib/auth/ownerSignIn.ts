// Owner-only actions (waive a criterion, decide a plan) are refused until this browser holds a
// sign-in session, even on a server that otherwise needs no login. The shared transport asks the
// mounted prompt to sign the user in, then retries the call once.
import { Code, ConnectError } from "@connectrpc/connect";
import type { Transport } from "@connectrpc/connect";

/** Must match middleware.OwnerSignInHeader; the message is the fallback for transports that drop headers. */
const OWNER_SIGN_IN_HEADER = "x-stapler-owner-sign-in";
const OWNER_SIGN_IN_PHRASE = "it is reserved for the owner";

export function isOwnerSignInRequired(err: unknown): boolean {
  if (!(err instanceof ConnectError) || err.code !== Code.PermissionDenied) return false;
  return err.metadata.get(OWNER_SIGN_IN_HEADER) === "required" || err.rawMessage.includes(OWNER_SIGN_IN_PHRASE);
}

/** Resolves true once the browser is signed in, false when the user gives up. */
export type OwnerSignInPrompt = () => Promise<boolean>;

let prompt: OwnerSignInPrompt | null = null;
let pending: Promise<boolean> | null = null;

/** Registers the prompt (last one wins); returns the function that removes it. */
export function onOwnerSignInNeeded(fn: OwnerSignInPrompt): () => void {
  prompt = fn;
  return () => {
    if (prompt === fn) prompt = null;
  };
}

/** Calls refused while a prompt is open share it. With no prompt mounted the refusal stands. */
function requestOwnerSignIn(): Promise<boolean> {
  if (!prompt) return Promise.resolve(false);
  pending ??= prompt().finally(() => {
    pending = null;
  });
  return pending;
}

export function withOwnerSignIn(inner: Transport): Transport {
  return {
    unary: async (...args) => {
      try {
        return await inner.unary(...args);
      } catch (err) {
        if (!isOwnerSignInRequired(err) || !(await requestOwnerSignIn())) throw err;
        return inner.unary(...args);
      }
    },
    stream: (...args) => inner.stream(...args),
  };
}
