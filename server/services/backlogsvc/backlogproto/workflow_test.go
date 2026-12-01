package backlogproto

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"

	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/session/backlog/liveness"
	"github.com/tstapler/stapler-squad/session/backlog/pipeline"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/ent"
	"github.com/tstapler/stapler-squad/session/stagecfg"
	"github.com/tstapler/stapler-squad/session/workflowengine"
)

var (
	id1 = uuid.MustParse("00000000-0000-0000-0000-000000000001")
	id2 = uuid.MustParse("00000000-0000-0000-0000-000000000002")
	id3 = uuid.MustParse("00000000-0000-0000-0000-000000000003")
)

func TestStageConfigConverters(t *testing.T) {
	t.Parallel()
	assertProtoEqual(t, &sessionv1.BacklogStage{
		Id: id1.String(), Slug: "s", Name: "n", Description: "d", IsEntry: true, IsTerminal: true, Enabled: true,
		CreatedAt: ts(t1), UpdatedAt: ts(t2),
	}, StageToProto(&stagecfg.StageData{
		ID: id1, Slug: "s", Name: "n", Description: "d", IsEntry: true, IsTerminal: true, Enabled: true, CreatedAt: t1, UpdatedAt: t2,
	}))

	gate := stagecfg.GateData{
		ID: id2, TransitionID: id1, Kind: "custom", Config: map[string]interface{}{"skill": "x", "n": 2},
		Stateful: true, OrderIndex: 3, Enabled: true, CreatedAt: t1, UpdatedAt: t2,
	}
	wantGate := &sessionv1.TransitionGate{
		Id: id2.String(), TransitionId: id1.String(), Kind: "custom", Config: map[string]string{"skill": "x", "n": "2"},
		Stateful: workflowengine.EffectiveGateStateful(domain.GateKind("custom"), true), OrderIndex: 3, Enabled: true,
		CreatedAt: ts(t1), UpdatedAt: ts(t2),
	}
	assertProtoEqual(t, wantGate, TransitionGateToProto(&gate))
	assertProtoEqual(t, &sessionv1.StageTransition{
		Id: id1.String(), FromStageSlug: "a", ToStageSlug: "b", Enabled: true, Gates: []*sessionv1.TransitionGate{wantGate},
		CreatedAt: ts(t3), UpdatedAt: ts(t4),
	}, StageTransitionToProto(&stagecfg.TransitionData{
		ID: id1, FromStageSlug: "a", ToStageSlug: "b", Enabled: true, Gates: []stagecfg.GateData{gate}, CreatedAt: t3, UpdatedAt: t4,
	}))
	assert.Equal(t, map[string]interface{}{"k": "v"}, ConfigMapFromProto(map[string]string{"k": "v"}))

	assertProtoEqual(t, &sessionv1.GateSatisfactionRecord{
		Id: id1.String(), ItemId: id2.String(), GateId: id3.String(), Satisfied: true, SatisfiedBy: "me",
		SatisfiedAt: ts(t2), CreatedAt: ts(t1),
	}, GateSatisfactionToProto(&stagecfg.GateSatisfactionData{
		ID: id1, ItemID: id2, GateID: id3, Satisfied: true, SatisfiedBy: "me", SatisfiedAt: &t2, CreatedAt: t1,
	}))
	assertProtoEqual(t, &sessionv1.GateStatus{
		GateId: "g", Kind: "k", Satisfied: true, Description: "d", ActionHint: "h", ConfigError: "e",
	}, GateStatusToProto(domain.GateStatus{GateID: "g", Kind: "k", Satisfied: true, Description: "d", ActionHint: "h", ConfigError: "e"}))
}

func TestLivenessDefinitionToProto(t *testing.T) {
	t.Parallel()
	assertProtoEqual(t, &sessionv1.LivenessDefinition{
		Id: id1.String(), StageSlug: "s", Kind: "k", Enabled: true, PipelineMode: ptr("m"), ExpectedDurationMs: 1,
		StalenessMarginMs: 2, MaxNoProgressDurationMs: 3, CycleThreshold: 4, CycleLookbackMs: 5,
		CreatedAt: ts(t1), UpdatedAt: ts(t2),
	}, LivenessDefinitionToProto(&liveness.LivenessDefinitionRecord{
		ID: id1, StageSlug: "s", Kind: "k", Enabled: true, PipelineMode: ptr("m"), ExpectedDurationMs: ptr(int64(1)),
		StalenessMarginMs: ptr(int64(2)), MaxNoProgressDurationMs: ptr(int64(3)), CycleThreshold: ptr(int32(4)),
		CycleLookbackMs: ptr(int64(5)), CreatedAt: t1, UpdatedAt: t2,
	}))
}

func TestEngineStatusEnums(t *testing.T) {
	t.Parallel()
	for in, want := range map[workflowengine.EngineMode]sessionv1.WorkflowEngineMode{
		workflowengine.ModeOff:        sessionv1.WorkflowEngineMode_WORKFLOW_ENGINE_MODE_OFF,
		workflowengine.ModeShadow:     sessionv1.WorkflowEngineMode_WORKFLOW_ENGINE_MODE_SHADOW,
		workflowengine.ModeEnforce:    sessionv1.WorkflowEngineMode_WORKFLOW_ENGINE_MODE_ENFORCE,
		workflowengine.EngineMode(99): sessionv1.WorkflowEngineMode_WORKFLOW_ENGINE_MODE_UNSPECIFIED,
	} {
		assert.Equal(t, want, EngineModeToProto(in), in)
	}
	for in, want := range map[string]sessionv1.WorkflowEngineConfigProvenance{
		workflowengine.ConfigSeeded: sessionv1.WorkflowEngineConfigProvenance_WORKFLOW_ENGINE_CONFIG_PROVENANCE_SEEDED,
		workflowengine.ConfigEdited: sessionv1.WorkflowEngineConfigProvenance_WORKFLOW_ENGINE_CONFIG_PROVENANCE_EDITED,
		"bogus":                     sessionv1.WorkflowEngineConfigProvenance_WORKFLOW_ENGINE_CONFIG_PROVENANCE_UNSPECIFIED,
	} {
		assert.Equal(t, want, ProvenanceToProto(in), in)
	}
	for in, want := range map[workflowengine.VerdictStatus]sessionv1.WorkflowEngineSoakVerdict{
		workflowengine.VerdictReady:         sessionv1.WorkflowEngineSoakVerdict_WORKFLOW_ENGINE_SOAK_VERDICT_READY,
		workflowengine.VerdictNotReady:      sessionv1.WorkflowEngineSoakVerdict_WORKFLOW_ENGINE_SOAK_VERDICT_NOT_READY,
		workflowengine.VerdictNeedsOwnerAck: sessionv1.WorkflowEngineSoakVerdict_WORKFLOW_ENGINE_SOAK_VERDICT_NEEDS_OWNER_ACK,
		"bogus":                             sessionv1.WorkflowEngineSoakVerdict_WORKFLOW_ENGINE_SOAK_VERDICT_UNAVAILABLE,
	} {
		assert.Equal(t, want, VerdictToProto(in), in)
	}
}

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
