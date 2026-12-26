package scenario

import "time"

// SendNotification stores the row and pushes it, so the history page is seeded over RPC.
// Listed oldest first: the page shows the last one sent on top.
func notificationsBundle(_ time.Time) Bundle {
	note := func(id, kind, session, title, message string) Notification {
		return Notification{ID: id, Type: "NOTIFICATION_TYPE_" + kind, Session: session, Title: title, Message: message}
	}
	return Bundle{Notifications: []Notification{
		note("n-3", "INPUT_REQUIRED", "autoscaling-tuning", "Waiting for input", "autoscaling-tuning has been idle for 15 minutes."),
		note("n-2", "TASK_COMPLETE", "search-index-rebuild", "Session finished", "search-index-rebuild finished with 3 files changed."),
		note("n-4", "ERROR", "storefront-dark-mode", "Build failed", "storefront-dark-mode stopped on 2 type errors."),
		note("n-1", "APPROVAL_NEEDED", "checkout-retry-logic", "Approval needed", "checkout-retry-logic wants to run git push."),
	}}
}
