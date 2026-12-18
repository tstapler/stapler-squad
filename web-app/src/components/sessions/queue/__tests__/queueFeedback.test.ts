import { Code, ConnectError } from "@connectrpc/connect";
import { COPY, isAlreadyHandled, selectWriteGate, STALE_AFTER_SECONDS, WRITES_OFF_AFTER_SECONDS } from "../queueFeedback";

describe("selectWriteGate", () => {
  it("allows writes when online and fresh", () => {
    expect(selectWriteGate({ online: true, staleSeconds: null })).toEqual({ blocked: false });
  });

  it("blocks with Needs connection while offline, even when fresh", () => {
    expect(selectWriteGate({ online: false, staleSeconds: null })).toEqual({ blocked: true, reason: COPY.needsConnection });
  });

  it("offline outranks stale", () => {
    expect(selectWriteGate({ online: false, staleSeconds: 900 }).reason).toBe(COPY.needsConnection);
  });

  it("keeps writes on between the stale mark and the 4 minute cutoff", () => {
    expect(selectWriteGate({ online: true, staleSeconds: STALE_AFTER_SECONDS }).blocked).toBe(false);
    expect(selectWriteGate({ online: true, staleSeconds: WRITES_OFF_AFTER_SECONDS - 1 }).blocked).toBe(false);
  });

  it("blocks with Needs fresh data at the cutoff", () => {
    expect(selectWriteGate({ online: true, staleSeconds: WRITES_OFF_AFTER_SECONDS })).toEqual({ blocked: true, reason: COPY.needsFreshData });
  });
});

describe("isAlreadyHandled", () => {
  it.each([Code.NotFound, Code.AlreadyExists, Code.FailedPrecondition])("treats Connect code %d as handled elsewhere", (code) => {
    expect(isAlreadyHandled(new ConnectError("x", code))).toBe(true);
  });
  it.each([Code.Unavailable, Code.DeadlineExceeded, Code.Internal])("treats Connect code %d as a real failure", (code) => {
    expect(isAlreadyHandled(new ConnectError("x", code))).toBe(false);
  });
  it.each(["route not found", "could not be resolved", "already in use"])("does not trust the message text %q", (m) => {
    expect(isAlreadyHandled(new Error(m))).toBe(false);
  });
});
