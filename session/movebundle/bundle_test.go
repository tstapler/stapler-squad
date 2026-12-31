package movebundle

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func bytesSource(kind MemberKind, name string, data []byte) Source {
	return Source{Kind: kind, Name: name, Open: func() (io.ReadCloser, error) {
		return io.NopCloser(bytes.NewReader(data)), nil
	}}
}

func sha(data []byte) string {
	s := sha256.Sum256(data)
	return hex.EncodeToString(s[:])
}

func testHeader() Header {
	return Header{
		MoveID: "01J5ZZZZZZZZZZZZZZZZZZZZZZ", SessionUUID: "7f3c2a10-1111-4222-8333-944455556666",
		SourceHost: "host_01JEXAMPLESRC", TargetHost: "host_01JEXAMPLETGT", EpochNext: 3,
		CLIVersion: "2.1.345", TipSHA: strings.Repeat("a", 40),
	}
}

func TestBuildExtract_should_RoundTripWithHashes_When_MembersAreMixed(t *testing.T) {
	t.Parallel()
	instance := bytes.Repeat([]byte("i"), 2<<10)
	transcript := bytes.Repeat([]byte(`{"type":"user","cwd":"/tmp/x"}`+"\n"), 20<<10) // ~600 KiB, compressible
	summary := bytes.Repeat([]byte("s"), 4<<10)
	sidecar := []byte(`{"a":1}`)
	var buf bytes.Buffer
	res, err := Build(&buf, testHeader(), []Source{
		bytesSource(KindInstance, "", instance),
		bytesSource(KindTranscript, "", transcript),
		bytesSource(KindHandoffSummary, "", summary),
		bytesSource(KindSidecarFile, "subagents/a1.jsonl", sidecar),
	}, DefaultLimits())
	require.NoError(t, err)
	require.Equal(t, int64(buf.Len()), res.Bytes)
	require.Equal(t, sha(buf.Bytes()), res.BundleSHA256)

	dest := filepath.Join(t.TempDir(), "out")
	ex, err := Extract(&buf, dest, DefaultLimits())
	require.NoError(t, err)
	require.Equal(t, res.Manifest, ex.Manifest)

	for _, c := range []struct {
		kind MemberKind
		want []byte
	}{{KindInstance, instance}, {KindTranscript, transcript}, {KindHandoffSummary, summary}} {
		p, ok := ex.Path(c.kind)
		require.True(t, ok)
		got, err := os.ReadFile(p)
		require.NoError(t, err)
		require.Equal(t, sha(c.want), sha(got), c.kind)
		info, err := os.Stat(p)
		require.NoError(t, err)
		require.Equal(t, os.FileMode(0o600), info.Mode().Perm(), c.kind)
	}
	sp, ok := ex.SidecarPath("subagents/a1.jsonl")
	require.True(t, ok)
	got, err := os.ReadFile(sp)
	require.NoError(t, err)
	require.Equal(t, sidecar, got)
	dirInfo, err := os.Stat(filepath.Dir(sp))
	require.NoError(t, err)
	require.Equal(t, os.FileMode(0o700), dirInfo.Mode().Perm())
	require.Equal(t, os.FileMode(0o700), mustStat(t, dest).Mode().Perm())
}

func mustStat(t *testing.T, p string) os.FileInfo {
	t.Helper()
	info, err := os.Stat(p)
	require.NoError(t, err)
	return info
}

func TestBuild_should_ReturnSourceChanged_When_MemberDiffersBetweenPasses(t *testing.T) {
	t.Parallel()
	calls := 0
	src := Source{Kind: KindInstance, Open: func() (io.ReadCloser, error) {
		calls++
		if calls == 1 {
			return io.NopCloser(strings.NewReader("first")), nil
		}
		return io.NopCloser(strings.NewReader("second!")), nil
	}}
	_, err := Build(io.Discard, testHeader(), []Source{src}, DefaultLimits())
	require.ErrorIs(t, err, ErrSourceChanged)
}

