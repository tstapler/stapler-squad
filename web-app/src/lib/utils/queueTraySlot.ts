import { useEffect, useState, type ReactNode } from "react";
import { notifyQueueTrayHeightChanged, subscribeQueueTrayHeight } from "./toastDock";

/**
 * The detail tray's slot: `undefined` while no tray is mounted, else what the deck wants shown there (`null` for
 * nothing). The tray renders it, so no portal is needed (react-dom would add about 1.6 KB to the initial chunk).
 */
let slot: ReactNode | undefined;

export function setQueueTraySlot(node: ReactNode | undefined): void {
  slot = node;
  notifyQueueTrayHeightChanged();
}

export const getQueueTraySlot = (): ReactNode | undefined => slot;
export const hasQueueTraySlot = (): boolean => slot !== undefined;

/** For the tray: marks the slot mounted for its lifetime and returns what the deck published into it. */
export function useQueueTraySlot(): ReactNode {
  const [node, setNode] = useState<ReactNode>(null);
  useEffect(() => {
    setQueueTraySlot(null);
    const sync = () => setNode(getQueueTraySlot());
    const off = subscribeQueueTrayHeight(sync);
    return () => {
      off();
      setQueueTraySlot(undefined);
    };
  }, []);
  return node;
}
