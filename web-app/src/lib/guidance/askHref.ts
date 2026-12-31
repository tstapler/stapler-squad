/** Where a batched ask is answered. */
export const askHref = (id: string): string => `/review-queue?ask=${encodeURIComponent(id)}`;
