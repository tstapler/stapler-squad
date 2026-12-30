import { Code, ConnectError } from "@connectrpc/connect";
import type { Transport } from "@connectrpc/connect";
import { isOwnerSignInRequired, onOwnerSignInNeeded, withOwnerSignIn } from "../ownerSignIn";

const refusal = () =>
  new ConnectError("sign in to do this: it is reserved for the owner", Code.PermissionDenied, {
    "X-Stapler-Owner-Sign-In": "required",
  });

function transportFailing(...errors: Error[]) {
  const unary = jest.fn(async () => {
    const err = errors.shift();
    if (err) throw err;
    return "done";
  });
  const transport = withOwnerSignIn({ unary, stream: jest.fn() } as unknown as Transport);
  const call = () => (transport.unary as unknown as () => Promise<string>)();
  return { call, unary };
}

describe("withOwnerSignIn", () => {
  let remove: () => void = () => {};
  afterEach(() => remove());

  it("completes the refused call after the user signs in", async () => {
    const prompt = jest.fn(async () => true);
    remove = onOwnerSignInNeeded(prompt);
    const { call, unary } = transportFailing(refusal());

    await expect(call()).resolves.toBe("done");
    expect(prompt).toHaveBeenCalledTimes(1);
    expect(unary).toHaveBeenCalledTimes(2);
  });

  it("keeps the refusal when the user cancels or nothing can prompt", async () => {
    const unprompted = transportFailing(refusal());
    await expect(unprompted.call()).rejects.toThrow("reserved for the owner");

    remove = onOwnerSignInNeeded(async () => false);
    const cancelled = transportFailing(refusal());
    await expect(cancelled.call()).rejects.toThrow("reserved for the owner");
    expect(cancelled.unary).toHaveBeenCalledTimes(1);
  });

  it("asks once for calls refused together", async () => {
    const prompt = jest.fn(async () => true);
    remove = onOwnerSignInNeeded(prompt);
    const first = transportFailing(refusal());
    const second = transportFailing(refusal());

    await Promise.all([first.call(), second.call()]);
    expect(prompt).toHaveBeenCalledTimes(1);
  });

  it("leaves other errors alone", async () => {
    const prompt = jest.fn(async () => true);
    remove = onOwnerSignInNeeded(prompt);
    const { call } = transportFailing(new ConnectError("agents may not", Code.PermissionDenied));

    await expect(call()).rejects.toThrow("agents may not");
    expect(prompt).not.toHaveBeenCalled();
  });

  it("recognises the refusal when a transport drops the header", () => {
    expect(isOwnerSignInRequired(new ConnectError(refusal().rawMessage, Code.PermissionDenied))).toBe(true);
  });
});
