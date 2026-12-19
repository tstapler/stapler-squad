const PREFIX_RE = /^\(\d+\+?\)\s/;
const FAVICON_ID = "ssq-attention-favicon";

export function formatAttentionCount(count: number): string {
  return count > 99 ? "99+" : String(count);
}

/** Title with a leading "(N) " when something needs the operator; idempotent. */
export function titleWithCount(title: string, count: number): string {
  const base = title.replace(PREFIX_RE, "");
  return count > 0 ? `(${formatAttentionCount(count)}) ${base}` : base;
}

function badgeDataUrl(count: number): string | null {
  const canvas = document.createElement("canvas");
  canvas.width = 32;
  canvas.height = 32;
  const ctx = canvas.getContext("2d");
  if (!ctx) return null; // jsdom without canvas: the title still carries the count
  ctx.fillStyle = "#d9480f";
  ctx.beginPath();
  ctx.arc(16, 16, 16, 0, Math.PI * 2);
  ctx.fill();
  ctx.fillStyle = "#fff";
  ctx.font = "bold 18px sans-serif";
  ctx.textAlign = "center";
  ctx.textBaseline = "middle";
  ctx.fillText(count > 99 ? "99" : String(count), 16, 17);
  return canvas.toDataURL("image/png");
}

/** Shows (count > 0) or removes a badge favicon; the app ships no favicon of its own. */
export function setAttentionFavicon(count: number): void {
  const existing = document.getElementById(FAVICON_ID);
  if (count <= 0) {
    existing?.remove();
    return;
  }
  const href = badgeDataUrl(count);
  if (!href) return;
  const link = (existing as HTMLLinkElement | null) ?? document.createElement("link");
  link.id = FAVICON_ID;
  link.rel = "icon";
  link.type = "image/png";
  link.href = href;
  if (!existing) document.head.appendChild(link);
}
