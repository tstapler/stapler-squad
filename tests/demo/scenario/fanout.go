package scenario

import (
	"fmt"
	"time"

	"github.com/tstapler/stapler-squad/tests/demo/scenario/fixtures"
)

// FanoutGroupID is the group the fanout scenario seeds; tour scenes open /fanout?groupId=<it>.
const FanoutGroupID = "demo-pricing"

// The variants are real worktree sessions, not records, so each column shows its own diff.
func fanoutBundle(_ time.Time) Bundle {
	// Group membership is carried as tags (web-app useFanoutService.ts), so /fanout?groupId=FanoutGroupID lists these three.
	variant := func(n int, letter, branch string, edits []fixtures.File) Terminal {
		return Terminal{
			ID: "fan-" + letter, Title: "pricing-cache-variant-" + letter, Transcript: "variant-" + letter + ".txt",
			Repo: repoPricing, Worktree: true, Branch: branch, Category: "Backend",
			Tags:  []string{"Fan-out", "Pricing", "fanout:" + FanoutGroupID, fmt.Sprintf("fanout-variant:%d", n)},
			Edits: edits,
		}
	}
	return Bundle{Terminals: []Terminal{
		variant(1, "a", "try/lru-cache", pricingLRUEdits()),
		variant(2, "b", "try/ttl-cache", pricingTTLEdits()),
		variant(3, "c", "try/singleflight", pricingSingleflightEdits()),
	}}
}
