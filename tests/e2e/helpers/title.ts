/**
 * Matches a page title with or without the attention-count prefix ("(3) History - ..."). The prefix counts pending
 * decisions on the shared test server, so it depends on which specs ran before in the same worker.
 */
export function titleWithOptionalCount(title: string): RegExp {
  return new RegExp(`^(\\(\\d+\\) )?${title.replace(/[.*+?^${}()|[\]\\]/g, "\\$&")}$`);
}
