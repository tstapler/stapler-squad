package backlogproto

import (
	"fmt"

	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/session/backlog/liveness"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/stagecfg"
	"github.com/tstapler/stapler-squad/session/workflowengine"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func EngineModeToProto(m workflowengine.EngineMode) sessionv1.WorkflowEngineMode {
	switch m {
	case workflowengine.ModeOff:
		return sessionv1.WorkflowEngineMode_WORKFLOW_ENGINE_MODE_OFF
	case workflowengine.ModeShadow:
		return sessionv1.WorkflowEngineMode_WORKFLOW_ENGINE_MODE_SHADOW
	case workflowengine.ModeEnforce:
		return sessionv1.WorkflowEngineMode_WORKFLOW_ENGINE_MODE_ENFORCE
	}
	return sessionv1.WorkflowEngineMode_WORKFLOW_ENGINE_MODE_UNSPECIFIED
}

func ProvenanceToProto(label string) sessionv1.WorkflowEngineConfigProvenance {
	switch label {
	case workflowengine.ConfigSeeded:
		return sessionv1.WorkflowEngineConfigProvenance_WORKFLOW_ENGINE_CONFIG_PROVENANCE_SEEDED
	case workflowengine.ConfigEdited:
		return sessionv1.WorkflowEngineConfigProvenance_WORKFLOW_ENGINE_CONFIG_PROVENANCE_EDITED
	}
	return sessionv1.WorkflowEngineConfigProvenance_WORKFLOW_ENGINE_CONFIG_PROVENANCE_UNSPECIFIED
}

func VerdictToProto(v workflowengine.VerdictStatus) sessionv1.WorkflowEngineSoakVerdict {
	switch v {
	case workflowengine.VerdictReady:
		return sessionv1.WorkflowEngineSoakVerdict_WORKFLOW_ENGINE_SOAK_VERDICT_READY
	case workflowengine.VerdictNotReady:
		return sessionv1.WorkflowEngineSoakVerdict_WORKFLOW_ENGINE_SOAK_VERDICT_NOT_READY
	case workflowengine.VerdictNeedsOwnerAck:
		return sessionv1.WorkflowEngineSoakVerdict_WORKFLOW_ENGINE_SOAK_VERDICT_NEEDS_OWNER_ACK
	}
	return sessionv1.WorkflowEngineSoakVerdict_WORKFLOW_ENGINE_SOAK_VERDICT_UNAVAILABLE
}

// GateSatisfactionToProto converts a session.GateSatisfactionData to its
// proto representation.
func GateSatisfactionToProto(rec *stagecfg.GateSatisfactionData) *sessionv1.GateSatisfactionRecord {
	out := &sessionv1.GateSatisfactionRecord{
		Id:          rec.ID.String(),
		ItemId:      rec.ItemID.String(),
		GateId:      rec.GateID.String(),
		Satisfied:   rec.Satisfied,
		SatisfiedBy: rec.SatisfiedBy,
		CreatedAt:   timestamppb.New(rec.CreatedAt),
	}
	if rec.SatisfiedAt != nil {
		out.SatisfiedAt = timestamppb.New(*rec.SatisfiedAt)
	}
	return out
}

// GateStatusToProto converts a session.GateStatus to its proto representation.
func GateStatusToProto(g domain.GateStatus) *sessionv1.GateStatus {
	return &sessionv1.GateStatus{
		GateId:      g.GateID,
		Kind:        string(g.Kind),
		Satisfied:   g.Satisfied,
		Description: g.Description,
		ActionHint:  g.ActionHint,
		ConfigError: g.ConfigError,
	}
}

// LivenessDefinitionToProto converts a session.LivenessDefinitionRecord
// (the no_ent_in_services-lint-compliant DTO — see that type's doc comment)
// to its proto representation. Nullable ms/count fields not applicable to
// the record's Kind are left at their proto zero value.
func LivenessDefinitionToProto(row *liveness.LivenessDefinitionRecord) *sessionv1.LivenessDefinition {
	msg := &sessionv1.LivenessDefinition{
		Id:        row.ID.String(),
		StageSlug: row.StageSlug,
		Kind:      row.Kind,
		Enabled:   row.Enabled,
		CreatedAt: timestamppb.New(row.CreatedAt),
		UpdatedAt: timestamppb.New(row.UpdatedAt),
	}
	if row.PipelineMode != nil {
		msg.PipelineMode = row.PipelineMode
	}
	if row.ExpectedDurationMs != nil {
		msg.ExpectedDurationMs = *row.ExpectedDurationMs
	}
	if row.StalenessMarginMs != nil {
		msg.StalenessMarginMs = *row.StalenessMarginMs
	}
	if row.MaxNoProgressDurationMs != nil {
		msg.MaxNoProgressDurationMs = *row.MaxNoProgressDurationMs
	}
	if row.CycleThreshold != nil {
		msg.CycleThreshold = *row.CycleThreshold
	}
	if row.CycleLookbackMs != nil {
		msg.CycleLookbackMs = *row.CycleLookbackMs
	}
	return msg
}

// StageToProto converts a session.StageData to its proto representation.
func StageToProto(sd *stagecfg.StageData) *sessionv1.BacklogStage {
	return &sessionv1.BacklogStage{
		Id:          sd.ID.String(),
		Slug:        sd.Slug,
		Name:        sd.Name,
		Description: sd.Description,
		IsEntry:     sd.IsEntry,
		IsTerminal:  sd.IsTerminal,
		Enabled:     sd.Enabled,
		CreatedAt:   timestamppb.New(sd.CreatedAt),
		UpdatedAt:   timestamppb.New(sd.UpdatedAt),
	}
}

// StageTransitionToProto converts a session.TransitionData to its proto
// representation, including its attached gates.
func StageTransitionToProto(td *stagecfg.TransitionData) *sessionv1.StageTransition {
	gates := make([]*sessionv1.TransitionGate, len(td.Gates))
	for i := range td.Gates {
		gates[i] = TransitionGateToProto(&td.Gates[i])
	}
	return &sessionv1.StageTransition{
		Id:            td.ID.String(),
		FromStageSlug: td.FromStageSlug,
		ToStageSlug:   td.ToStageSlug,
		Enabled:       td.Enabled,
		Gates:         gates,
		CreatedAt:     timestamppb.New(td.CreatedAt),
		UpdatedAt:     timestamppb.New(td.UpdatedAt),
	}
}

// TransitionGateToProto converts a session.GateData to its proto representation.
func TransitionGateToProto(g *stagecfg.GateData) *sessionv1.TransitionGate {
	return &sessionv1.TransitionGate{
		Id:           g.ID.String(),
		TransitionId: g.TransitionID.String(),
		Kind:         g.Kind,
		Config:       configMapToProto(g.Config),
		Stateful:     workflowengine.EffectiveGateStateful(domain.GateKind(g.Kind), g.Stateful),
		OrderIndex:   int32(g.OrderIndex),
		Enabled:      g.Enabled,
		CreatedAt:    timestamppb.New(g.CreatedAt),
		UpdatedAt:    timestamppb.New(g.UpdatedAt),
	}
}

// configMapToProto stringifies a persisted gate config's values for the
// wire's map<string,string> shape. Every value this package itself ever
// writes (via ConfigMapFromProto below) is already a string; a non-string
// value can only appear if something else wrote the row directly, so this
// stringifies defensively rather than dropping the key.
func configMapToProto(m map[string]interface{}) map[string]string {
	out := make(map[string]string, len(m))
	for k, v := range m {
		if s, ok := v.(string); ok {
			out[k] = s
			continue
		}
		out[k] = fmt.Sprintf("%v", v)
	}
	return out
}

// ConfigMapFromProto widens a wire map<string,string> into the
// map[string]interface{} shape session.GateCreateInput/GateUpdateInput and
// the ent JSON column expect.
func ConfigMapFromProto(m map[string]string) map[string]interface{} {
	out := make(map[string]interface{}, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}
