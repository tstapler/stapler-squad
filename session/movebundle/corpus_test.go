package movebundle

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/klauspost/compress/zstd"
	"github.com/stretchr/testify/require"
)

// encodeMember frames data as one member: zstd stream cut into chunks, zero terminator.
func encodeMember(t testing.TB, data []byte) []byte {
	t.Helper()
	var out bytes.Buffer
	cw := &chunkWriter{w: &out}
	enc, err := zstd.NewWriter(cw, zstd.WithEncoderConcurrency(1))
	require.NoError(t, err)
	_, err = enc.Write(data)
	require.NoError(t, err)
	require.NoError(t, enc.Close())
	require.NoError(t, cw.finish())
	return out.Bytes()
}

// rawBundle assembles magic, manifest JSON and pre-framed members without any validation.
func rawBundle(t testing.TB, manifestJSON string, members [][]byte) []byte {
	t.Helper()
	var b bytes.Buffer
	b.WriteString(magic)
	var n [4]byte
	binary.BigEndian.PutUint32(n[:], uint32(len(manifestJSON)))
	b.Write(n[:])
	b.WriteString(manifestJSON)
	for _, m := range members {
		b.Write(m)
	}
	return b.Bytes()
}

func manifestJSON(t testing.TB, entries ...MemberEntry) string {
	t.Helper()
	raw, err := json.Marshal(Manifest{Version: FormatVersion, Header: testHeader(), Members: entries})
	require.NoError(t, err)
	return string(raw)
}

func entry(kind MemberKind, name string, data []byte) MemberEntry {
	return MemberEntry{Kind: kind, Name: name, Size: int64(len(data)), SHA256: sha(data)}
}

type corpusCase struct {
	name   string
	want   error
	lim    func(*Limits)
	bundle func(t testing.TB) []byte
}

func corpus() []corpusCase {
	small := []byte("data")
	return []corpusCase{
		{name: "traversal_dotdot", want: ErrBadMemberName, bundle: func(t testing.TB) []byte {
			return rawBundle(t, manifestJSON(t, entry(KindSidecarFile, "../evil", small)), [][]byte{encodeMember(t, small)})
		}},
		{name: "absolute_path", want: ErrBadMemberName, bundle: func(t testing.TB) []byte {
			return rawBundle(t, manifestJSON(t, entry(KindSidecarFile, "/etc/cron.d/x", small)), [][]byte{encodeMember(t, small)})
		}},
		{name: "duplicate_name", want: ErrDuplicateMember, bundle: func(t testing.TB) []byte {
			e := entry(KindSidecarFile, "a/b", small)
			return rawBundle(t, manifestJSON(t, e, e), [][]byte{encodeMember(t, small), encodeMember(t, small)})
		}},
		{name: "oversize_header", want: ErrManifestTooLarge, bundle: func(t testing.TB) []byte {
			var b bytes.Buffer
			b.WriteString(magic)
			b.Write([]byte{0xff, 0xff, 0xff, 0xff})
			return b.Bytes()
		}},
		{name: "zstd_bomb", want: ErrDecodedTooLarge, bundle: func(t testing.TB) []byte {
			bomb := make([]byte, 8<<20) // zeros: tiny compressed, 8 MiB decoded
			e := entry(KindTranscript, "", small)
			return rawBundle(t, manifestJSON(t, e), [][]byte{encodeMember(t, bomb)})
		}},
		{name: "name_collision_after_normalization", want: ErrNameCollision, bundle: func(t testing.TB) []byte {
			return rawBundle(t, manifestJSON(t, entry(KindSidecarFile, "Dir/f", small), entry(KindSidecarFile, "dir/f", small)),
				[][]byte{encodeMember(t, small), encodeMember(t, small)})
		}},
		{name: "file_then_directory_collision", want: ErrNameCollision, bundle: func(t testing.TB) []byte {
			return rawBundle(t, manifestJSON(t, entry(KindSidecarFile, "a", small), entry(KindSidecarFile, "a/b", small)),
				[][]byte{encodeMember(t, small), encodeMember(t, small)})
		}},
		{name: "unclean_name", want: ErrBadMemberName, bundle: func(t testing.TB) []byte {
			return rawBundle(t, manifestJSON(t, entry(KindSidecarFile, "a/./b", small)), [][]byte{encodeMember(t, small)})
		}},
		{name: "backslash_name", want: ErrBadMemberName, bundle: func(t testing.TB) []byte {
			return rawBundle(t, manifestJSON(t, entry(KindSidecarFile, `a\..\b`, small)), [][]byte{encodeMember(t, small)})
		}},
		{name: "member_count_exceeded", want: ErrTooManyMembers, lim: func(l *Limits) { l.MaxMembers = 2 }, bundle: func(t testing.TB) []byte {
			es := []MemberEntry{entry(KindSidecarFile, "a", small), entry(KindSidecarFile, "b", small), entry(KindSidecarFile, "c", small)}
			frames := [][]byte{encodeMember(t, small), encodeMember(t, small), encodeMember(t, small)}
			return rawBundle(t, manifestJSON(t, es...), frames)
		}},
		{name: "unknown_member_kind", want: ErrUnknownMemberKind, bundle: func(t testing.TB) []byte {
			return rawBundle(t, manifestJSON(t, entry("executable", "", small)), [][]byte{encodeMember(t, small)})
		}},
		{name: "named_singleton", want: ErrBadMemberName, bundle: func(t testing.TB) []byte {
			return rawBundle(t, manifestJSON(t, entry(KindInstance, "../../x", small)), [][]byte{encodeMember(t, small)})
		}},
		{name: "hash_mismatch", want: ErrHashMismatch, bundle: func(t testing.TB) []byte {
			e := entry(KindInstance, "", small)
			e.SHA256 = strings.Repeat("0", 64)
			return rawBundle(t, manifestJSON(t, e), [][]byte{encodeMember(t, small)})
		}},
		{name: "size_mismatch_short", want: ErrSizeMismatch, bundle: func(t testing.TB) []byte {
			e := entry(KindInstance, "", small)
			e.Size = 99
			return rawBundle(t, manifestJSON(t, e), [][]byte{encodeMember(t, small)})
		}},
		{name: "trailing_data", want: ErrTrailingData, bundle: func(t testing.TB) []byte {
			b := rawBundle(t, manifestJSON(t, entry(KindInstance, "", small)), [][]byte{encodeMember(t, small)})
			return append(b, 'x')
		}},
		{name: "bad_magic", want: ErrBadMagic, bundle: func(t testing.TB) []byte { return []byte("NOTABUNDLE-----") }},
		{name: "oversize_chunk", want: ErrBadFrame, bundle: func(t testing.TB) []byte {
			bad := []byte{0x7f, 0xff, 0xff, 0xff, 1, 2, 3}
			return rawBundle(t, manifestJSON(t, entry(KindInstance, "", small)), [][]byte{bad})
		}},
		{name: "truncated_member", want: ErrBadFrame, bundle: func(t testing.TB) []byte {
			m := encodeMember(t, small)
			return rawBundle(t, manifestJSON(t, entry(KindInstance, "", small)), [][]byte{m[:len(m)-6]})
		}},
	}
}

