package services

// Story 5.1.3: runtime proofs for feature flags whose production reader lives
// in another package or behind an HTTP/RPC boundary. Each writes the flag
// through FeatureFlagService.UpdateFeatureFlag and requires the reader (or the
// production handler built on it) to answer differently. Helpers carry the bkf
// prefix.

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/tstapler/stapler-squad/server/push"
	"github.com/tstapler/stapler-squad/session/instance"

	"github.com/tstapler/stapler-squad/server/services/access"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/config"
	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/github"
	"github.com/tstapler/stapler-squad/pkg/classifier"
	"github.com/tstapler/stapler-squad/server/services/approvalkit"
	"github.com/tstapler/stapler-squad/server/services/approvals"
	"github.com/tstapler/stapler-squad/server/services/featureflags"
	"github.com/tstapler/stapler-squad/server/services/flagsvc"
	"github.com/tstapler/stapler-squad/server/services/internal/svctest"
	"github.com/tstapler/stapler-squad/server/services/remoteregistry"
	"github.com/tstapler/stapler-squad/server/services/updatecheck"
	"github.com/tstapler/stapler-squad/session/display"
	"github.com/tstapler/stapler-squad/session/domain/remotespec"
	"github.com/tstapler/stapler-squad/session/gitwt"
	"github.com/tstapler/stapler-squad/session/headless"
	"github.com/tstapler/stapler-squad/session/launch"
	"github.com/tstapler/stapler-squad/session/paneactivity"
	"github.com/tstapler/stapler-squad/session/sessionmove"
	"github.com/tstapler/stapler-squad/session/unfinished"
)

func TestConfigSurfaceProof_TCCEnrichmentConsent_ChangesStartupGate(t *testing.T) {
	set := bkfFlagWriter(t)
	require.Equal(t, runtime.GOOS == "darwin", config.LoadConfig().TCCEnrichmentConsentEnabled())
	if runtime.GOOS == "darwin" {
		svctest.AssertConfigChangesBehavior(t, func(setting any) any {
			set(config.TCCEnrichmentConsentFlag, setting.(bool))
			return config.LoadConfig().TCCEnrichmentConsentEnabled()
		}, false, true)
	} else {
		set(config.TCCEnrichmentConsentFlag, false)
		require.False(t, config.LoadConfig().TCCEnrichmentConsentEnabled())
		set(config.TCCEnrichmentConsentFlag, true)
		require.False(t, config.LoadConfig().TCCEnrichmentConsentEnabled())
	}
}

func TestConfigSurfaceProof_ChangelogFlags_ChangeReaders(t *testing.T) {
	set := bkfFlagWriter(t)
	set(featureflags.ChangelogFlagName, true)

	svctest.AssertConfigChangesBehavior(t, func(setting any) any {
		set(featureflags.ChangelogFlagName, setting.(bool))
		return updatecheck.ChangelogEnabled(config.LoadConfig(), testFlagRegistry())
	}, false, true)
	svctest.AssertConfigChangesBehavior(t, func(setting any) any {
		set(featureflags.UpdateCheckFlagName, setting.(bool))
		return updatecheck.UpdateCheckFlagEnabled(config.LoadConfig(), testFlagRegistry())
	}, false, true)
}

func TestConfigSurfaceProof_BrowserPassthrough_ChangesInstanceManagerGate(t *testing.T) {
	set := bkfFlagWriter(t)
	svctest.AssertConfigChangesBehavior(t, func(setting any) any {
		set("browser-passthrough", setting.(bool))
		return display.BrowserPassthroughEnabled(config.LoadConfig())
	}, false, true)
}

func TestConfigSurfaceProof_PiSupport_ChangesPiExtensionHook(t *testing.T) {
	set := bkfFlagWriter(t)
	h := &approvals.ApprovalHandler{}
	svctest.AssertConfigChangesBehavior(t, func(setting any) any {
		set(config.FeaturePiSupport, setting.(bool))
		rec := httptest.NewRecorder()
		h.HandlePiExtensionLoaded(rec, httptest.NewRequest(http.MethodPost, "/api/hooks/pi-extension-loaded", strings.NewReader("{}")))
		return rec.Code
	}, false, true)
}

