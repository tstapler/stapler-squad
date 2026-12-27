package backlogproto

import (
	"testing"

	"github.com/stretchr/testify/assert"

	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/session/backlog/pipeline"
	"github.com/tstapler/stapler-squad/session/ent"
	"github.com/tstapler/stapler-squad/session/stagecfg"
)

func TestPipelineModeToProto(t *testing.T) {
	t.Parallel()
	pm := &ent.PipelineMode{
		ID: id1, Slug: "s", Name: "n", Description: "d", Enabled: true,
		StatusCommandTemplate: "1", DoneCommandTemplate: "2", FailCommandTemplate: "3", ReviewCommandTemplate: "4",
		ShipCommandTemplate: "5", HelpCommandTemplate: "6", TriagePromptTemplate: "7", ReviewPromptTemplate: "8",
		InitialPromptTemplate: "9", CreatedAt: t1, UpdatedAt: t2,
		StageExecutorsJSON: `{"review":{"program":"claude","model":"opus"}}`,
	}
	empty := pipeline.ComputeExecutorHash("", "")
	want := &sessionv1.PipelineMode{
		Id: id1.String(), Slug: "s", Name: "n", Description: "d", Enabled: true,
		StatusCommandTemplate: "1", DoneCommandTemplate: "2", FailCommandTemplate: "3", ReviewCommandTemplate: "4",
		ShipCommandTemplate: "5", HelpCommandTemplate: "6", TriagePromptTemplate: "7", ReviewPromptTemplate: "8",
		InitialPromptTemplate: "9", CreatedAt: ts(t1), UpdatedAt: ts(t2),
		ContentHash:    pipeline.ComputeContentHash("1", "2", "3", "4", "5", "6", "7", "8", "9"),
		StageExecutors: map[string]*sessionv1.PipelineStageExecutor{"review": {Program: "claude", Model: "opus"}},
		StageExecutorHashes: map[string]string{
			"triage": empty, "work": empty, "review": pipeline.ComputeExecutorHash("claude", "opus"),
		},
	}
	assertProtoEqual(t, want, PipelineModeToProto(pm))

	pm.StageExecutorsJSON = "{"
	got := PipelineModeToProto(pm)
	assert.Empty(t, got.StageExecutors, "a malformed column means no overrides")
	assert.Len(t, got.StageExecutorHashes, 3)

	assert.Nil(t, StageExecutorsFromProto(nil))
	assert.Equal(t,
		map[stagecfg.StageRole]stagecfg.PipelineStageExecutor{stagecfg.StageRoleWork: {Program: "p", Model: "m"}},
		StageExecutorsFromProto(map[string]*sessionv1.PipelineStageExecutor{"work": {Program: "p", Model: "m"}, "triage": nil}))
}
