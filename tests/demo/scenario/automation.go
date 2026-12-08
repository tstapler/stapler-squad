package scenario

import "time"

// Tagging rules and workflows (a cron workflow is a trigger) are seeded over RPC.
func automationBundle(_ time.Time) Bundle {
	return Bundle{
		TaggingRules: []TaggingRule{
			{ID: "tr-1", Name: "Tag payments work", PathPattern: "payments", OutputTag: "Payments", Priority: 10},
			{ID: "tr-2", Name: "Tag infra work", PathPattern: "infra", OutputTag: "DevOps", Priority: 20},
		},
		Workflows: []Workflow{
			{Slug: "review-then-merge", Name: "Review then merge", Description: "Starts a session in checkout-service with /review", Command: "/review"},
			{Slug: "nightly-dependency-check", Name: "Nightly dependency check", Description: "Runs /deps every night at 03:00", Command: "/deps", Cron: "0 3 * * *"},
		},
	}
}
