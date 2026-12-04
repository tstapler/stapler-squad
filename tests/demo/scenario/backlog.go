package scenario

import "time"

func backlogBundle(ref time.Time) Bundle {
	const day = 24 * time.Hour
	item := func(id, title, desc, status string, prio int, created, updated time.Duration) BacklogItem {
		return BacklogItem{ID: id, Title: title, Description: desc, Status: status, Priority: prio, CreatedAt: ago(ref, created), UpdatedAt: ago(ref, updated)}
	}
	paginate := item("bl-2", "Paginate the order history endpoint", "Return 50 orders per page with a stable cursor.", "ready", 3, 5*day, 2*day)
	paginate.BlockedBy = "bl-3" // an unblocked ready item would be dispatched to an agent that cannot start
	return Bundle{
		Flags: []FlagSetting{{Name: "backlog", Enabled: true}},
		Backlog: []BacklogItem{
			item("bl-1", "Add retry budget to the checkout client", "Cap retries so a slow payment provider cannot exhaust the pool.", "idea", 2, 2*day, 2*day),
			item("bl-3", "Cache product search facets", "Facet counts are recomputed on every query.", "in_progress", 2, 4*day, day),
			paginate,
			item("bl-4", "Dark mode contrast fixes", "Several badges fail contrast in the dark palette.", "review", 1, 6*day, 20*time.Hour),
			item("bl-5", "Document the webhook signing scheme", "Add a how-to for verifying signatures.", "done", 1, 9*day, 5*day),
			item("bl-6", "Retry failed receipt emails", "Queue and retry receipts the mail provider rejects.", "done", 2, 24*day, 19*day),
			item("bl-7", "Add health checks to the pricing service", "Expose readiness and liveness probes.", "done", 2, 20*day, 12*day),
			item("bl-8", "Speed up the storefront build", "Cache dependencies between builds.", "done", 3, 13*day, 3*day),
		},
	}
}