func TestConfigSurfaceProof_BlockApprovalOnCIFailure_ChangesResolveApproval(t *testing.T) {
	set := bkfFlagWriter(t)
	attempts := 0
	svctest.AssertConfigChangesBehavior(t, func(setting any) any {
		set(flagsvc.BlockApprovalOnCIFailureFlagName, setting.(bool))
		store := approvalkit.NewApprovalStore("")
		svc := approvals.NewApprovalService(store)
		svc.SetLiveInstanceFinder(&fakeApprovalLiveInstanceFinder{inst: failingCIInstance("bkf-session")})
		attempts++
		id := "bkf-approval-" + strings.Repeat("x", attempts)
		require.NoError(t, store.Create(newTestPendingApproval(id, "bkf-session", "Bash")))
		_, err := svc.ResolveApproval(t.Context(), connect.NewRequest(&sessionv1.ResolveApprovalRequest{ApprovalId: id, Decision: "allow"}))
		return connect.CodeOf(err)
	}, false, true)
}

func TestConfigSurfaceProof_ApprovalOwnerOnly_ChangesAllowRuleWrite(t *testing.T) {
	set := bkfFlagWriter(t)
	fix := setupForkTestFixture(t)
	t.Cleanup(fix.cleanup)
	attempts := 0
	svctest.AssertConfigChangesBehavior(t, func(setting any) any {
		set(access.OwnerOnlyApprovalsFlag, setting.(bool))
		attempts++
		return connect.CodeOf(upsert(t.Context(), fix.svc, "proof-"+strings.Repeat("x", attempts), sessionv1.AutoDecision_AUTO_DECISION_ALLOW))
	}, false, true)
}

type noToolsRecorder struct{ noTools bool }

func (r *noToolsRecorder) CallBlocking(_ context.Context, _ headless.FeatureKey, _, _ string, opts headless.CallOptions, _ headless.CostSink) (string, error) {
	r.noTools = opts.NoTools
	return "DENY: no", nil
}

func TestConfigSurfaceProof_ApprovalReviewerRestricted_ChangesReviewerCall(t *testing.T) {
	set := bkfFlagWriter(t)
	svctest.AssertConfigChangesBehavior(t, func(setting any) any {
		set(config.FlagApprovalReviewerRestricted, setting.(bool))
		pool := &noToolsRecorder{}
		h := approvals.NewApprovalHandler(approvalkit.NewApprovalStore(""), nil, nil)
		h.SetHeadlessPool(pool)
		h.SetAutonomousChecker(func(string) bool { return true })
		req := httptest.NewRequest(http.MethodPost, "/api/hooks/permission-request",
			strings.NewReader(`{"tool_name":"Bash","tool_input":{"command":"make x"},"cwd":"/"}`))
		h.HandlePermissionRequest(httptest.NewRecorder(), req.WithContext(t.Context()))
		return pool.noTools
	}, false, true)
}

func TestConfigSurfaceProof_PolicyInputProtection_ChangesClassification(t *testing.T) {
	set := bkfFlagWriter(t)
	cwd := t.TempDir()
	c := classifier.NewRuleBasedClassifier()
	svctest.AssertConfigChangesBehavior(t, func(setting any) any {
		set(config.FlagPolicyInputProtection, setting.(bool))
		payload := classifier.PermissionRequestPayload{
			ToolName: "Write", ToolInput: map[string]interface{}{"file_path": cwd + "/.claude/settings.json"},
		}
		return c.Classify(payload, classifier.ClassificationContext{Cwd: cwd}).Decision
	}, false, true)
}

