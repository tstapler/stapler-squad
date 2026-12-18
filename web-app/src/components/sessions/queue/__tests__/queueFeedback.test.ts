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
  it.each(["approval not found", "Request already resolved", "no longer pending"])("treats %q as handled elsewhere", (m) => {
    expect(isAlreadyHandled(new Error(m))).toBe(true);
  });
  it.each(["network down", "deadline exceeded"])("treats %q as a real failure", (m) => {
    expect(isAlreadyHandled(new Error(m))).toBe(false);
  });
});
