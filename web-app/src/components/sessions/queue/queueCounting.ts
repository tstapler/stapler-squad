/** The one wording for queue position, used by the header, tray, rows and live announcements. */
export function itemPositionLabel(position: number, total: number): string {
  return `Item ${position} of ${total}`;
}
