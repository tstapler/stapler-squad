package cmdtransport

import (
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type fakeInfo struct{ mode fs.FileMode }

func (f fakeInfo) Name() string       { return "x" }
func (f fakeInfo) Size() int64        { return 0 }
func (f fakeInfo) Mode() fs.FileMode  { return f.mode }
func (f fakeInfo) ModTime() time.Time { return time.Time{} }
func (f fakeInfo) IsDir() bool        { return f.mode.IsDir() }
func (f fakeInfo) Sys() any           { return nil }

func resolverWith(lookup string, lookErr error, mode fs.FileMode) Resolver {
	return Resolver{
		LookPath: func(string) (string, error) { return lookup, lookErr },
		Stat:     func(string) (fs.FileInfo, error) { return fakeInfo{mode}, nil },
	}
}

func TestResolve_should_ReturnAbsolutePath_When_BareNameFoundByInjectedLookup(t *testing.T) {
	t.Parallel()
	got, err := resolverWith("/opt/bin/<wrapper>", nil, 0o755).Resolve("<wrapper>")
	require.NoError(t, err)
	assert.Equal(t, "/opt/bin/<wrapper>", got)

	got, err = resolverWith("", errors.New("must not look up"), 0o755).Resolve("/opt/bin/w")
	require.NoError(t, err, "an absolute argv0 skips the PATH lookup")
	assert.Equal(t, "/opt/bin/w", got)
}

func TestResolve_should_Reject_When_WritableNonExecutableIrregularRelativeOrMissing(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		r    Resolver
		in   string
		want string
	}{
		{"world-writable", resolverWith("/opt/w", nil, 0o757), "w", "writable"},
		{"group-writable", resolverWith("/opt/w", nil, 0o775), "w", "writable"},
		{"not executable", resolverWith("/opt/w", nil, 0o644), "w", "not executable"},
		{"directory", resolverWith("/opt/w", nil, fs.ModeDir|0o755), "w", "not a regular file"},
		{"ErrDot", resolverWith("w", exec.ErrDot, 0o755), "w", "working directory"},
		{"relative result", resolverWith("bin/w", nil, 0o755), "w", "relative path"},
		{"not found", resolverWith("", exec.ErrNotFound, 0o755), "w", "not found"},
		{"empty", resolverWith("", nil, 0o755), "", "empty"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := tc.r.Resolve(tc.in)
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.want)
		})
	}
}

func TestResolve_should_ReturnStatError_When_StatFails(t *testing.T) {
	t.Parallel()
	r := Resolver{
		LookPath: func(string) (string, error) { return "/opt/w", nil },
		Stat:     func(string) (fs.FileInfo, error) { return nil, fs.ErrNotExist },
	}
	_, err := r.Resolve("w")
	assert.ErrorIs(t, err, fs.ErrNotExist)
}

func TestAllowedEnv_should_IncludeBasePassthroughAndTermOnlyWhenAsked_When_Built(t *testing.T) {
	t.Parallel()
	parent := map[string]string{"PATH": "/bin", "HOME": "/h", "USER": "u", "LANG": "C", "TERM": "xterm", "TOKEN": "s", "SECRET": "no", "HTTPS_PROXY": "p"}
	get := func(k string) (string, bool) { v, ok := parent[k]; return v, ok }

	env, err := AllowedEnv(get, EnvOptions{Passthrough: []string{"HTTPS_PROXY", "MISSING", "PATH"}})
	require.NoError(t, err)
	assert.Equal(t, []string{"PATH=/bin", "HOME=/h", "USER=u", "LANG=C", "HTTPS_PROXY=p"}, env)

	env, err = AllowedEnv(get, EnvOptions{IncludeTerm: true})
	require.NoError(t, err)
	assert.Contains(t, env, "TERM=xterm")

	_, err = AllowedEnv(get, EnvOptions{Passthrough: []string{"A=b"}})
	assert.Error(t, err)
}

func TestResolveBinary_should_AcceptRealSystemShell_When_AbsolutePathGiven(t *testing.T) {
	t.Parallel()
	got, err := ResolveBinary("/bin/sh")
	require.NoError(t, err)
	want, err := filepath.EvalSymlinks("/bin/sh") // /bin/sh is a symlink to dash on Debian-family runners
	require.NoError(t, err)
	assert.Equal(t, want, got)
}

