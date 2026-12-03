package driver

import (
	"context"
	"errors"
	"log/slog"
	"testing"

	"github.com/tstapler/stapler-squad/session"
	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/instance/fields"
	"github.com/tstapler/stapler-squad/session/internal/fixturetest"
	"github.com/tstapler/stapler-squad/session/prset"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/session/domain"
)

// Tests of the terminal-scan PR writer (session-multi-pr-tracking T2.2.1).

const pushLine12 = "remote:      https://github.com/acme/app/pull/12\n"

func TestScanAndLinkPRURL_ShouldAttachAndClearTerminal_WhenNumberChanges(t *testing.T) {
	t.Parallel()
	t.Run("session with a uuid attaches #12 as push_scan beside #11 and mirrors terminal=false", func(t *testing.T) {
		inst := newPRTestInstance(t)
		fake := &fakePRPersister{}
		inst.PRTracker().SetPersister(fake)
		require.NoError(t, inst.AttachPR(fixturetest.MustPRRef(t, "", "acme", "app", 11), domain.AttachSourceBranchDiscovery,
			domain.PRInitial{State: domain.PRStateMerged, Terminal: true}))
		require.True(t, inst.Snapshot().GitHub.GitHubPRStatusTerminal)

		scanAndLinkPRURL(inst, true, scannedPRURLs{}, nil, pushLine12)

		prs := inst.Snapshot().GitHub.PRs
		require.Len(t, prs, 2)
		assert.Equal(t, 12, prs[1].Ref.Number())
		assert.Equal(t, domain.AttachSourcePushScan, prs[1].AttachSource)
		g := inst.Snapshot().GitHub
		assert.Equal(t, 12, g.GitHubPRNumber)
		assert.False(t, g.GitHubPRStatusTerminal, "merged #11's true must not ride onto open #12")
		require.Equal(t, 2, fake.callCount())
		assert.False(t, fake.calls[1].mirror.Terminal, "the persisted mirror carries the cleared flag")
	})

	t.Run("session without a uuid clears the stored flag at once through the title-keyed write", func(t *testing.T) {
		inst := legacyOnlyScanInstance(t)
		fake := &fakePRPersister{}
		inst.PRTracker().SetPersister(fake)

		scanAndLinkPRURL(inst, true, scannedPRURLs{}, nil, pushLine12)

		g := inst.Snapshot().GitHub
		assert.Equal(t, 12, g.GitHubPRNumber)
		assert.False(t, g.GitHubPRStatusTerminal)
		assert.Empty(t, g.PRs, "no uuid: no link")
		assert.Equal(t, 0, fake.callCount())
		require.Len(t, fake.terminalWrites, 1)
		assert.Equal(t, terminalWrite{title: "legacy-scan", terminal: false}, fake.terminalWrites[0])
		assert.False(t, inst.ToInstanceData().TerminalClearPending)
	})

	t.Run("a failed immediate clear leaves terminalClearPending for the next full save", func(t *testing.T) {
		inst := legacyOnlyScanInstance(t)
		inst.PRTracker().SetPersister(&fakePRPersister{terminalErr: errors.New("database is locked")})

		scanAndLinkPRURL(inst, true, scannedPRURLs{}, nil, pushLine12)

		assert.True(t, inst.ToInstanceData().TerminalClearPending)
	})
}

func legacyOnlyScanInstance(t *testing.T) *instance.Instance {
	t.Helper()
	inst := instance.NewWithData(fields.Data{
		Title: "legacy-scan", Path: t.TempDir(), Program: "echo", Branch: "feat/x",
		GitHubOwner: "acme", GitHubRepo: "app",
		GitHubPRURL: "https://github.com/acme/app/pull/11", GitHubPRNumber: 11, GitHubPRStatusTerminal: true,
	})
	instance.FinishInstanceConstruction(inst)
	return inst
}

func TestScanAndLinkPRURL_ShouldNotAttach_WhenRepoMismatchOrBareMention(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name      string
		configure func(*instance.Instance)
		output    string
		wantDebug bool
	}{
		{name: "other repo", output: "remote: https://github.com/other/lib/pull/7\n", wantDebug: true},
		{name: "other host", configure: func(i *instance.Instance) { i.GitHubHost = "ghe.example.com" }, output: pushLine12, wantDebug: true},
		{name: "bare mention in non-push output", output: "I opened https://github.com/acme/app/pull/12 earlier\n"},
		{name: "session repo unresolved", configure: func(i *instance.Instance) { i.GitHubOwner, i.GitHubRepo = "", "" }, output: pushLine12, wantDebug: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := fixturetest.InstallRecordingHandler(t)
			inst := instance.NewWithData(fields.Data{Title: "scan-mismatch", UUID: "u-mismatch", Path: t.TempDir(), Program: "echo", GitHubOwner: "acme", GitHubRepo: "app"})
			if tt.configure != nil {
				tt.configure(inst)
			}
			instance.FinishInstanceConstruction(inst)

			scanAndLinkPRURL(inst, true, scannedPRURLs{}, nil, tt.output)

			assert.Empty(t, inst.Snapshot().GitHub.PRs)
			assert.Zero(t, inst.Snapshot().GitHub.GitHubPRNumber)
			var debugNamesURL bool
			for _, r := range h.RecordsAtLevel(slog.LevelDebug) {
				if _, ok := r.Attrs["url"]; ok {
					debugNamesURL = true
				}
			}
			assert.Equal(t, tt.wantDebug, debugNamesURL, "a mismatch is logged at debug with the URL; a bare mention is silent")
		})
	}
}

