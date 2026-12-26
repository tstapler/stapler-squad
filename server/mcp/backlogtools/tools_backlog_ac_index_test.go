package backlogtools

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	mcpgo "github.com/mark3labs/mcp-go/mcp"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/server/mcp/internal/mcptest"
	"github.com/tstapler/stapler-squad/session/backlog/pipeline"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/backlogdto"
)

var renderedCriterion = regexp.MustCompile(`(?m)(?:^|: |; )(\d+)[.:] (?:\[[^\]]*\] )?(crit-\w+)`)

// renderedIndexes extracts "crit-x" -> printed number from a rendered checklist.
func renderedIndexes(text string) map[string]int {
	out := map[string]int{}
	for _, m := range renderedCriterion.FindAllStringSubmatch(text, -1) {
		n, _ := strconv.Atoi(m[1])
		out[m[2]] = n
	}
	return out
}

// Every surface must print the same number for a criterion, and report_progress
// (and so done-N/fail-N) must address the criterion that number names.
func TestAcceptanceCriteriaNumbering_AgreesAcrossSurfaces(t *testing.T) {
	t.Parallel()
	for name, stored := range map[string]string{
		"contiguous": `[{"index":0,"text":"crit-a","status":"pending"},{"index":1,"text":"crit-b","status":"pending"}]`,
		"colliding":  `[{"index":3,"text":"crit-a","status":"pending"},{"index":3,"text":"crit-b","status":"pending"}]`,
		"gapped":     `[{"index":0,"text":"crit-a","status":"pending"},{"index":5,"text":"crit-b","status":"pending"}]`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			storage := mcptest.NewTestBacklogStorage(t)
			item, err := storage.CreateBacklogItem(ctx, backlogdto.BacklogItemData{
				Title: "numbering", AcceptanceCriteria: domain.AcCriteriaJSON(stored), Status: string(domain.BacklogStatusInProgress),
			})
			require.NoError(t, err)
			criteria, err := domain.ParseAcCriteria(item.AcceptanceCriteria)
			require.NoError(t, err)
			b := 1
			if name == "gapped" {
				b = 5
			}
			want := map[string]int{"crit-a": 0, "crit-b": b}

			h := &backlogHandlers{storage: storage}
			req := mcptest.MakeToolReq(map[string]interface{}{"item_id": item.ID})
			got, err := h.getBacklogItem(ctx, req)
			require.NoError(t, err)
			require.Equal(t, want, renderedIndexes(got.Content[0].(mcpgo.TextContent).Text), "get_backlog_item")

			var report strings.Builder
			writeAcceptanceCriteria(&report, item)
			require.Equal(t, want, renderedIndexes(report.String()), "stuck report")

			require.Equal(t, want, renderedIndexes(domain.BuildAcChecklist(criteria)), "initial prompt")

			require.Equal(t, want, renderedIndexes(unmetAcCriteriaError(item).Error()), "request_review rejection")
			require.Equal(t, want, renderedIndexes(pipeline.BuildHeadlessTriagePrompt(item, t.TempDir())), "triage prompt")
			require.Equal(t, want, renderedIndexes(pipeline.BuildHeadlessReviewPrompt(item, criteria, "diff", false, "", pipeline.ReviewContextExtras{})), "review prompt")

			dir := t.TempDir()
			require.NoError(t, pipeline.WriteSlashCommands(nil, item, dir))
			paths, err := filepath.Glob(filepath.Join(dir, ".claude", "commands", "backlog", "*-[0-9]*.md"))
			require.NoError(t, err)
			names := make([]string, 0, len(paths))
			for _, path := range paths {
				file := filepath.Base(path)
				names = append(names, file)
				body, err := os.ReadFile(path)
				require.NoError(t, err)
				_, n, _ := strings.Cut(strings.TrimSuffix(file, ".md"), "-")
				require.Contains(t, string(body), "criteria_index="+n, file)
			}
			slices.Sort(names)
			require.Equal(t, []string{"done-0.md", fmt.Sprintf("done-%d.md", b), "fail-0.md", fmt.Sprintf("fail-%d.md", b)}, names)

			callerCtx, _ := linkedSession(t, storage, item.ID, "work")
			res, err := h.reportProgress(callerCtx, mcptest.MakeToolReq(map[string]interface{}{
				"item_id": item.ID, "criteria_index": float64(want["crit-b"]), "status": "pass",
			}))
			require.NoError(t, err)
			require.False(t, res.IsError, "report_progress result")
			after, err := storage.GetBacklogItem(ctx, item.ID)
			require.NoError(t, err)
			updated, err := domain.ParseAcCriteria(after.AcceptanceCriteria)
			require.NoError(t, err)
			require.Equal(t, domain.AcStatusDone, updated[1].Status, "report_progress")
			require.Equal(t, domain.AcStatusPending, updated[0].Status, "report_progress")
		})
	}
}
