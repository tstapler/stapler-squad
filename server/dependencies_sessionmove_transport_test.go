package server

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/session/domain/movespec"
	"github.com/tstapler/stapler-squad/session/git"
	"github.com/tstapler/stapler-squad/session/git/backend"
	"github.com/tstapler/stapler-squad/session/movebundle"
	"github.com/tstapler/stapler-squad/session/sessionmove"
)

const hexA = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

type fakePackOps struct {
	haves      []backend.CommitSHA
	gotHaves   []backend.CommitSHA
	gotDir     string
	body       string
	buildErr   error
	havesCalls []string
}

func (f *fakePackOps) Haves(_ context.Context, dir string) ([]backend.CommitSHA, error) {
	f.havesCalls = append(f.havesCalls, dir)
	return f.haves, nil
}

func (f *fakePackOps) BuildPack(_ context.Context, dir string, _ backend.CommitSHA, haves []backend.CommitSHA, w io.Writer) (git.MovePackResult, error) {
	f.gotDir, f.gotHaves = dir, haves
	if f.buildErr != nil {
		return git.MovePackResult{}, f.buildErr
	}
	_, err := io.WriteString(w, f.body)
	return git.MovePackResult{}, err
}

func newSides(ops *fakePackOps) packSides {
	return packSides{
		Ops:       ops,
		SourceDir: func(movespec.SessionUUID) (string, bool) { return "/src/repo", true },
		TargetPaths: func(req sessionmove.FetchRequest) (string, string, error) {
			if req.RepoName == "" {
				return "", "", errors.New("unknown repo")
			}
			return "/dst/repo", "/dst/wt", nil
		},
	}
}

func TestPeerBundleTransport_should_AdvertiseTargetTipsAndPackWithThem(t *testing.T) {
	t.Parallel()
	ops := &fakePackOps{haves: []backend.CommitSHA{hexA}, body: "PACKDATA"}
	tr := peerBundleTransport{newSides(ops)}

	offer := tr.Offer(context.Background(), sessionmove.OfferInput{Request: sessionmove.PrepareRequest{RepoOwner: "o", RepoName: "r"}})
	require.True(t, offer.Available)
	assert.Equal(t, []string{hexA}, offer.Haves)

	out := filepath.Join(t.TempDir(), "m.pack")
	res, err := tr.Stage(context.Background(), sessionmove.StageInput{SessionUUID: "u", Tip: hexA, Offer: offer, PackOut: out})
	require.NoError(t, err)
	assert.True(t, res.PackInBundle)
	assert.Equal(t, "/src/repo", ops.gotDir)
	assert.Equal(t, []backend.CommitSHA{hexA}, ops.gotHaves)
	raw, err := os.ReadFile(out)
	require.NoError(t, err)
	assert.Equal(t, "PACKDATA", string(raw))
	st, _ := os.Stat(out)
	assert.Equal(t, os.FileMode(0o600), st.Mode().Perm())
}

func TestPeerBundleTransport_should_SendFullHistory_When_TargetRepoUnknown(t *testing.T) {
	t.Parallel()
	ops := &fakePackOps{haves: []backend.CommitSHA{hexA}}
	offer := peerBundleTransport{newSides(ops)}.Offer(context.Background(), sessionmove.OfferInput{})
	assert.True(t, offer.Available)
	assert.Empty(t, offer.Haves)
	assert.Empty(t, ops.havesCalls)
}

func TestPeerBundleTransport_should_DropMalformedHaves_And_RemoveFailedPack(t *testing.T) {
	t.Parallel()
	ops := &fakePackOps{buildErr: git.ErrPackTooLarge}
	out := filepath.Join(t.TempDir(), "m.pack")
	_, err := peerBundleTransport{newSides(ops)}.Stage(context.Background(), sessionmove.StageInput{
		SessionUUID: "u", Tip: hexA, PackOut: out,
		Offer: sessionmove.TransportOffer{Haves: []string{hexA, "--upload-pack=evil", "ZZ", strings.ToUpper(hexA)}},
	})
	require.ErrorIs(t, err, git.ErrPackTooLarge)
	assert.ErrorContains(t, err, "origin transport")
	assert.Equal(t, []backend.CommitSHA{hexA}, ops.gotHaves, "only well-formed lower-case 40-hex ids are used")
	assert.NoFileExists(t, out)
}

