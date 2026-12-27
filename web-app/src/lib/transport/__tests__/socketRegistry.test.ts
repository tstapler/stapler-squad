import { closeAllClientSockets, registerSocketCloser } from "../socketRegistry";
import { createTerminalSocketPool } from "../terminal-socket-pool";
import { trackWatchSocket } from "../watch-ws-transport";

describe("socketRegistry", () => {
  afterEach(() => {
    jest.restoreAllMocks();
  });

  it("closeAllClientSockets_should_CallEachCloserOnceAndSwallowThrow_When_OneThrows", () => {
    const errorSpy = jest.spyOn(console, "error").mockImplementation(() => undefined);
    const thrower = jest.fn(() => {
      throw new Error("boom");
    });
    const other = jest.fn();
    const unregisterA = registerSocketCloser(thrower);
    const unregisterB = registerSocketCloser(other);

    expect(() => closeAllClientSockets()).not.toThrow();

    expect(thrower).toHaveBeenCalledTimes(1);
    expect(other).toHaveBeenCalledTimes(1);
    expect(errorSpy).toHaveBeenCalledTimes(1);
    unregisterA();
    unregisterB();
  });

  it("registerSocketCloser_should_NotCallUnregisteredCloser_When_UnregisterCalled", () => {
    const kept = jest.fn();
    const dropped = jest.fn();
    const unregisterKept = registerSocketCloser(kept);
    const unregisterDropped = registerSocketCloser(dropped);

    unregisterDropped();
    closeAllClientSockets();

    expect(kept).toHaveBeenCalledTimes(1);
    expect(dropped).not.toHaveBeenCalled();
    unregisterKept();
  });

  it("terminalPoolAndWatchTransport_should_CallOwnClosePathOnce_When_CloseAllClientSockets", () => {
    const pool = createTerminalSocketPool({ size: 1 });
    const disposeSpy = jest.spyOn(pool, "dispose");
    const watchSocket = { close: jest.fn(), addEventListener: jest.fn() };
    trackWatchSocket(watchSocket as unknown as WebSocket);

    closeAllClientSockets();

    expect(disposeSpy).toHaveBeenCalledTimes(1);
    expect(watchSocket.close).toHaveBeenCalledTimes(1);
  });

  it("terminalPool_should_NotBeClosedByRegistry_When_AlreadyDisposed", () => {
    const pool = createTerminalSocketPool({ size: 1 });
    pool.dispose();
    const disposeSpy = jest.spyOn(pool, "dispose");

    closeAllClientSockets();

    expect(disposeSpy).not.toHaveBeenCalled();
  });
});