func TestConfigSurfaceProof_SessionHookPinning_ChangesLaunchCommand(t *testing.T) {
	set := bkfFlagWriter(t)
	svctest.AssertConfigChangesBehavior(t, func(setting any) any {
		set(config.FlagSessionHookPinning, setting.(bool))
		var state launch.State
		cmd := state.Command(launch.Input{ConfiguredProgram: "claude"})
		return strings.Contains(cmd.ShellString(), "disableAllHooks")
	}, false, true)
}

func TestConfigSurfaceProof_ApprovalDeliveryCheck_ChangesResolveApproval(t *testing.T) {
	set := bkfFlagWriter(t)
	attempts := 0
	svctest.AssertConfigChangesBehavior(t, func(setting any) any {
		set(config.FlagApprovalDeliveryCheck, setting.(bool))
		store := approvalkit.NewApprovalStore("")
		store.SetDeliveryCheck(func() bool { return config.FlagOn(config.FlagApprovalDeliveryCheck) })
		attempts++
		id := "delivery-" + strings.Repeat("x", attempts)
		expired := newTestPendingApproval(id, "s1", "Bash")
		expired.ExpiresAt = time.Now().Add(-time.Second)
		require.NoError(t, store.Create(expired))
		return store.Resolve(id, approvalkit.ApprovalDecision{Behavior: "allow"}) == nil
	}, false, true)
}

func TestConfigSurfaceProof_PushSubscriptionChecks_ChangesRegister(t *testing.T) {
	set := bkfFlagWriter(t)
	ps := push.NewPushService(t.TempDir())
	svctest.AssertConfigChangesBehavior(t, func(setting any) any {
		set(config.FlagPushSubscriptionChecks, setting.(bool))
		_, err := ps.Register(push.PushSubscription{Endpoint: "http://127.0.0.1:9/any"}, push.Registration{})
		return err == nil
	}, false, true)
}

func TestConfigSurfaceProof_PaneWriteGate_ChangesFreeformCheck(t *testing.T) {
	set := bkfFlagWriter(t)
	inst := instance.NewStartedInstanceForTest(t, "gate-proof", &steerRecordingPM{})
	inst.Program = "claude"
	svctest.AssertConfigChangesBehavior(t, func(setting any) any {
		set(config.FlagPaneWriteGate, setting.(bool))
		return inst.CheckFreeformWrite() == nil
	}, false, true)
}

func TestConfigSurfaceProof_WorkspacePeersNudge_ChangesPromptBlock(t *testing.T) {
	set := bkfFlagWriter(t)
	repoPath := t.TempDir()
	svctest.InitGitRepoWithCommit(t, repoPath)
	storage := svctest.CreateTestStorage(t)
	addTestPeer(t, storage, repoPath)

	svctest.AssertConfigChangesBehavior(t, func(setting any) any {
		set(featureflags.WorkspacePeersNudgeFlagName, setting.(bool))
		return flagsvc.WorkspacePeersBlockFor(t.Context(), storage, repoPath) != ""
	}, false, true)
}

func TestConfigSurfaceProof_GitHubGraphQLPRInfo_ChangesPRInfoDispatch(t *testing.T) {
	set := bkfFlagWriter(t)
	svctest.AssertConfigChangesBehavior(t, func(setting any) any {
		set(flagsvc.GithubGraphQLMigrationFlagName, setting.(bool))
		return github.GraphQLPRInfoEnabled()
	}, false, true)
}