func TestPeerBundleTransport_should_FindPackInBundleOrRefuse(t *testing.T) {
	t.Parallel()
	var buf bytes.Buffer
	_, err := movebundle.Build(&buf, movebundle.Header{MoveID: "01J5ZZZZZZZZZZZZZZZZZZZZZZ", SessionUUID: "7f3c2a10-1111-4222-8333-944455556666", SourceHost: "a", TargetHost: "b", EpochNext: 1},
		[]movebundle.Source{{Kind: movebundle.KindGitPack, Open: func() (io.ReadCloser, error) { return io.NopCloser(strings.NewReader("PACK")), nil }}}, movebundle.DefaultLimits())
	require.NoError(t, err)
	ex, err := movebundle.Extract(&buf, filepath.Join(t.TempDir(), "x"), movebundle.DefaultLimits())
	require.NoError(t, err)
	p, err := peerBundleTransport{}.PackPath(sessionmove.LandInput{Extracted: ex})
	require.NoError(t, err)
	assert.FileExists(t, p)

	var empty bytes.Buffer
	_, err = movebundle.Build(&empty, movebundle.Header{MoveID: "01J5ZZZZZZZZZZZZZZZZZZZZZZ", SessionUUID: "7f3c2a10-1111-4222-8333-944455556666", SourceHost: "a", TargetHost: "b", EpochNext: 1}, nil, movebundle.DefaultLimits())
	require.NoError(t, err)
	ex2, err := movebundle.Extract(&empty, filepath.Join(t.TempDir(), "y"), movebundle.DefaultLimits())
	require.NoError(t, err)
	_, err = peerBundleTransport{}.PackPath(sessionmove.LandInput{Extracted: ex2})
	require.Error(t, err)
}

func fakeLook(found bool) func(string) (string, error) {
	return func(string) (string, error) {
		if !found {
			return "", exec.ErrNotFound
		}
		return "/usr/bin/rsync", nil
	}
}

func TestRsyncTransport_should_ReportWhyItIsUnavailableOnTheTarget(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	inbox := filepath.Join(t.TempDir(), "in-1", "inbox")

	missing := rsyncTransport{packSides: newSides(&fakePackOps{}), TargetSpec: "ws", LookPath: fakeLook(false)}.Offer(ctx, sessionmove.OfferInput{InboxDir: inbox})
	assert.False(t, missing.Available)
	assert.Contains(t, missing.Reason, "rsync is not installed on the target")

	noSpec := rsyncTransport{packSides: newSides(&fakePackOps{}), LookPath: fakeLook(true)}.Offer(ctx, sessionmove.OfferInput{InboxDir: inbox})
	assert.False(t, noSpec.Available)
	assert.Contains(t, noSpec.Reason, moveRsyncTargetEnv)
	assert.NoDirExists(t, inbox, "an unavailable transport creates nothing")
}

func TestRsyncTransport_should_ComputeDestAndCreatePrivateInbox_And_CreateNothingOnDryRun(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	inbox := filepath.Join(t.TempDir(), "in-1", "inbox")
	tr := rsyncTransport{packSides: newSides(&fakePackOps{haves: []backend.CommitSHA{hexA}}), TargetSpec: "devws:", LookPath: fakeLook(true)}

	dry := tr.Offer(ctx, sessionmove.OfferInput{Request: sessionmove.PrepareRequest{RepoOwner: "o", RepoName: "r"}})
	assert.True(t, dry.Available)
	assert.Empty(t, dry.Dest)

	offer := tr.Offer(ctx, sessionmove.OfferInput{InboxDir: inbox, Request: sessionmove.PrepareRequest{RepoOwner: "o", RepoName: "r"}})
	require.True(t, offer.Available)
	assert.Equal(t, "devws:"+inbox+"/", offer.Dest)
	assert.Equal(t, []string{hexA}, offer.Haves)
	st, err := os.Stat(inbox)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o700), st.Mode().Perm())
}

func TestRsyncTransport_should_RefuseSourceWithoutRsyncOrWithMalformedDest(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	assert.ErrorContains(t, rsyncTransport{LookPath: fakeLook(false)}.Usable(ctx, sessionmove.TransportOffer{Available: true}), "not installed on the source")
	ok := rsyncTransport{LookPath: fakeLook(true)}
	require.NoError(t, ok.Usable(ctx, sessionmove.TransportOffer{Dest: "devws:/home/u/inbox/"}))
	for _, bad := range []string{"-e/bin/sh:/x/", "devws:/x", "devws:/a b/", "devws:/a;rm/", "no-colon/", "devws:/x/\n"} {
		assert.Error(t, ok.Usable(ctx, sessionmove.TransportOffer{Dest: bad}), bad)
	}
}

func TestValidateRsyncDest_should_AdmitOnlySshFormAbsoluteDirs(t *testing.T) {
	t.Parallel()
	for _, good := range []string{"user@host:/p/", "host:/home/u/inbox/", "[::1]:/p/", "u@[fe80::1]:/p/"} {
		assert.NoError(t, validateRsyncDest(good), good)
	}
	for _, bad := range []string{
		"rsync://x/m/",  // rsync daemon URL
		"host::mod/",    // daemon module syntax
		"/abs:/",        // slash before the first colon: a local path
		"host:rel/",     // relative to the login directory
		"host://p/",     // network-path style
		"-ohost:/p/",    // option-like
		"u@-oProxy:/p/", // option-like host
		":/p/",          // empty host
		"[::1]/p/",      // bracketed host without ":"
	} {
		assert.Error(t, validateRsyncDest(bad), bad)
	}
}

