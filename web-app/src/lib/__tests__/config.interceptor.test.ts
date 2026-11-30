import { Code, ConnectError } from "@connectrpc/connect";
import type { UnaryRequest } from "@connectrpc/connect";
import { markSessionAuthenticated, onSessionExpired } from "@/lib/auth/authEvents";
import { createAuthInterceptor } from "../config";

jest.mock("@/lib/nav", () => jest.requireActual("@/lib/nav/impl.memory"));
// eslint-disable-next-line @typescript-eslint/no-require-imports
const { assignedLocations } = require("@/lib/nav/impl.memory") as { assignedLocations: string[] };

function failWith(code: Code, url = "http://localhost/api/session.v1.SessionService/ListSessions") {
  const call = createAuthInterceptor()(async () => {
    throw new ConnectError("nope", code);
  });
  return call({ url } as UnaryRequest).catch((e) => e);
}

describe("createAuthInterceptor", () => {
  beforeEach(() => {
    assignedLocations.length = 0;
    markSessionAuthenticated();
    window.history.pushState(null, "", "/sessions/abc?tab=diff#term");
  });

  it("interceptor_should_AssignLoginWithReasonExpiredAndValidatedNext_When_UnauthenticatedError", async () => {
    const err = await failWith(Code.Unauthenticated);

    expect(err).toBeInstanceOf(ConnectError);
    expect(assignedLocations).toEqual(["/login?reason=expired&next=%2Fsessions%2Fabc%3Ftab%3Ddiff%23term"]);
  });

  it("interceptor_should_DropNext_When_CurrentPathIsLoopingOrUnsafe", async () => {
    window.history.pushState(null, "", "/auth/local-login?code=c9");
    await failWith(Code.Unauthenticated);

    expect(assignedLocations).toEqual(["/login?reason=expired"]);
  });

  it("interceptor_should_NotNavigate_When_401FromAuthPath", async () => {
    await failWith(Code.Unauthenticated, "http://localhost/auth/status");

    expect(assignedLocations).toEqual([]);
  });

  it("interceptor_should_NavigateOnce_When_SecondUnauthenticatedInOneLoad", async () => {
    await failWith(Code.Unauthenticated);
    await failWith(Code.Unauthenticated);

    expect(assignedLocations).toHaveLength(1);
  });

  it("interceptor_should_NotNavigate_When_OnLoginPageOrOtherError", async () => {
    await failWith(Code.Internal);
    window.history.pushState(null, "", "/login");
    await failWith(Code.Unauthenticated);

    expect(assignedLocations).toEqual([]);
  });

  it("interceptor_should_FireAgain_When_ReauthenticatedBetween401s", async () => {
    const handler = jest.fn();
    const off = onSessionExpired(handler);

    await failWith(Code.Unauthenticated);
    markSessionAuthenticated();
    await failWith(Code.Unauthenticated);

    expect(handler).toHaveBeenCalledTimes(2);
    off();
  });

  it("interceptor_should_CallOverlayHandlerNotAssignLocation_When_HandlerRegistered", async () => {
    const handler = jest.fn();
    const off = onSessionExpired(handler);

    await failWith(Code.Unauthenticated);

    expect(handler).toHaveBeenCalledWith({ reason: "expired" });
    expect(assignedLocations).toEqual([]);
    off();
  });
});
