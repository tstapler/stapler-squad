package pipeline

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/session/backlog/internal/blktest"
	"github.com/tstapler/stapler-squad/session/domain/backlogdto"
	"github.com/tstapler/stapler-squad/session/ent"
)

// Custom pipeline modes must name done-N/fail-N by the stored number, not the slice position.
func TestCachingPipelineEngine_SlashCommandSet_should_UseStoredCriterionNumbers(t *testing.T) {
	t.Parallel()
	repo := &blktest.FakePipelineModeRepository{
		ListEnabledFn: func(context.Context) ([]*ent.PipelineMode, error) {
			return []*ent.PipelineMode{{
				Slug: "custom", DoneCommandTemplate: "criteria_index={{criteria_index}}", FailCommandTemplate: "criteria_index={{criteria_index}}",
			}}, nil
		},
	}
	cache := &pipelineModeCache{}
	require.NoError(t, cache.Load(context.Background(), repo))
	engine := &CachingPipelineEngine{repo: repo, cache: cache}

	files, err := engine.SlashCommandSet(&backlogdto.BacklogItemData{
		PipelineMode:       "custom",
		AcceptanceCriteria: `[{"index":0,"text":"a","status":"pending"},{"index":5,"text":"b","status":"pending"}]`,
	})
	require.NoError(t, err)
	require.Equal(t, "criteria_index=5", files["done-5.md"])
	require.Equal(t, "criteria_index=5", files["fail-5.md"])
	require.NotContains(t, files, "done-1.md")
}