func TestRsyncTransport_should_RunRsyncWithResumableArgsAndOperandsAfterDoubleDash(t *testing.T) {
	t.Parallel()
	var gotBin string
	var gotArgs []string
	tr := rsyncTransport{
		packSides: newSides(&fakePackOps{body: "PACK"}), Rsh: "ssh -p 2222", LookPath: fakeLook(true),
		Run: func(_ context.Context, bin string, args []string) error { gotBin, gotArgs = bin, args; return nil },
	}
	out := filepath.Join(t.TempDir(), "m.pack")
	res, err := tr.Stage(context.Background(), sessionmove.StageInput{SessionUUID: "u", Tip: hexA, PackOut: out, Offer: sessionmove.TransportOffer{Dest: "devws:/home/u/inbox/"}})
	require.NoError(t, err)
	assert.False(t, res.PackInBundle, "rsync delivers the pack outside the bundle")
	assert.Equal(t, "/usr/bin/rsync", gotBin)
	assert.Contains(t, gotArgs, "--partial")
	assert.Equal(t, []string{"-e", "ssh -p 2222"}, gotArgs[2:4])
	assert.Equal(t, []string{"--", out, "devws:/home/u/inbox/git.pack"}, gotArgs[len(gotArgs)-3:])
}

func TestRsyncTransport_should_Fail_When_DestMissingOrRsyncFails(t *testing.T) {
	t.Parallel()
	tr := rsyncTransport{packSides: newSides(&fakePackOps{body: "PACK"}), LookPath: fakeLook(true),
		Run: func(context.Context, string, []string) error { return errors.New("connection refused") }}
	in := sessionmove.StageInput{SessionUUID: "u", Tip: hexA, PackOut: filepath.Join(t.TempDir(), "m.pack"), Offer: sessionmove.TransportOffer{Dest: "devws:/i/"}}
	_, err := tr.Stage(context.Background(), in)
	assert.ErrorContains(t, err, "connection refused")
	in.Offer.Dest = ""
	_, err = tr.Stage(context.Background(), in)
	assert.ErrorContains(t, err, "malformed")
}

func TestRsyncTransport_should_OnlyAcceptARegularPackFileInTheInbox(t *testing.T) {
	t.Parallel()
	inbox := t.TempDir()
	tr := rsyncTransport{}
	_, err := tr.PackPath(sessionmove.LandInput{InboxDir: inbox})
	require.Error(t, err)

	real := filepath.Join(t.TempDir(), "elsewhere")
	require.NoError(t, os.WriteFile(real, []byte("x"), 0o600))
	require.NoError(t, os.Symlink(real, filepath.Join(inbox, rsyncPackName)))
	_, err = tr.PackPath(sessionmove.LandInput{InboxDir: inbox})
	require.ErrorContains(t, err, "not a regular file")

	big := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(big, rsyncPackName), []byte("12345678"), 0o600))
	_, err = rsyncTransport{MaxBytes: 7}.PackPath(sessionmove.LandInput{InboxDir: big})
	require.ErrorContains(t, err, "over the 7 byte cap")
	_, err = rsyncTransport{MaxBytes: 8}.PackPath(sessionmove.LandInput{InboxDir: big})
	require.NoError(t, err, "a pack of exactly the cap is within it")

	inbox2 := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(inbox2, rsyncPackName), []byte("PACK"), 0o600))
	p, err := tr.PackPath(sessionmove.LandInput{InboxDir: inbox2})
	require.NoError(t, err)
	assert.Equal(t, filepath.Join(inbox2, rsyncPackName), p)
}

// TestRsyncTransport_should_CopyThroughRealRsync drives the real binary with a remote shell that
// ignores the host and runs the command locally, so no ssh server is needed.
func TestRsyncTransport_should_CopyThroughRealRsync(t *testing.T) {
	bin, err := exec.LookPath("rsync")
	if err != nil {
		t.Skip("rsync is not installed")
	}
	dir := t.TempDir()
	rsh := filepath.Join(dir, "fake-rsh")
	require.NoError(t, os.WriteFile(rsh, []byte("#!/bin/sh\nshift\nexec \"$@\"\n"), 0o700)) // #nosec G306 -- test helper script
	inbox := filepath.Join(dir, "inbox")
	require.NoError(t, os.MkdirAll(inbox, 0o700))
	tr := rsyncTransport{packSides: newSides(&fakePackOps{body: strings.Repeat("PACKDATA", 1024)}), Rsh: rsh, LookPath: func(string) (string, error) { return bin, nil }}
	out := filepath.Join(dir, "m.pack")

	_, err = tr.Stage(context.Background(), sessionmove.StageInput{SessionUUID: "u", Tip: hexA, PackOut: out, Offer: sessionmove.TransportOffer{Dest: "localhost:" + inbox + "/"}})
	require.NoError(t, err)

	got, err := tr.PackPath(sessionmove.LandInput{InboxDir: inbox})
	require.NoError(t, err)
	raw, err := os.ReadFile(got)
	require.NoError(t, err)
	assert.Equal(t, strings.Repeat("PACKDATA", 1024), string(raw))
}
