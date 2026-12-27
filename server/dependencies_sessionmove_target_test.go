package server

import (
	"context"
	"crypto/ed25519"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tstapler/stapler-squad/session/domain/movespec"
	"github.com/tstapler/stapler-squad/session/sessionmove"
)

type fakeTargetHost struct {
	existing  map[movespec.SessionUUID]bool
	created   []sessionmove.ImportedSession
	deleted   []movespec.SessionUUID
	started   []movespec.SessionUUID
	installed bool
	repoOK    bool
	startMode movespec.TranscriptMode
	startErr  error
}

func (h *fakeTargetHost) Exists(u movespec.SessionUUID) bool { return h.existing[u] }
func (h *fakeTargetHost) Create(_ context.Context, in sessionmove.ImportedSession) error {
	h.created = append(h.created, in)
	h.existing[in.Projection.SessionUUID] = true
	return nil
}
func (h *fakeTargetHost) Delete(_ context.Context, u movespec.SessionUUID) error {
	h.deleted = append(h.deleted, u)
	delete(h.existing, u)
	return nil
}
func (h *fakeTargetHost) StartMoved(_ context.Context, u movespec.SessionUUID, _ sessionmove.StartContext) (movespec.TranscriptMode, error) {
	h.started = append(h.started, u)
	return h.startMode, h.startErr
}
func (h *fakeTargetHost) ProgramInstalled(movespec.ProgramKind) bool { return h.installed }
func (h *fakeTargetHost) RepoKnown(sessionmove.PrepareRequest) bool  { return h.repoOK }

type fakePlacer struct{ placed int }

func (p *fakePlacer) Place(context.Context, sessionmove.ImportedSession) error {
	p.placed++
	return nil
}

func newTarget() (liveMoveTarget, *fakeTargetHost, *fakePlacer) {
	h := &fakeTargetHost{existing: map[movespec.SessionUUID]bool{}, installed: true, repoOK: true, startMode: movespec.TranscriptResumed}
	p := &fakePlacer{}
	return liveMoveTarget{Host: h, Transcripts: p}, h, p
}

type oneKey struct {
	id  movespec.HostID
	pub ed25519.PublicKey
}

func (k oneKey) PublicKey(h movespec.HostID) (ed25519.PublicKey, bool) { return k.pub, h == k.id }

func validToken(t *testing.T, uuid movespec.SessionUUID) *movespec.ActivationToken {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(nil)
	require.NoError(t, err)
	now := time.Unix(1000, 0)
	sg := movespec.SignGrant(movespec.ActivationGrant{
		MoveID: "m", SessionUUID: uuid, From: "src", To: "tgt", Epoch: 2, NotBefore: now.Add(-time.Minute), Expires: now.Add(time.Minute),
	}, priv)
	tok, err := sg.Verify("tgt", now, 0, oneKey{id: "src", pub: pub})
	require.NoError(t, err)
	return tok
}

func TestLiveMoveTarget_should_BlockPreflight_When_SessionAlreadyExists(t *testing.T) {
	t.Parallel()
	tg, h, _ := newTarget()
	h.existing["u"] = true
	checks := tg.PreflightTarget(context.Background(), sessionmove.PrepareRequest{SessionUUID: "u"})
	assert.Equal(t, sessionmove.CheckFail, checks[0].Status)
	assert.True(t, checks[0].Blocking)
}

func TestLiveMoveTarget_should_BlockPreflight_When_RepoNotCloned(t *testing.T) {
	t.Parallel()
	tg, h, _ := newTarget()
	h.repoOK = false
	checks := tg.PreflightTarget(context.Background(), sessionmove.PrepareRequest{SessionUUID: "u", RepoOwner: "o", RepoName: "r"})
	assert.Equal(t, sessionmove.CheckFail, checks[1].Status)
	assert.Contains(t, checks[1].FixHint, "o/r")
}

func TestLiveMoveTarget_should_PlaceTranscript_When_ClaudeBundleCarriesOne(t *testing.T) {
	t.Parallel()
	tg, h, p := newTarget()
	mode, err := tg.CreateImported(context.Background(), sessionmove.ImportedSession{
		Projection: movespec.InstanceProjection{SessionUUID: "u", ProgramKind: movespec.ProgramClaude}, TranscriptPath: "/t",
	})
	require.NoError(t, err)
	assert.Equal(t, movespec.TranscriptResumed, mode)
	assert.Equal(t, 1, p.placed)
	assert.Len(t, h.created, 1)
}

func TestLiveMoveTarget_should_FallBackToSummary_When_NoTranscript(t *testing.T) {
	t.Parallel()
	tg, _, p := newTarget()
	mode, err := tg.CreateImported(context.Background(), sessionmove.ImportedSession{
		Projection: movespec.InstanceProjection{SessionUUID: "u", ProgramKind: movespec.ProgramPi}, TranscriptPath: "/t",
	})
	require.NoError(t, err)
	assert.Equal(t, movespec.TranscriptSummaryFallback, mode, "non-claude kinds never resume a transcript")
	assert.Zero(t, p.placed)
}

func TestLiveMoveTarget_should_RefuseCreate_When_ProgramMissing(t *testing.T) {
	t.Parallel()
	tg, h, _ := newTarget()
	h.installed = false
	_, err := tg.CreateImported(context.Background(), sessionmove.ImportedSession{
		Projection: movespec.InstanceProjection{SessionUUID: "u", ProgramKind: movespec.ProgramClaude},
	})
	assert.ErrorIs(t, err, movespec.ErrUnsupportedProgram)
	assert.Empty(t, h.created)
}

