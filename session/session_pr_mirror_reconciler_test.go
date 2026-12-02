package session

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/internal/fixturetest"
	"github.com/tstapler/stapler-squad/session/prmirror"
	"github.com/tstapler/stapler-squad/session/prset"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/session/domain"
)

func linkPR(t *testing.T, s *Storage, uuid string, n int, role domain.PRRole, at time.Time) {
	t.Helper()
	_, err := s.Repo.UpsertSessionPR(context.Background(), domain.SessionPROwner(uuid), fixturetest.MustPRRef(t, "", "acme", "app", n),
		domain.PRLink{Role: role, Source: domain.AttachSourceManual, AttachedAt: at, Initial: domain.PRInitial{State: domain.PRStateOpen}})
	require.NoError(t, err)
}

func reconcilerFor(s *Storage, insts []*instance.Instance) *prmirror.Reconciler {
	return prmirror.NewReconciler(func() []*instance.Instance { return insts }, s)
}

func loadByTitle(t *testing.T, s *Storage, title string) *instance.Instance {
	t.Helper()
	loaded, err := s.LoadInstances()
	require.NoError(t, err)
	for _, inst := range loaded {
		if inst.Title == title {
			return inst
		}
	}
	t.Fatalf("session %q not loaded", title)
	return nil
}

func TestMirrorReconciler_ShouldCorrectViaActor_WhenLegacyNumberDriftsFromActivePR(t *testing.T) {
	// Serial: asserts exact deltas on the process-global drift counters, which parallel reconcilers also bump.
	storage, cleanup := createTestStorage(t)
	defer cleanup()
	prLoadFixture(t, storage, "drifted", "u-drift", "acme", "app", 11)
	now := time.Now()
	linkPR(t, storage, "u-drift", 11, domain.PRRolePrimary, now)
	linkPR(t, storage, "u-drift", 12, domain.PRRoleFollowup, now.Add(time.Minute))
	inst := loadByTitle(t, storage, "drifted")
	require.Equal(t, 12, inst.Snapshot().GitHub.GitHubPRNumber, "the snapshot already projects the active PR")
	require.Equal(t, 11, sessionMirror(t, storage, "drifted").GitHubPRNumber)

	before := prmirror.DriftCorrected()
	corrected, skipped := reconcilerFor(storage, []*instance.Instance{inst}).RunOnce(context.Background())

	assert.Equal(t, 1, corrected)
	assert.Zero(t, skipped)
	assert.Equal(t, before+1, prmirror.DriftCorrected())
	assert.Equal(t, 12, sessionMirror(t, storage, "drifted").GitHubPRNumber)

	corrected, _ = reconcilerFor(storage, []*instance.Instance{inst}).RunOnce(context.Background())
	assert.Zero(t, corrected, "a second pass finds nothing to fix")
}

func TestMirrorReconciler_ShouldSkipAndCount_WhenLegacyPRUnrepresented(t *testing.T) {
	// Serial: asserts exact deltas on the process-global drift counters, which parallel reconcilers also bump.
	storage, cleanup := createTestStorage(t)
	defer cleanup()
	prLoadFixture(t, storage, "skipped", "u-skip", "", "", 41)
	inst := loadByTitle(t, storage, "skipped")
	want := sessionMirror(t, storage, "skipped")

	before, driftBefore := prmirror.DriftSkipped(), prmirror.DriftCorrected()
	corrected, skipped := reconcilerFor(storage, []*instance.Instance{inst}).RunOnce(context.Background())

	assert.Zero(t, corrected)
	assert.Equal(t, 1, skipped)
	assert.Equal(t, before+1, prmirror.DriftSkipped())
	assert.Equal(t, driftBefore, prmirror.DriftCorrected(), "a skip is not drift")
	got := sessionMirror(t, storage, "skipped")
	assert.Equal(t, want.GitHubPRNumber, got.GitHubPRNumber)
	assert.Equal(t, want.GitHubPRURL, got.GitHubPRURL)
}

func TestMirrorReconciler_ShouldOverwriteTombstonedValue_WhenSessionHasOtherLinks(t *testing.T) {
	t.Parallel()
	storage, cleanup := createTestStorage(t)
	defer cleanup()
	prLoadFixture(t, storage, "tombstoned", "u-tomb", "acme", "app", 12)
	linkPR(t, storage, "u-tomb", 11, domain.PRRolePrimary, time.Now())
	_, err := storage.Repo.DeleteSessionPR(context.Background(), domain.SessionPROwner("u-tomb"), fixturetest.MustPRRef(t, "", "acme", "app", 12))
	require.NoError(t, err)
	inst := loadByTitle(t, storage, "tombstoned")
	require.False(t, inst.Snapshot().GitHub.LegacyPRUnrepresented)

	corrected, skipped := reconcilerFor(storage, []*instance.Instance{inst}).RunOnce(context.Background())

	assert.Equal(t, 1, corrected)
	assert.Zero(t, skipped)
	assert.Equal(t, 11, sessionMirror(t, storage, "tombstoned").GitHubPRNumber)
}

func TestMirrorReconciler_ShouldEndWithMirrorEqualToActivePR_WhenAttachApplyAndReconcileRace(t *testing.T) {
	t.Parallel()
	storage, cleanup := createTestStorage(t)
	defer cleanup()
	prLoadFixture(t, storage, "racy", "u-race", "acme", "app", 0)
	inst := loadByTitle(t, storage, "racy")
	inst.PRTracker().SetPersister(storage)
	rec := reconcilerFor(storage, []*instance.Instance{inst})
	ctx := context.Background()

	var wg sync.WaitGroup
	for n := 1; n <= 8; n++ {
		wg.Add(3)
		ref := fixturetest.MustPRRef(t, "", "acme", "app", n)
		go func() {
			defer wg.Done()
			_ = inst.AttachPR(ref, domain.AttachSourceBranchDiscovery, domain.PRInitial{State: domain.PRStateOpen})
		}()
		go func() {
			defer wg.Done()
			inst.ApplyPRUpdate(ref, instance.PRStatusUpdate{State: "merged", Terminal: true})
		}()
		go func() { defer wg.Done(); rec.RunOnce(ctx) }()
	}
	wg.Wait()
	rec.RunOnce(ctx)

	snap := inst.Snapshot().GitHub
	row := sessionMirror(t, storage, "racy")
	assert.Equal(t, snap.GitHubPRNumber, row.GitHubPRNumber)
	assert.Equal(t, snap.GitHubPRURL, row.GitHubPRURL)
	assert.Equal(t, snap.GitHubPRStatusTerminal, row.GitHubPRStatusTerminal)
	m, ok := prset.ProjectLegacyPRMirror(snap.PRs, inst.Snapshot().Branch)
	require.True(t, ok)
	assert.Equal(t, m.Number, row.GitHubPRNumber)
}
