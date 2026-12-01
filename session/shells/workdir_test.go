package shells

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type pathHost struct {
	fakeHost
	path, workingDir string
}

func (h pathHost) Path() string       { return h.path }
func (h pathHost) WorkingDir() string { return h.workingDir }

func TestWorkingDirFor_ShouldStayInsideTheSessionWorkspace(t *testing.T) {
	t.Parallel()
	base, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	ws := filepath.Join(base, "repo")
	for _, d := range []string{"repo/sub", "repo-other", "outside"} {
		require.NoError(t, os.MkdirAll(filepath.Join(base, d), 0o750))
	}
	require.NoError(t, os.Symlink(filepath.Join(base, "outside"), filepath.Join(ws, "link")))

	in := func(path, workingDir, requested string) string {
		var s State
		return s.View(pathHost{path: path, workingDir: workingDir}).workingDirFor(requested)
	}
	assert.Equal(t, filepath.Join(ws, "sub"), in(ws, "", filepath.Join(ws, "sub")))
	assert.Equal(t, ws, in(ws, "", ""))
	assert.Equal(t, filepath.Join(ws, "sub"), in(ws, "sub", ""), "the session's relative subdirectory")
	assert.Equal(t, ws, in(ws, "", filepath.Join(base, "repo-other")), "sibling sharing a name prefix")
	assert.Equal(t, ws, in(ws, "", ws+"/../outside"))
	assert.Equal(t, ws, in(ws, "", filepath.Join(ws, "link")), "link leaving the workspace")
	assert.Equal(t, ws, in(ws, "", filepath.Join(ws, "missing")))
	assert.Empty(t, in("", "", filepath.Join(base, "outside")), "no workspace to be inside")
}