func TestExtract_should_RejectEveryCorpusCaseWithoutWritingOutsideRoot(t *testing.T) {
	t.Parallel()
	for _, tc := range corpus() {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			parent := t.TempDir()
			outside := filepath.Join(parent, "outside")
			require.NoError(t, os.Mkdir(outside, 0o700))
			area := filepath.Join(parent, "area")
			require.NoError(t, os.Mkdir(area, 0o700))
			lim := DefaultLimits()
			if tc.lim != nil {
				tc.lim(&lim)
			}
			lim.MaxMemberBytes = 1 << 20
			dest := filepath.Join(area, "ssq-ext")
			_, err := Extract(bytes.NewReader(tc.bundle(t)), dest, lim)
			require.ErrorIs(t, err, tc.want)
			require.NoDirExists(t, dest)
			assertEmptyDir(t, area)
			assertEmptyDir(t, outside)
		})
	}
}

func assertEmptyDir(t *testing.T, dir string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	require.Empty(t, entries, "no file may be left in %s", dir)
}

func TestCreateExclusive_should_RefuseSymlinkedParent_When_PathIsPlanted(t *testing.T) {
	t.Parallel()
	tmp := t.TempDir()
	outside := t.TempDir()
	require.NoError(t, os.Symlink(outside, filepath.Join(tmp, "sub")))
	root, err := os.OpenRoot(tmp)
	require.NoError(t, err)
	t.Cleanup(func() { _ = root.Close() })
	_, err = createExclusive(root, filepath.Join("sub", "x"))
	require.ErrorIs(t, err, ErrUnsafePath)
	assertEmptyDir(t, outside)
}

func TestCreateExclusive_should_RefuseHardlinkedAndExistingFile_When_NamePlanted(t *testing.T) {
	t.Parallel()
	tmp := t.TempDir()
	outside := t.TempDir()
	victim := filepath.Join(outside, "victim")
	require.NoError(t, os.WriteFile(victim, []byte("keep"), 0o600))
	require.NoError(t, os.Link(victim, filepath.Join(tmp, "linked")))
	root, err := os.OpenRoot(tmp)
	require.NoError(t, err)
	t.Cleanup(func() { _ = root.Close() })
	_, err = createExclusive(root, "linked")
	require.ErrorIs(t, err, ErrUnsafePath)
	got, err := os.ReadFile(victim)
	require.NoError(t, err)
	require.Equal(t, "keep", string(got))

	require.NoError(t, os.Symlink(victim, filepath.Join(tmp, "symlinked")))
	_, err = createExclusive(root, "symlinked")
	require.ErrorIs(t, err, ErrUnsafePath)
	got, err = os.ReadFile(victim)
	require.NoError(t, err)
	require.Equal(t, "keep", string(got))
}

func TestValidateSidecarName_should_RejectWeakenedRule_When_TraversalIsLocalCheckOnly(t *testing.T) {
	t.Parallel()
	for _, n := range []string{"..", "../a", "a/../../b", "/abs", "a//b", "a/b/c/d/e/f", "x\x00y", "tab\tname", strings.Repeat("n", 300)} {
		require.Error(t, validateSidecarName(n), "%q", n)
	}
	for _, n := range []string{"a", "subagents/a1.jsonl", "a/b/c"} {
		require.NoError(t, validateSidecarName(n), "%q", n)
	}
}