// writeBinary creates an executable file in a fresh owner-only directory and returns both paths.
func writeBinary(t *testing.T) (dir, bin string) {
	t.Helper()
	dir = t.TempDir()
	bin = filepath.Join(dir, "wrapper")
	require.NoError(t, os.WriteFile(bin, []byte("#!/bin/sh\n"), 0o700))
	require.NoError(t, os.Chmod(dir, 0o755))
	return dir, bin
}

func realResolver() Resolver { return DefaultResolver }

func TestResolve_should_RejectWorldWritableParentButAcceptGroupWritable_When_Vetting(t *testing.T) {
	t.Parallel()
	dir, bin := writeBinary(t)
	require.NoError(t, os.Chmod(dir, 0o757))
	_, err := realResolver().Resolve(bin)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "directory")
	assert.Contains(t, err.Error(), "writable")

	require.NoError(t, os.Chmod(dir, 0o775))
	_, err = realResolver().Resolve(bin)
	assert.NoError(t, err, "a user:admin 775 directory (Homebrew bin) is accepted")
}

func TestResolve_should_WrapErrBinaryNotFound_When_AbsolutePathIsMissing(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	for _, p := range []string{filepath.Join(dir, "absent"), filepath.Join(dir, "nodir", "w")} {
		_, err := realResolver().Resolve(p)
		assert.ErrorIs(t, err, ErrBinaryNotFound, p)
	}
}

func TestResolve_should_Reject_When_OwnerIsNeitherCurrentUserNorRoot(t *testing.T) {
	t.Parallel()
	_, bin := writeBinary(t)
	stranger := func(fs.FileInfo) (uint32, bool) { return 4242, true }
	r := DefaultResolver
	r.Owner, r.Uid = stranger, func() int { return 1000 }

	_, err := r.Resolve(bin)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "owned by uid 4242")

	r.Owner = func(fs.FileInfo) (uint32, bool) { return 0, true }
	_, err = r.Resolve(bin)
	assert.NoError(t, err, "root-owned is accepted")
	r.Owner = func(fs.FileInfo) (uint32, bool) { return 1000, true }
	_, err = r.Resolve(bin)
	assert.NoError(t, err, "owned by the current user is accepted")
}

func TestResolve_should_ReturnSymlinkTarget_When_PathIsASafeSymlink(t *testing.T) {
	t.Parallel()
	_, bin := writeBinary(t)
	linkDir := t.TempDir()
	link := filepath.Join(linkDir, "alias")
	require.NoError(t, os.Symlink(bin, link))
	want, err := filepath.EvalSymlinks(bin)
	require.NoError(t, err)

	got, err := realResolver().Resolve(link)

	require.NoError(t, err)
	assert.Equal(t, want, got, "the vetted real path is what gets executed")
}

func TestResolve_should_Reject_When_SymlinkLivesInWritableDirectoryOrTargetsOne(t *testing.T) {
	t.Parallel()
	_, bin := writeBinary(t)

	linkDir := t.TempDir()
	require.NoError(t, os.Symlink(bin, filepath.Join(linkDir, "alias")))
	require.NoError(t, os.Chmod(linkDir, 0o757))
	_, err := realResolver().Resolve(filepath.Join(linkDir, "alias"))
	require.Error(t, err, "whoever can write the link's directory can repoint it")

	badDir, badBin := writeBinary(t)
	require.NoError(t, os.Chmod(badDir, 0o757))
	safeLinkDir := t.TempDir()
	require.NoError(t, os.Symlink(badBin, filepath.Join(safeLinkDir, "alias")))
	_, err = realResolver().Resolve(filepath.Join(safeLinkDir, "alias"))
	require.Error(t, err, "the link's real target directory is vetted too")
}

func TestResolve_should_WrapErrBinaryNotFound_When_PathHasNoSuchFile(t *testing.T) {
	t.Parallel()
	_, err := resolverWith("", exec.ErrNotFound, 0o755).Resolve("w")
	assert.ErrorIs(t, err, ErrBinaryNotFound)
}