// A background-origin call is rejected once the quota is below the reserved
// headroom, but only while priority admission control is on.
func TestConfigSurfaceProof_GitHubPriorityAdmission_ChangesBackgroundAdmission(t *testing.T) {
	set := bkfFlagWriter(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("X-RateLimit-Resource", "core")
		w.Header().Set("X-RateLimit-Remaining", "400")
		w.Header().Set("X-RateLimit-Limit", "5000")
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(srv.Close)
	do := func(origin github.CallOrigin) error {
		req, err := http.NewRequestWithContext(github.WithGitHubCallOrigin(t.Context(), origin), http.MethodGet, srv.URL, nil)
		require.NoError(t, err)
		resp, err := github.HTTPClient().Do(req)
		if err == nil {
			_ = resp.Body.Close()
		}
		return err
	}

	svctest.AssertConfigChangesBehavior(t, func(setting any) any {
		github.ResetRateLimiterForTest(t)
		set(flagsvc.GithubPriorityAdmissionFlagName, setting.(bool))
		github.ResetPriorityAdmissionFlagCacheForTest()
		require.NoError(t, do(github.OriginInteractive), "primes the limiter below headroom")
		return do(github.OriginPRStatusPoller) == nil
	}, false, true)
}

func TestConfigSurfaceProof_UnfinishedMmapIndex_ChangesLoaderChoice(t *testing.T) {
	set := bkfFlagWriter(t)
	svctest.AssertConfigChangesBehavior(t, func(setting any) any {
		set("unfinished:mmap-index", setting.(bool))
		return unfinished.MmapIndexEnabled()
	}, false, true)
}

func TestConfigSurfaceProof_WorktreeChangeDetection_ChangesWorktreeSetup(t *testing.T) {
	set := bkfFlagWriter(t)
	svctest.AssertConfigChangesBehavior(t, func(setting any) any {
		set(flagsvc.WorktreeChangeDetectionFlagName, setting.(bool))
		return gitwt.WorktreeChangeDetectionEnabled()
	}, false, true)
}

func TestConfigSurfaceProof_DriverPaneActivityGate_ChangesDriverGateSetting(t *testing.T) {
	set := bkfFlagWriter(t)
	svctest.AssertConfigChangesBehavior(t, func(setting any) any {
		set(paneactivity.FeatureFlagDriverPaneActivityGate, setting.(bool))
		return paneactivity.DriverPaneActivityGateSetting()
	}, false, true)
}

// The ssh remote-kind flags are ConfigOnly: UpdateFeatureFlag refuses them, so the proof writes
// config.json directly and observes the production registry the SessionService builds.
func TestConfigSurfaceProof_SSHRemoteKindFlags_ChangeRegistryKindGate(t *testing.T) {
	svctest.WithIsolatedStateDir(t)
	reg := (&SessionService{}).RemoteRegistry()
	for kind, flag := range map[remotespec.RemoteKind]string{
		remotespec.KindCommand:   featureflags.SSHCommandRemotesFlagName,
		remotespec.KindSSHConfig: featureflags.SSHConfigRemotesFlagName,
	} {
		svctest.AssertConfigChangesBehavior(t, func(setting any) any {
			require.NoError(t, config.UpdateConfig(func(c *config.Config) error {
				c.ApplyFeatureFlag(flag, setting.(bool))
				return nil
			}))
			_, err := reg.TransportForKind(kind, &config.RemoteConfig{Name: "p"})
			return errors.Is(err, remoteregistry.ErrKindDisabled)
		}, false, true)
	}
}

// The move flags are ConfigOnly: the proof writes config.json directly and observes the
// production move service's gate (both flags must be on) through the live config reader.
func TestConfigSurfaceProof_MoveFlags_ChangeMoveServiceGate(t *testing.T) {
	svctest.WithIsolatedStateDir(t)
	svc := &sessionmove.Service{Flags: flagsvc.MoveFlagReader{Config: config.LoadConfig}}
	write := func(flag string, on bool) {
		require.NoError(t, config.UpdateConfig(func(c *config.Config) error {
			c.ApplyFeatureFlag(flag, on)
			return nil
		}))
	}
	write(featureflags.SessionMoveFlagName, true)
	svctest.AssertConfigChangesBehavior(t, func(setting any) any {
		write(featureflags.PeerWriteChannelFlagName, setting.(bool))
		return svc.Enabled()
	}, false, true)
	write(featureflags.PeerWriteChannelFlagName, true)
	svctest.AssertConfigChangesBehavior(t, func(setting any) any {
		write(featureflags.SessionMoveFlagName, setting.(bool))
		return svc.Enabled()
	}, false, true)
}
