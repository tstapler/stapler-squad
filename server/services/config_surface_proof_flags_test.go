package services

// Story 5.1.3: runtime proofs for feature flags whose production reader is a
// function this package can call. Every proof writes the flag through
// FeatureFlagService.UpdateFeatureFlag (the Features page's write path) into an
// isolated config, then asks the production reader and requires a different
// answer. Helpers carry the bkf prefix.

import (
	"context"
	"path/filepath"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/config"
	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/github"
	"github.com/tstapler/stapler-squad/server/services/claimcheck"
	"github.com/tstapler/stapler-squad/server/services/completionreview"
	"github.com/tstapler/stapler-squad/server/services/featureflags"
	"github.com/tstapler/stapler-squad/server/services/flagsvc"
	"github.com/tstapler/stapler-squad/server/services/forwardsync"
	"github.com/tstapler/stapler-squad/server/services/internal/svctest"
	"github.com/tstapler/stapler-squad/server/services/transcriptrpc"
	"github.com/tstapler/stapler-squad/session/backlog/mergehold"
	"github.com/tstapler/stapler-squad/session/hostclaim"
	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/instance/fields"
)

// bkfFlagWriter returns a setter that writes a flag through the production RPC
// into a config dir private to this test.
func bkfFlagWriter(t *testing.T) func(name string, on bool) {
	t.Helper()
	svctest.WithIsolatedStateDir(t)
	svc := flagsvc.NewFeatureFlagService()
	return func(name string, on bool) {
		t.Helper()
		require.NoError(t, flagUpdate(svc, name, on))
	}
}

func TestConfigSurfaceProof_EscapeEventsDBMigrate_ChangesMigrationEnabled(t *testing.T) {
	set := bkfFlagWriter(t)
	svctest.AssertConfigChangesBehavior(t, func(setting any) any {
		set(config.EscapeEventsDBMigrateFeatureFlag, setting.(bool))
		return config.LoadConfig().EscapeEventsDBMigrateEnabled()
	}, false, true)
}

func TestConfigSurfaceProof_FilesFlags_ChangeServerSideGates(t *testing.T) {
	set := bkfFlagWriter(t)
	for name, reader := range map[string]func(context.Context) bool{
		flagsvc.FilesEditingFlagName:    testFilesFlags().Editing,
		flagsvc.FilesViewerV2FlagName:   testFilesFlags().ViewerV2,
		flagsvc.FilesMergePhoneFlagName: testFilesFlags().MergePhone,
		flagsvc.FilesRangeReadFlagName:  testFilesFlags().RangeRead,
		flagsvc.FilesDeltaWriteFlagName: testFilesFlags().DeltaWrite,
		flagsvc.FilesEditLargeFlagName:  testFilesFlags().EditLarge,
	} {
		t.Run(name, func(t *testing.T) {
			svctest.AssertConfigChangesBehavior(t, func(setting any) any {
				set(name, setting.(bool))
				return reader(t.Context())
			}, false, true)
		})
	}
}

func TestConfigSurfaceProof_SessionChat_ChangesTranscriptAvailability(t *testing.T) {
	set := bkfFlagWriter(t)
	chat := transcriptrpc.NewTranscriptService(fixedLiveInstance{inst: instance.NewWithData(fields.Data{Title: "s"})})
	svctest.AssertConfigChangesBehavior(t, func(setting any) any {
		set(config.SessionChatFlag, setting.(bool))
		resp, err := chat.GetTranscript(t.Context(), connect.NewRequest(&sessionv1.GetTranscriptRequest{SessionId: "s"}))
		require.NoError(t, err)
		return resp.Msg.Availability
	}, false, true)
}

func TestConfigSurfaceProof_ProgramCLIFlagProbe_ChangesProbeGate(t *testing.T) {
	set := bkfFlagWriter(t)
	svctest.AssertConfigChangesBehavior(t, func(setting any) any {
		set(flagsvc.ProgramCLIFlagProbeFlagName, setting.(bool))
		return flagsvc.ProgramCLIFlagProbeEnabled(testFlagRegistry())
	}, false, true)
}

func TestConfigSurfaceProof_GitHubIssueProgressComments_ChangesGate(t *testing.T) {
	set := bkfFlagWriter(t)
	svctest.AssertConfigChangesBehavior(t, func(setting any) any {
		set(featureflags.GithubIssueProgressCommentsFlagName, setting.(bool))
		return forwardsync.GitHubIssueProgressCommentsEnabled(testFlagRegistry())
	}, false, true)
}

func TestConfigSurfaceProof_SDDDefaultPipeline_ChangesNewItemDefault(t *testing.T) {
	set := bkfFlagWriter(t)
	svctest.AssertConfigChangesBehavior(t, func(setting any) any {
		set(featureflags.SddDefaultPipelineFlagName, setting.(bool))
		return flagsvc.SddDefaultPipelineEnabled(testFlagRegistry())
	}, false, true)
}

func TestConfigSurfaceProof_CompletionReviewer_ChangesSubscriberGate(t *testing.T) {
	set := bkfFlagWriter(t)
	svctest.AssertConfigChangesBehavior(t, func(setting any) any {
		set(featureflags.CompletionReviewerFlagName, setting.(bool))
		return completionreview.CompletionReviewerEnabled()
	}, false, true)
}

// bkfForeignClaims reports a foreign claim for every URL, so the flag gate is
// the only thing that can turn the answer off.
type bkfForeignClaims struct{}

func (bkfForeignClaims) ForeignClaim(string) (hostclaim.ClaimRecord, bool) {
	return hostclaim.ClaimRecord{}, true
}

