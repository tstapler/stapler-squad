package backlogproto

import (
	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/session/backlog/pipeline"
	"github.com/tstapler/stapler-squad/session/ent"
	"github.com/tstapler/stapler-squad/session/stagecfg"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// PipelineModeToProto converts an ent.PipelineMode to its proto representation,
// deriving content_hash on read from the row's live 9 content-template fields
// (in the same fixed field order session.ComputeContentHash's callers must
// always use — see pipeline_engine.go's pipelineModeCache.refresh). This is
// computed independently of pipelineModeCache/PipelineEngine.ContentHashFor
// so it is correct for disabled modes too, which never enter the
// ListEnabled-backed cache.
func PipelineModeToProto(pm *ent.PipelineMode) *sessionv1.PipelineMode {
	stageExecutors := parseStageExecutorsForProto(pm)
	return &sessionv1.PipelineMode{
		Id:                    pm.ID.String(),
		Slug:                  pm.Slug,
		Name:                  pm.Name,
		Description:           pm.Description,
		Enabled:               pm.Enabled,
		StatusCommandTemplate: pm.StatusCommandTemplate,
		DoneCommandTemplate:   pm.DoneCommandTemplate,
		FailCommandTemplate:   pm.FailCommandTemplate,
		ReviewCommandTemplate: pm.ReviewCommandTemplate,
		ShipCommandTemplate:   pm.ShipCommandTemplate,
		HelpCommandTemplate:   pm.HelpCommandTemplate,
		TriagePromptTemplate:  pm.TriagePromptTemplate,
		ReviewPromptTemplate:  pm.ReviewPromptTemplate,
		InitialPromptTemplate: pm.InitialPromptTemplate,
		CreatedAt:             timestamppb.New(pm.CreatedAt),
		UpdatedAt:             timestamppb.New(pm.UpdatedAt),
		ContentHash: pipeline.ComputeContentHash(
			pm.StatusCommandTemplate,
			pm.DoneCommandTemplate,
			pm.FailCommandTemplate,
			pm.ReviewCommandTemplate,
			pm.ShipCommandTemplate,
			pm.HelpCommandTemplate,
			pm.TriagePromptTemplate,
			pm.ReviewPromptTemplate,
			pm.InitialPromptTemplate,
		),
		StageExecutors:      stageExecutorsToProto(stageExecutors),
		StageExecutorHashes: stageExecutorHashesToProto(stageExecutors),
	}
}

// allStageRoles is the fixed iteration order for the DENSE
// stage_executor_hashes map built by stageExecutorHashesToProto — every role
// gets an entry below, whether or not it has a configured override.
var allStageRoles = [...]stagecfg.StageRole{
	stagecfg.StageRoleTriage,
	stagecfg.StageRoleReview,
	stagecfg.StageRoleWork,
}

// parseStageExecutorsForProto parses pm's stage_executors_json once, shared by
// stageExecutorsToProto and stageExecutorHashesToProto below. A parse error
// means a malformed column (should never happen since
// session.SerializeStageExecutors is the only writer) — logged and treated as
// no overrides configured rather than failing the whole response for one bad
// row.
func parseStageExecutorsForProto(pm *ent.PipelineMode) map[stagecfg.StageRole]stagecfg.PipelineStageExecutor {
	stageExecutors, err := stagecfg.ParseStageExecutors(pm.StageExecutorsJSON)
	if err != nil {
		log.WarningLog().Printf("[PipelineMode] failed to parse stage_executors_json for pipeline mode %s: %v — treating as empty", pm.ID, err)
		return map[stagecfg.StageRole]stagecfg.PipelineStageExecutor{}
	}
	return stageExecutors
}

// stageExecutorsToProto converts the already-parsed stage executor map to the
// proto map shape — sparse, only configured roles appear (unchanged from
// Task 1.2.2c's original behavior).
func stageExecutorsToProto(stageExecutors map[stagecfg.StageRole]stagecfg.PipelineStageExecutor) map[string]*sessionv1.PipelineStageExecutor {
	protoStageExecutors := make(map[string]*sessionv1.PipelineStageExecutor, len(stageExecutors))
	for role, executor := range stageExecutors {
		protoStageExecutors[string(role)] = &sessionv1.PipelineStageExecutor{
			Program: executor.Program,
			Model:   executor.Model,
		}
	}
	return protoStageExecutors
}

// stageExecutorHashesToProto computes a DENSE map<StageRole, hash> — an entry
// for all 3 roles on every mode, including unconfigured ones, hashed as the
// zero-value PipelineStageExecutor{} (ComputeExecutorHash("", "")). This is
// deliberately NOT the same shape as stageExecutorsToProto's sparse map: a
// sparse hash map would have no entry for an unconfigured role, and the
// frontend's per-session drift comparison (Task 5.2.4b) would then compare
// "no entry" against a real per-session hash, falsely flagging every
// ordinary default-executor session as drifted. See plan.md Story 5.2.4's
// Engineering-lens design note for the full rationale.
func stageExecutorHashesToProto(stageExecutors map[stagecfg.StageRole]stagecfg.PipelineStageExecutor) map[string]string {
	hashes := make(map[string]string, len(allStageRoles))
	for _, role := range allStageRoles {
		entry := stageExecutors[role] // zero-value PipelineStageExecutor{} when absent
		hashes[string(role)] = pipeline.ComputeExecutorHash(entry.Program, entry.Model)
	}
	return hashes
}

// StageExecutorsFromProto converts the wire map shape into the domain map
// keyed by session.StageRole. Key validation against the 3 known roles is
// Epic 1.3's responsibility (ValidatePipelineModeContent); this function
// performs no validation of its own.
func StageExecutorsFromProto(m map[string]*sessionv1.PipelineStageExecutor) map[stagecfg.StageRole]stagecfg.PipelineStageExecutor {
	if len(m) == 0 {
		return nil
	}
	out := make(map[stagecfg.StageRole]stagecfg.PipelineStageExecutor, len(m))
	for role, executor := range m {
		if executor == nil {
			continue
		}
		out[stagecfg.StageRole(role)] = stagecfg.PipelineStageExecutor{
			Program: executor.Program,
			Model:   executor.Model,
		}
	}
	return out
}
