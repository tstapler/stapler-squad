import type { ReviewItem } from "@/gen/session/v1/types_pb";
import type { QueueDecisionApi } from "./QueueDecisionActions";
import type { QueueDetailMode } from "./queueDetailMode";

/** Everything the queue page hands the session detail to turn it into the queue detail (dense layout only). */
export interface QueueDetailConfig {
  mode: QueueDetailMode;
  item: ReviewItem;
  decisions: QueueDecisionApi;
  /** Called when the operator asks for the terminal in ask-first mode; the page stamps select timing here. */
  onOpenTerminal: () => void;
  nextTitle?: string;
}
