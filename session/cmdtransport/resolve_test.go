package cmdtransport

import (
	"errors"
	"io/fs"
	"os/exec"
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
	assert.Equal(t, "/bin/sh", got)
}