func TestConfigSurfaceProof_CrossHostClaimDedup_ChangesClaimLookup(t *testing.T) {
	set := bkfFlagWriter(t)
	lookup := claimcheck.NewFlagGatedForeignClaimLookup(bkfForeignClaims{})
	svctest.AssertConfigChangesBehavior(t, func(setting any) any {
		set(featureflags.CrossHostClaimDedupFlagName, setting.(bool))
		_, found := lookup.ForeignClaim("https://example.test/issues/1")
		return found
	}, false, true)
}

func TestConfigSurfaceProof_AutonomyNudgeFlags_ChangeEffectiveReaders(t *testing.T) {
	set := bkfFlagWriter(t)
	for name, reader := range map[string]func(*config.Config) bool{
		config.TriageGuidanceHaltFeatureFlag:         config.EffectiveTriageGuidanceHaltEnabled,
		config.DiagnoseNudgeFeatureFlag:              config.EffectiveDiagnoseNudgeEnabled,
		config.AutonomousStallNudgeFeatureFlag:       config.EffectiveAutonomousStallNudgeEnabled,
		config.AutonomousDriverReadoptionFeatureFlag: config.EffectiveAutonomousDriverReadoption,
	} {
		t.Run(name, func(t *testing.T) {
			svctest.AssertConfigChangesBehavior(t, func(setting any) any {
				set(name, setting.(bool))
				return reader(config.LoadConfig())
			}, false, true)
		})
	}
}

// The four notification-actions flags resolve through effectiveFlag, which
// applies the plan's dependency order; each is read at its first decision point.
func TestConfigSurfaceProof_NotificationActionFlags_ChangeEffectiveFlag(t *testing.T) {
	set := bkfFlagWriter(t)
	for name, decisionPoint := range map[string]string{
		flagsvc.BackgroundActivityFeedFlagName:    "",
		flagsvc.NotificationInlineActionsFlagName: flagsvc.ScopePrefixAction + "APPROVE",
		flagsvc.AskUserQuestionStructuredFlagName: flagsvc.ScopeStageRender,
		flagsvc.AgentWakeTriggersFlagName:         "dispatcher",
	} {
		t.Run(name, func(t *testing.T) {
			svctest.AssertConfigChangesBehavior(t, func(setting any) any {
				set(name, setting.(bool))
				return flagsvc.FlagReader{Reg: testFlagRegistry()}.EffectiveFlag(name, decisionPoint)
			}, false, true)
		})
	}
}

func TestConfigSurfaceProof_Should_IncludeAllSixAttentionFlags_When_Run(t *testing.T) {
	set := bkfFlagWriter(t)
	for name, reader := range map[string]func(flagsvc.AttentionFlags) bool{
		flagsvc.AttentionProseQuestionDetectionFlagName:   func(f flagsvc.AttentionFlags) bool { return f.ProseQuestionDetection },
		flagsvc.SessionEventLogFlagName:                   func(f flagsvc.AttentionFlags) bool { return f.SessionEventLog },
		flagsvc.AttentionAckBypassFixFlagName:             func(f flagsvc.AttentionFlags) bool { return f.AckBypassFix },
		flagsvc.AttentionIdleClockOutputFlagName:          func(f flagsvc.AttentionFlags) bool { return f.IdleClockOutput },
		flagsvc.AttentionProseQuestionLLMTiebreakFlagName: func(f flagsvc.AttentionFlags) bool { return f.ProseQuestionLLMTiebreak },
		flagsvc.AttentionInboxConsolidationFlagName:       func(f flagsvc.AttentionFlags) bool { return f.InboxConsolidation },
	} {
		t.Run(name, func(t *testing.T) {
			svctest.AssertConfigChangesBehavior(t, func(setting any) any {
				set(name, setting.(bool))
				return reader(flagsvc.LoadAttentionFlags(testFlagRegistry()))
			}, false, true)
		})
	}
}

// epic_items_enabled is written through the feature-flag RPC and read back through the fresh-config
// read BacklogService gates epic creation, planning and dispatch on; it is off until set.
func TestConfigSurfaceProof_EpicItems_ChangesReader(t *testing.T) {
	set := bkfFlagWriter(t)
	require.False(t, config.LoadConfig().GetFeatureFlag(featureflags.EpicItemsFlagName), "default off")
	svctest.AssertConfigChangesBehavior(t, func(setting any) any {
		set(featureflags.EpicItemsFlagName, setting.(bool))
		return config.LoadConfig().GetFeatureFlag(featureflags.EpicItemsFlagName)
	}, false, true)
}

// The flag is written through FeatureFlagService.UpdateFeatureFlag and read back through the same
// fresh-config read BacklogService.OnEpicPlanningComplete gates on (backlogsvc's own tests cover the
// gate; its package cannot be imported here without a cycle).
func TestConfigSurfaceProof_EpicIntegrationChild_ChangesReader(t *testing.T) {
	set := bkfFlagWriter(t)
	svctest.AssertConfigChangesBehavior(t, func(setting any) any {
		set(featureflags.EpicIntegrationChildFlagName, setting.(bool))
		return config.LoadConfig().GetFeatureFlag(featureflags.EpicIntegrationChildFlagName)
	}, false, true)
}

func TestConfigSurfaceProof_BacklogAutoMergeHold_ChangesHeldAnswer(t *testing.T) {
	set := bkfFlagWriter(t)
	hold := mergehold.New(filepath.Join(t.TempDir(), "hold.json"), mergehold.Ports{Switch: config.BacklogAutoMergeHold})
	repo, err := github.NewRepoRef("o", "r")
	require.NoError(t, err)
	svctest.AssertConfigChangesBehavior(t, func(setting any) any {
		set(config.BacklogAutoMergeHoldFeatureFlag, setting.(bool))
		return hold.Held(repo)
	}, false, true)
}