func TestLiveMoveTarget_should_DeleteIdempotently(t *testing.T) {
	t.Parallel()
	tg, h, _ := newTarget()
	require.NoError(t, tg.DeleteImported(context.Background(), "u"))
	assert.Empty(t, h.deleted)
	h.existing["u"] = true
	require.NoError(t, tg.DeleteImported(context.Background(), "u"))
	assert.Equal(t, []movespec.SessionUUID{"u"}, h.deleted)
}

func TestLiveMoveTarget_should_RefuseActivate_When_TokenInvalid(t *testing.T) {
	t.Parallel()
	tg, h, _ := newTarget()
	_, err := tg.Activate(context.Background(), nil, sessionmove.StartContext{})
	assert.ErrorIs(t, err, errMoveTokenRequired)
	_, err = tg.Activate(context.Background(), &movespec.ActivationToken{}, sessionmove.StartContext{})
	assert.ErrorIs(t, err, errMoveTokenRequired)
	assert.Empty(t, h.started)
}

func TestLiveMoveTarget_should_StartTokenSession_When_TokenValid(t *testing.T) {
	t.Parallel()
	tg, h, _ := newTarget()
	mode, err := tg.Activate(context.Background(), validToken(t, "u"), sessionmove.StartContext{})
	require.NoError(t, err)
	assert.Equal(t, "resumed", mode)
	assert.Equal(t, []movespec.SessionUUID{"u"}, h.started)
	h.startErr = errors.New("boom")
	_, err = tg.Activate(context.Background(), validToken(t, "u"), sessionmove.StartContext{})
	assert.Error(t, err)
}

func TestLiveMoveTarget_should_RefuseWithRepoIdentityUnavailable_When_TheRequestHasNoRepoIdentity(t *testing.T) {
	t.Parallel()
	tgt, _, _ := newTarget() // the fake host would answer RepoKnown=true for anything
	checks := tgt.PreflightTarget(context.Background(), sessionmove.PrepareRequest{SessionUUID: "u", RepoOwner: "o"})

	byID := map[string]sessionmove.Check{}
	for _, c := range checks {
		byID[c.ID] = c
	}
	assert.Equal(t, sessionmove.CheckFail, byID["repo_known"].Status, "an empty identity must never pass repo_known")
	assert.Equal(t, sessionmove.CheckFail, byID[sessionmove.CheckRepoIdentityPresent].Status)
	assert.True(t, byID[sessionmove.CheckRepoIdentityPresent].Blocking)
}

// holdingHost adds the optional Holds answer to the fake host.
type holdingHost struct {
	*fakeTargetHost
	title    string
	archived bool
}

func (h holdingHost) Holds(movespec.SessionUUID) (string, bool, bool) {
	return h.title, h.archived, true
}

func checksByID(checks []sessionmove.Check) map[string]sessionmove.Check {
	out := map[string]sessionmove.Check{}
	for _, c := range checks {
		out[c.ID] = c
	}
	return out
}

func TestLiveMoveTarget_should_NameTheArchivedCopyAndHowToClearIt_When_TheHostKeptItsCopy(t *testing.T) {
	t.Parallel()
	tgt, h, _ := newTarget()
	h.existing["u"] = true
	tgt.Host = holdingHost{fakeTargetHost: h, title: "fix-login", archived: true}

	got := checksByID(tgt.PreflightTarget(context.Background(), sessionmove.PrepareRequest{SessionUUID: "u", RepoOwner: "o", RepoName: "r"}))["session_absent"]

	assert.Equal(t, sessionmove.CheckFail, got.Status)
	assert.True(t, got.Blocking)
	assert.Contains(t, got.FixHint, `"fix-login"`)
	assert.Contains(t, got.FixHint, "archived copy")
	assert.Contains(t, got.FixHint, "delete it", "the refusal says what to do")
}

func TestLiveMoveTarget_should_SayALiveSessionHoldsTheID_When_TheCopyIsNotArchived(t *testing.T) {
	t.Parallel()
	tgt, h, _ := newTarget()
	h.existing["u"] = true
	tgt.Host = holdingHost{fakeTargetHost: h, title: "fix-login", archived: false}

	got := checksByID(tgt.PreflightTarget(context.Background(), sessionmove.PrepareRequest{SessionUUID: "u", RepoOwner: "o", RepoName: "r"}))["session_absent"]

	assert.Equal(t, sessionmove.CheckFail, got.Status)
	assert.Contains(t, got.FixHint, "live session")
	assert.NotContains(t, got.FixHint, "archived copy")
}

func TestLiveMoveTarget_should_TellHowToMakeTheRepoKnown_When_NoSessionWorksInIt(t *testing.T) {
	t.Parallel()
	tgt, h, _ := newTarget()
	h.repoOK = false

	got := checksByID(tgt.PreflightTarget(context.Background(), sessionmove.PrepareRequest{SessionUUID: "u", RepoOwner: "o", RepoName: "r"}))["repo_known"]

	assert.Equal(t, sessionmove.CheckFail, got.Status)
	assert.Contains(t, got.FixHint, "o/r")
	assert.Contains(t, got.FixHint, "session", "names the way the target recognises a repository")
}
