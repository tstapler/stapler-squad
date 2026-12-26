package prset

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/github"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/internal/fixturetest"
	"github.com/tstapler/stapler-squad/session/repopath"
)

// fakeHost is a Host over a scripted snapshot; it records what the Tracker asks the session to do.
type fakeHost struct {
	snap       domain.InstanceSnapshot
	gh         repopath.GitHubMetadataView
	state      *State
	detached   []domain.PRRef
	pinned     []domain.PRRef
	attached   []domain.PRRef
	heldDuring func() bool
}

func (h *fakeHost) Snapshot() *domain.InstanceSnapshot  { return &h.snap }
func (h *fakeHost) GitHub() repopath.GitHubMetadataView { return h.gh }

func (h *fakeHost) AttachPR(ref domain.PRRef, _ domain.AttachSource, _ domain.PRInitial) error {
	if h.state != nil && !h.state.mu.TryLock() {
		h.heldDuring = func() bool { return true }
	} else if h.state != nil {
		h.state.mu.Unlock()
	}
	h.attached = append(h.attached, ref)
	return nil
}

func (h *fakeHost) DetachPR(ref domain.PRRef) bool { h.detached = append(h.detached, ref); return true }

func (h *fakeHost) PinPR(ref domain.PRRef, _ bool) bool {
	h.pinned = append(h.pinned, ref)
	return true
}

func (h *fakeHost) DetachInMemory(ref domain.PRRef) { h.detached = append(h.detached, ref) }

// fakeStore is both storage seams; every call is recorded and each can be made to fail.
type fakeStore struct {
	tombstoned  bool
	attachErr   error
	mirrorErr   error
	terminalErr error
	editErr     error
	calls       []string
	mirrors     []PRMirror
}

func (s *fakeStore) AttachSessionPR(context.Context, string, domain.PRRef, domain.PRLink, PRMirror) (domain.PRLinkResult, error) {
	s.calls = append(s.calls, "attach")
	return domain.PRLinkResult{Tombstoned: s.tombstoned}, s.attachErr
}

func (s *fakeStore) UpdateGitHubPRStatusTerminal(string, bool) error {
	s.calls = append(s.calls, "terminal")
	return s.terminalErr
}

func (s *fakeStore) PersistPRMirror(_, url string, number int, terminal bool) error {
	s.calls = append(s.calls, "mirror")
	s.mirrors = append(s.mirrors, PRMirror{URL: url, Number: number, Terminal: terminal})
	return s.mirrorErr
}

func (s *fakeStore) DetachSessionPR(context.Context, string, domain.PRRef) error {
	s.calls = append(s.calls, "detach")
	return s.editErr
}

func (s *fakeStore) SetSessionPRPinned(context.Context, string, domain.PRRef, bool) error {
	s.calls = append(s.calls, "pin")
	return s.editErr
}

func (s *fakeStore) ClearSessionPRTombstone(context.Context, string, domain.PRRef) error {
	s.calls = append(s.calls, "untombstone")
	return s.editErr
}

func newFixture(t *testing.T, store *fakeStore) (Tracker, *fakeHost, *State) {
	t.Helper()
	state := &State{}
	host := &fakeHost{state: state, snap: domain.InstanceSnapshot{UUID: "u1", Title: "sess"}}
	tr := New(state, host)
	if store != nil {
		tr.SetPersister(store)
	}
	return tr, host, state
}

func view(t *testing.T, n int) domain.PRView { return fixturetest.PrRow(t, n, domain.PRStateOpen, "b") }

func TestPersistAttach_should_MarkPending_When_NoPersisterOrAFailureHappens(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		store *fakeStore
	}{
		"no persister":         {nil},
		"session not saved":    {&fakeStore{attachErr: domain.ErrSessionNotPersisted}},
		"repository failure":   {&fakeStore{attachErr: errors.New("boom")}},
		"tombstone mirror err": {&fakeStore{tombstoned: true, mirrorErr: errors.New("boom")}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			tr, _, _ := newFixture(t, tc.store)
			tr.PersistAttach(view(t, 7))
			assert.True(t, tr.PersistPending())
		})
	}
}

func TestPersistAttach_should_LeaveNothingPending_When_TheWriteSucceeds(t *testing.T) {
	t.Parallel()
	store := &fakeStore{}
	tr, host, _ := newFixture(t, store)

	tr.PersistAttach(view(t, 7))

	assert.False(t, tr.PersistPending())
	assert.Equal(t, []string{"attach"}, store.calls)
	assert.Empty(t, host.detached)
}

