"use client";
// +feature: backlog:epic-children-tab

import { useEffect, useState } from "react";

import { useBacklogService, type BacklogItem } from "@/lib/hooks/useBacklogService";
import { concurrencyState, lastPlanLogEntry, SUBTYPE_LABEL } from "@/lib/backlog/epicPlan";
import { getStatusLabel } from "@/lib/backlog/status";
import * as styles from "./DependenciesSection.css";

type EpicFields = Pick<
  BacklogItem,
  "id" | "itemType" | "planVersion" | "planLog" | "epicConcurrencyCap" | "updatedAt" | "status"
>;

/** Epic detail: the epic's children with subtype and status, the plan version and the in-flight cap. Renders nothing for a plain item. */
export function EpicChildrenTab({ item, onItemClick }: { item: EpicFields; onItemClick?: (itemId: string) => void }) {
  if (item.itemType !== "epic") return null;
  return <EpicChildrenBody epic={item} onItemClick={onItemClick} />;
}

function EpicChildrenBody({ epic, onItemClick }: { epic: EpicFields; onItemClick?: (itemId: string) => void }) {
  const { listBacklogItems } = useBacklogService();
  const [children, setChildren] = useState<BacklogItem[] | null>(null);
  const [open, setOpen] = useState(true);
  useEffect(() => {
    let cancelled = false;
    void listBacklogItems({ parentId: epic.id, includeTerminal: true, includeArchived: true })
      .then((rows) => {
        if (!cancelled) setChildren(rows);
      })
      .catch(() => {
        if (!cancelled) setChildren([]);
      });
    return () => {
      cancelled = true;
    };
  }, [epic.id, epic.updatedAt, epic.planVersion, listBacklogItems]);

  const rows = children ?? [];
  const { inFlight, cap } = concurrencyState(epic, rows);
  const lastEntry = lastPlanLogEntry(epic.planLog);
  return (
    <section className={styles.section} aria-label="Epic children" data-testid="epic-children">
      <div role="tablist" aria-label="Epic sections">
        <button
          type="button"
          role="tab"
          id="epic-children-tab"
          aria-selected={open}
          aria-controls="epic-children-panel"
          className={styles.depLink}
          onClick={() => setOpen((v) => !v)}
        >
          {/* analytics-exempt */}
          Children ({rows.length})
        </button>
      </div>
      <div role="tabpanel" id="epic-children-panel" aria-labelledby="epic-children-tab" hidden={!open}>
        <p className={styles.status} data-testid="epic-plan-version">
          Plan version {epic.planVersion ?? 1}
          {lastEntry ? ` — last change: ${lastEntry.reason}` : ""}
        </p>
        <p className={styles.status} data-testid="epic-concurrency">
          {inFlight}/{cap} in-flight
        </p>
        {children === null && <p className={styles.status}>Loading children…</p>}
        {children !== null && rows.length === 0 && <p className={styles.status}>No children yet — the planner has not decomposed this epic.</p>}
        <ul className={styles.list}>
          {rows.map((c) => (
            <li key={c.id} data-testid="epic-child-row">
              {onItemClick ? (
                <button type="button" className={styles.depLink} onClick={() => onItemClick(c.id)}>
                  {/* analytics-exempt */}
                  {c.title}
                </button>
              ) : (
                c.title
              )}
              <span className={styles.status} data-testid="epic-child-subtype">
                {SUBTYPE_LABEL[c.itemSubtype ?? ""] ?? "Task"}
              </span>
              <span className={styles.status}>{getStatusLabel(c.status)}</span>
              {c.needsSplit && <span className={styles.status}>needs split</span>}
            </li>
          ))}
        </ul>
      </div>
    </section>
  );
}