func TestScanAndLinkPRURL_ShouldAttachEachURLOnce_WhenTicksRepeatAndSecondURLAppears(t *testing.T) {
	t.Parallel()
	inst := newPRTestInstance(t)
	fake := &fakePRPersister{}
	inst.PRTracker().SetPersister(fake)
	seen := scannedPRURLs{}

	scanAndLinkPRURL(inst, true, seen, nil, pushLine12)
	scanAndLinkPRURL(inst, true, seen, nil, pushLine12)
	assert.Equal(t, 1, fake.callCount(), "a URL still in the scrollback is not re-processed")

	scanAndLinkPRURL(inst, true, seen, nil, pushLine12+"remote:      https://github.com/acme/app/pull/13\n")
	assert.Equal(t, []int{12, 13}, attachNumbers(t, inst))

	scanAndLinkPRURL(inst, false, scannedPRURLs{}, nil, "remote: https://github.com/acme/app/pull/14\n")
	assert.Equal(t, []int{12, 13}, attachNumbers(t, inst), "nothing is scanned before the initial prompt is sent")
}

func TestScanAndLinkPRURL_ShouldUseCanonicalIdentity_WhenURLCasingDiffers(t *testing.T) {
	t.Parallel()
	storage, inst := persistedPRSession(t)
	inst.PRTracker().SetPersister(storage)

	scanAndLinkPRURL(inst, true, scannedPRURLs{}, nil, "remote: https://github.com/Acme/App/pull/12\n")
	assert.Equal(t, 1, countLinks(t, storage, inst.UUID))
	require.Equal(t, []int{12}, attachNumbers(t, inst))
	assert.Equal(t, "acme", inst.Snapshot().GitHub.PRs[0].Ref.Owner())
}

func TestScanAndLinkPRURL_ShouldSkipTombstonedRef_WhenOwnerDetachedItBefore(t *testing.T) {
	t.Parallel()
	storage, inst := persistedPRSession(t)
	inst.PRTracker().SetPersister(storage)
	ctx := context.Background()
	owner := domain.SessionPROwner(inst.UUID)
	_, err := storage.Repo.UpsertSessionPR(ctx, owner, fixturetest.MustPRRef(t, "", "acme", "app", 12), domain.PRLink{Source: domain.AttachSourceManual})
	require.NoError(t, err)
	_, err = storage.Repo.DeleteSessionPR(ctx, owner, fixturetest.MustPRRef(t, "", "Acme", "App", 12))
	require.NoError(t, err)
	require.Equal(t, 0, countLinks(t, storage, inst.UUID))

	scanAndLinkPRURL(inst, true, scannedPRURLs{}, nil, "remote: https://github.com/Acme/App/pull/12\n")

	assert.Equal(t, 0, countLinks(t, storage, inst.UUID), "a tombstone for Acme/App#12 suppresses the scan")
	assert.Empty(t, inst.Snapshot().GitHub.PRs)
}

// failingTerminalPersister fails the title-keyed terminal write once, like a busy database.
type failingTerminalPersister struct {
	*session.Storage
	failed bool
}

func (f *failingTerminalPersister) UpdateGitHubPRStatusTerminal(title string, terminal bool) error {
	if !f.failed {
		f.failed = true
		return errors.New("database is locked")
	}
	return f.Storage.UpdateGitHubPRStatusTerminal(title, terminal)
}

func TestScanAndLinkPRURL_ShouldReloadTerminalFalse_WhenSessionHasNoLink(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name    string
		persist func(*session.Storage) prset.PrSetPersister
	}{
		{"immediate write", func(s *session.Storage) prset.PrSetPersister { return s }},
		{"retried by the next full save", func(s *session.Storage) prset.PrSetPersister { return &failingTerminalPersister{Storage: s} }},
	} {
		t.Run(tt.name, func(t *testing.T) {
			storage := createTestStorage(t)
			prLoadFixture(t, storage, "legacy-scan", "", "acme", "app", 11)
			require.NoError(t, storage.Repo.UpdateGitHubPRStatusTerminal(context.Background(), "legacy-scan", true))
			loaded, err := storage.LoadInstances()
			require.NoError(t, err)
			require.Len(t, loaded, 1)
			inst := loaded[0]
			require.True(t, inst.Snapshot().GitHub.GitHubPRStatusTerminal)
			inst.PRTracker().SetPersister(tt.persist(storage))

			scanAndLinkPRURL(inst, true, scannedPRURLs{}, nil, pushLine12)
			require.NoError(t, storage.SaveInstances([]*instance.Instance{inst}))

			again, err := storage.LoadInstances()
			require.NoError(t, err)
			require.Len(t, again, 1)
			g := again[0].Snapshot().GitHub
			assert.Equal(t, 12, g.GitHubPRNumber)
			assert.False(t, g.GitHubPRStatusTerminal, "the stored true must not survive the restart")
		})
	}
}

// The terminal scan now attaches every push URL it sees instead of linking once,
// and clears the stored terminal flag when it changes the number of a session
// that cannot hold a link (T2.2.1). A session that already tracks #42 keeps it.
func TestLegacyScanAndLinkPRURL_AccumulatesLinks(t *testing.T) {
	t.Parallel()
	const first = "remote:      https://github.com/acme/app/pull/42\n"
	const second = "remote:      https://github.com/acme/app/pull/43\n"

	inst := newPRTestInstance(t)
	seen := scannedPRURLs{}

	scanAndLinkPRURL(inst, true, seen, nil, first)
	if got := attachNumbers(t, inst); len(got) != 1 || got[0] != 42 {
		t.Fatalf("first scan: PRs = %v, want [42]", got)
	}
	scanAndLinkPRURL(inst, true, seen, nil, first+second)
	if got := attachNumbers(t, inst); len(got) != 2 || got[0] != 42 || got[1] != 43 {
		t.Errorf("second scan: PRs = %v, want [42 43] (a later push URL is scanned too)", got)
	}
}