func TestPersistAttach_should_DetachInMemoryAndRewriteTheMirror_When_TheLinkWasTombstoned(t *testing.T) {
	t.Parallel()
	store := &fakeStore{tombstoned: true}
	tr, host, _ := newFixture(t, store)
	v := view(t, 7)

	tr.PersistAttach(v)

	assert.Equal(t, []domain.PRRef{v.Ref}, host.detached)
	assert.Equal(t, []string{"attach", "mirror"}, store.calls)
	assert.False(t, tr.PersistPending())
}

func TestPersistTerminalClear_should_MarkThePendingBit_When_ItCannotWrite(t *testing.T) {
	t.Parallel()
	for name, store := range map[string]*fakeStore{"no persister": nil, "failure": {terminalErr: errors.New("boom")}} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			tr, _, state := newFixture(t, store)
			tr.PersistTerminalClear()
			assert.True(t, state.TerminalClearPending())
			tr.MarkPersisted()
			assert.False(t, state.TerminalClearPending())
		})
	}
	tr, _, state := newFixture(t, &fakeStore{})
	tr.PersistTerminalClear()
	assert.False(t, state.TerminalClearPending())
}

func TestPersistMirrorFromSnapshot_should_SkipASessionWithoutUUID(t *testing.T) {
	t.Parallel()
	store := &fakeStore{}
	tr, host, _ := newFixture(t, nil)
	host.snap.UUID = ""
	tr.PersistMirrorFromSnapshot(store)
	assert.Empty(t, store.calls)

	host.snap.UUID = "u1"
	host.snap.GitHub.GitHubPRNumber = 9
	tr.PersistMirrorFromSnapshot(store)
	assert.Equal(t, []PRMirror{{Number: 9}}, store.mirrors)
}

func TestMirrorDiffers_should_IgnoreAnEmptyStoredURL(t *testing.T) {
	t.Parallel()
	want := PRMirror{URL: "u", Number: 3, Terminal: true}
	assert.False(t, MirrorDiffers(PRMirror{Number: 3, Terminal: true}, want), "an empty stored URL is not drift")
	assert.True(t, MirrorDiffers(PRMirror{URL: "other", Number: 3, Terminal: true}, want))
	assert.True(t, MirrorDiffers(PRMirror{URL: "u", Number: 4, Terminal: true}, want))
	assert.True(t, MirrorDiffers(PRMirror{URL: "u", Number: 3}, want))
}

func TestDetachPersisted_should_CommitTheRepositoryBeforeTheInMemorySet(t *testing.T) {
	t.Parallel()
	v := view(t, 7)
	for name, tc := range map[string]struct {
		store      *fakeStore
		attached   bool
		wantErr    error
		wantFound  bool
		wantCalls  []string
		wantDetach int
	}{
		"not attached writes nothing":     {&fakeStore{}, false, nil, false, nil, 0},
		"attached":                        {&fakeStore{}, true, nil, true, []string{"detach", "mirror"}, 1},
		"repository failure keeps memory": {&fakeStore{editErr: errors.New("boom")}, true, errors.New("boom"), false, []string{"detach"}, 0},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			tr, host, _ := newFixture(t, tc.store)
			if tc.attached {
				host.snap.GitHub.PRs = []domain.PRView{v}
			}
			found, err := tr.DetachPersisted(context.Background(), v.Ref)
			if tc.wantErr != nil {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
			}
			assert.Equal(t, tc.wantFound, found)
			assert.Equal(t, tc.wantCalls, tc.store.calls)
			assert.Len(t, host.detached, tc.wantDetach)
		})
	}
}

func TestEdits_should_RefuseAZeroRefAndAnUneditableStore(t *testing.T) {
	t.Parallel()
	tr, host, _ := newFixture(t, &fakeStore{})
	_, err := tr.DetachPersisted(context.Background(), domain.PRRef{})
	assert.ErrorIs(t, err, ErrZeroPRRef)
	assert.ErrorIs(t, tr.PinPersisted(context.Background(), domain.PRRef{}, true), ErrZeroPRRef)

	bare, bareHost, _ := newFixture(t, nil)
	v := view(t, 7)
	bareHost.snap.GitHub.PRs = []domain.PRView{v}
	_, err = bare.DetachPersisted(context.Background(), v.Ref)
	assert.ErrorIs(t, err, ErrPRPersisterUnavailable)
	assert.ErrorIs(t, bare.AttachManual(context.Background(), v.Ref, domain.PRInitial{}), ErrPRPersisterUnavailable)
	assert.Empty(t, host.pinned)
}

