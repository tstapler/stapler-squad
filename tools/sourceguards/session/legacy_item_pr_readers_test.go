package sessionguards

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// Backlog-side twin of legacy_pr_readers_test.go. An item stores one PR in the
// scalars PrNumber / PrURL, but its sessions can now hold several. A file that
// names the scalars must record why that is still right.
const (
	// itemPRsSeam: reads the item's PR set through the PRSetReader seam.
	itemPRsSeam = "via-itemPRs"
	// itemScalarOK: the single stored PR is what this code wants; the reason says why.
	itemScalarOK = "scalar-ok"
)

type itemPRReader struct{ disposition, reason string }

// legacyItemPRReaders lists every non-test Go file that names the item scalars.
// No file reads the set yet, so each is scalar-ok today; a file moves to
// itemPRsSeam when its reads go through itemPRs.
var legacyItemPRReaders = map[string]itemPRReader{
	"session/flowstore/markers.go":                                {itemScalarOK, "flow-marker rows carry their own PR number (analytics), not the item scalar"},
	"session/markerstore/markers.go":                              {itemScalarOK, "flow-marker rows carry their own PR number (analytics), not the item scalar"},
	"session/sessionpr/ent_repository_session_pr_guard.go":        {itemScalarOK, "guard view flags an item scalar no link or tombstone represents, the same rule as the backfill"},
	"server/mcp/backlogtools/tools_backlog_pr.go":                 {itemScalarOK, "pr_pending reassignment guard compares the one tracked PR number"},
	"server/mcp/backlogtools/tools_stuck_report.go":               {itemPRsSeam, "report lists the whole item PR set under reader:backlog; the CI cross-check still targets the tracked scalar"},
	"server/services/debugseed/backlog_debug_seed_handler.go":     {itemScalarOK, "debug seed writes the scalars onto a fixture item"},
	"server/services/forwardsync/backlog_github_forward_sync.go":  {itemScalarOK, "close comment links the item's tracked PR URL"},
	"server/services/forwardsync/backlog_github_progress_sync.go": {itemPRsSeam, "review comment lists the whole item PR set under reader:backlog; the tracked URL is the flag-off fallback"},
	"server/services/backlogsvc/backlogproto/item.go":             {itemScalarOK, "maps the stored scalars onto the item proto"},
	"server/services/backlogsvc/backlogproto/stuck.go":            {itemScalarOK, "maps stored rows onto the stuck-item proto"},
	"server/services/backlogsvc/backlog_service_lifecycle.go":     {itemScalarOK, "request validation for the explicit PR link/reassign RPC"},
	"server/services/backlogsvc/steer/pr_fix_prompt_cap.go":       {itemScalarOK, "scopes the durable prompt count to the one tracked PR the steer is keyed on"},
	"server/services/backlogsvc/steer/pr_fix_steer.go":            {itemScalarOK, "derives the steering link key from the tracked PR URL"},
	"server/services/backlogsvc/steer/ship.go":                    {itemScalarOK, "ship refuses an item that already tracks a PR"},
	"server/services/backlogsvc/steer/ship_status.go":             {itemScalarOK, "reports the tracked PR URL in the ship status"},
	"server/services/backlogsvc/backlog_service_triage.go":        {itemScalarOK, "PR-fix prompt text names the tracked PR"},
	"server/services/prs/pr_creation_service.go":                  {itemScalarOK, "fills the CreatePullRequest response proto, not an item"},
	"session/backlog_item_pr_mirror.go":                           {itemScalarOK, "writes the scalar mirror from ActivePR of the set; the set never reads it back"},
	"session/backlog_item_prs.go":                                 {itemPRsSeam, "the seam itself: the scalar is only the unrepresented-legacy fallback input"},
	"session/backlog/backlog_lifecycle.go":                        {itemScalarOK, "merge check on the item's tracked PR number"},
	"session/backlog/backlog_lifecycle_merge_hold.go":             {itemPRsSeam, "disarms the whole item PR set of open items; the tracked URL also covers items whose set is empty or closed"},
	"session/backlog/backlog_lifecycle_pr.go":                     {itemScalarOK, "pr_pending reconciler is keyed on the item's tracked PR"},
	"session/backlog/backlog_lifecycle_pr_cross_repo.go":          {itemScalarOK, "reconciler paths for a tracked PR in another repo"},
	"session/domain/backlog.go":                                   {itemScalarOK, "domain field definitions and their doc comments"},
	"session/domain/backlogdto/backlog_item.go":                   {itemScalarOK, "backlog item DTOs carrying the stored columns"},
	"session/domain/backlogdto/stuck.go":                          {itemScalarOK, "stuck-state row DTO carrying the stored columns"},
	"session/backlogstore/backfill.go":                            {itemScalarOK, "BackfillMissingPRNumbers derives pr_number from the stored pr_url of pr_pending rows"},
	"session/backlogstore/status_writers.go":                      {itemScalarOK, "the PR-fields transition writes the stored PR columns together with the status"},
	"session/backlogstore/mappers.go":                             {itemScalarOK, "persistence mapping of the stored columns"},
	"session/backlogstore/item_reads_guidance.go":                 {itemScalarOK, "persistence mapping of the stored columns onto the summary DTO"},
	"session/backlogstore/item_update.go":                         {itemScalarOK, "applies an explicit item update's PR columns and lists them as updated fields"},
	"session/backlogstore/stuck_queries.go":                       {itemScalarOK, "stuck-state rows carry the item's stored PR columns"},
	"session/sessionpr/session_pr_backfill.go":                    {itemScalarOK, "backfill imports the stored scalar into links"},
	"session/storage.go":                                          {itemScalarOK, "PR reassignment guard compares the stored scalar"},
}

var legacyItemPRFieldRe = regexp.MustCompile(`\b(PrNumber|PrURL)\b`)

func filesNamingItemPRScalars(t *testing.T, root string) []string {
	t.Helper()
	var found []string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		if d.IsDir() {
			if skippedLegacyScanDirs[d.Name()] || rel == filepath.Join("session", "ent") {
				return fs.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		src, readErr := os.ReadFile(path)
		if readErr != nil {
			return readErr
		}
		if legacyItemPRFieldRe.Match(src) {
			found = append(found, filepath.ToSlash(rel))
		}
		return nil
	})
	require.NoError(t, err)
	sort.Strings(found)
	return found
}

func TestLegacyItemPRReaders_ShouldMatchAllowList_WhenGreppingPrNumberPrURL(t *testing.T) {
	t.Parallel()
	found := filesNamingItemPRScalars(t, moduleRoot(t))

	foundSet := make(map[string]bool, len(found))
	var unlisted []string
	for _, f := range found {
		foundSet[f] = true
		if _, ok := legacyItemPRReaders[f]; !ok {
			unlisted = append(unlisted, f)
		}
	}
	var stale, malformed []string
	for f, r := range legacyItemPRReaders {
		if r.disposition != itemPRsSeam && r.disposition != itemScalarOK {
			malformed = append(malformed, f+": unknown disposition "+r.disposition)
		}
		if r.reason == "" {
			malformed = append(malformed, f+": missing reason")
		}
		if !foundSet[f] {
			stale = append(stale, f)
		}
	}
	sort.Strings(stale)
	sort.Strings(malformed)

	require.Empty(t, unlisted, "these files now name the item scalars PrNumber/PrURL, which show one PR while an item's "+
		"sessions can hold several: add a file to legacyItemPRReaders only with a disposition (via-itemPRs, or scalar-ok with a reason).")
	require.Empty(t, stale, "these allow-list entries no longer name the item scalars; remove them")
	require.Empty(t, malformed)
}