func TestBuild_should_RejectBadMembers_When_RulesAreViolatedOnTheSendSide(t *testing.T) {
	t.Parallel()
	_, err := Build(io.Discard, testHeader(), []Source{
		bytesSource(KindInstance, "", []byte("a")), bytesSource(KindInstance, "", []byte("b")),
	}, DefaultLimits())
	require.ErrorIs(t, err, ErrDuplicateMember)
	_, err = Build(io.Discard, testHeader(), []Source{bytesSource(KindSidecarFile, "../x", []byte("a"))}, DefaultLimits())
	require.ErrorIs(t, err, ErrBadMemberName)
}

func TestExtract_should_ReturnDecodedTooLarge_When_ManifestExceedsCap(t *testing.T) {
	t.Parallel()
	var buf bytes.Buffer
	_, err := Build(&buf, testHeader(), []Source{bytesSource(KindTranscript, "", bytes.Repeat([]byte("z"), 2<<20))}, DefaultLimits())
	require.NoError(t, err)
	lim := DefaultLimits()
	lim.MaxDecodedTotal = 1 << 20
	dest := filepath.Join(t.TempDir(), "out")
	_, err = Extract(&buf, dest, lim)
	require.ErrorIs(t, err, ErrDecodedTooLarge)
	require.NoDirExists(t, dest)
}

func TestExtract_should_ReturnUnsupportedVersionBeforeAnyMember_When_VersionIsNine(t *testing.T) {
	t.Parallel()
	raw := rawBundle(t, `{"version":9,"future_field":true}`, nil)
	dest := filepath.Join(t.TempDir(), "out")
	_, err := Extract(bytes.NewReader(raw), dest, DefaultLimits())
	require.ErrorIs(t, err, ErrUnsupportedVersion)
	require.NoDirExists(t, dest)
}

func TestExtract_should_RefuseExistingDest(t *testing.T) {
	t.Parallel()
	dest := t.TempDir()
	_, err := Extract(bytes.NewReader(nil), dest, DefaultLimits())
	require.ErrorIs(t, err, ErrDestExists)
}

func TestExtract_should_ReturnCompressedTooLarge_When_StreamExceedsCap(t *testing.T) {
	t.Parallel()
	noise := make([]byte, 256<<10)
	for i := range noise {
		noise[i] = byte(i*31 + i>>3) // incompressible enough
	}
	var buf bytes.Buffer
	_, err := Build(&buf, testHeader(), []Source{bytesSource(KindTranscript, "", noise)}, DefaultLimits())
	require.NoError(t, err)
	lim := DefaultLimits()
	lim.MaxCompressedTotal = int64(buf.Len() / 2)
	_, err = Extract(&buf, filepath.Join(t.TempDir(), "out"), lim)
	require.ErrorIs(t, err, ErrCompressedTooLarge)
}

func TestBuildExtract_should_CarryGitPackAsSingletonMember(t *testing.T) {
	t.Parallel()
	pack := bytes.Repeat([]byte("PACK"), 4<<10)
	var buf bytes.Buffer
	_, err := Build(&buf, testHeader(), []Source{
		bytesSource(KindInstance, "", []byte(`{}`)),
		bytesSource(KindGitPack, "", pack),
	}, DefaultLimits())
	require.NoError(t, err)
	ex, err := Extract(bytes.NewReader(buf.Bytes()), filepath.Join(t.TempDir(), "x"), DefaultLimits())
	require.NoError(t, err)
	p, ok := ex.Path(KindGitPack)
	require.True(t, ok)
	got, err := os.ReadFile(p)
	require.NoError(t, err)
	require.Equal(t, pack, got)

	_, err = Build(&bytes.Buffer{}, testHeader(), []Source{bytesSource(KindGitPack, "", pack), bytesSource(KindGitPack, "", pack)}, DefaultLimits())
	require.ErrorIs(t, err, ErrDuplicateMember)
	_, err = Build(&bytes.Buffer{}, testHeader(), []Source{bytesSource(KindGitPack, "named", pack)}, DefaultLimits())
	require.ErrorIs(t, err, ErrBadMemberName)
}