func TestPinPersisted_should_PinInMemoryOnlyAfterTheRepositoryAccepts(t *testing.T) {
	t.Parallel()
	v := view(t, 7)
	store := &fakeStore{editErr: errors.New("boom")}
	tr, host, _ := newFixture(t, store)
	host.snap.GitHub.PRs = []domain.PRView{v}

	require.Error(t, tr.PinPersisted(context.Background(), v.Ref, true))
	assert.Empty(t, host.pinned)

	store.editErr = nil
	pinsBefore, unpinsBefore := PRPinCount("pin"), PRPinCount("unpin")
	require.NoError(t, tr.PinPersisted(context.Background(), v.Ref, true))
	assert.Equal(t, []domain.PRRef{v.Ref}, host.pinned)
	assert.Equal(t, pinsBefore+1, PRPinCount("pin"), "a successful pin is counted")
	assert.Equal(t, unpinsBefore, PRPinCount("unpin"))

	assert.ErrorIs(t, tr.PinPersisted(context.Background(), view(t, 8).Ref, true), ErrPRNotAttached)
}

func TestAttachManual_should_ClearTheTombstoneThenAttachWithTheLockReleased(t *testing.T) {
	t.Parallel()
	store := &fakeStore{}
	tr, host, _ := newFixture(t, store)
	v := view(t, 7)

	require.NoError(t, tr.AttachManual(context.Background(), v.Ref, domain.PRInitial{}))

	assert.Equal(t, []string{"untombstone"}, store.calls)
	assert.Equal(t, []domain.PRRef{v.Ref}, host.attached)
	assert.Nil(t, host.heldDuring, "the attach persists under the same lock, so AttachManual must have released it first")
}

func TestResolveTarget_should_NameThePRAnActionReaches(t *testing.T) {
	t.Parallel()
	one, two := view(t, 7), view(t, 8)
	tr, host, _ := newFixture(t, nil)
	_, err := tr.ResolveTarget(nil)
	assert.ErrorIs(t, err, ErrNoPullRequest)

	host.snap.GitHub.PRs = []domain.PRView{one, two}
	explicit := two.Ref
	got, err := tr.ResolveTarget(&explicit)
	require.NoError(t, err)
	assert.Equal(t, two.Ref, got)

	stranger := view(t, 99).Ref
	_, err = tr.ResolveTarget(&stranger)
	assert.ErrorIs(t, err, ErrPRNotAttached)
	_, err = tr.ResolveTarget(&domain.PRRef{})
	assert.ErrorIs(t, err, ErrZeroPRRef)

	host.snap.GitHub.PRs = nil
	host.gh = repopath.GitHubMetadataView{Owner: "acme", Repo: "app", PRNumber: 5}
	legacy, err := tr.ResolveTarget(nil)
	require.NoError(t, err)
	assert.Equal(t, 5, legacy.Number())
}

type fakeActions struct{ calls []string }

func (f *fakeActions) MergePR(_ context.Context, _ github.RepoRef, n int, m string) error {
	f.calls = append(f.calls, "merge:"+m)
	return nil
}

func (f *fakeActions) ClosePR(context.Context, github.RepoRef, int) error {
	f.calls = append(f.calls, "close")
	return nil
}

func (f *fakeActions) PostPRComment(context.Context, github.RepoRef, int, string) error {
	f.calls = append(f.calls, "comment")
	return nil
}

func (f *fakeActions) GetPRComments(context.Context, github.RepoRef, int) ([]github.PRComment, error) {
	return nil, nil
}

func (f *fakeActions) GetPRDiff(context.Context, github.RepoRef, int) (string, error) { return "", nil }

func TestActions_should_ReachTheInjectedClientForTheResolvedPR(t *testing.T) {
	t.Parallel()
	v := view(t, 7)
	tr, host, _ := newFixture(t, nil)
	host.snap.GitHub.PRs = []domain.PRView{v}
	client := &fakeActions{}
	tr.SetActionClient(client)

	require.NoError(t, tr.MergePR(context.Background(), nil, ""))
	require.NoError(t, tr.MergePR(context.Background(), nil, "squash"))
	assert.Error(t, tr.MergePR(context.Background(), nil, "fast-forward"))
	require.NoError(t, tr.ClosePR(context.Background(), &v.Ref))
	assert.Error(t, tr.PostComment(context.Background(), nil, ""), "an empty body is refused")
	require.NoError(t, tr.PostComment(context.Background(), nil, "hi"))

	assert.Equal(t, []string{"merge:merge", "merge:squash", "close", "comment"}, client.calls)
}
