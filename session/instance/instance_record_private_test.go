package instance

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/executor/safeexec"
)

// probeBuild compiles src as a package outside session/instance (a virtual file added through
// go build's -overlay) and returns the compiler output and whether the build succeeded.
func probeBuild(t *testing.T, src string) (string, bool) {
	t.Helper()
	goBin, err := exec.LookPath("go")
	if err != nil {
		t.Skip("go tool not available (sandboxed run)")
	}
	_, thisFile, _, _ := runtime.Caller(0)
	root := filepath.Clean(filepath.Join(filepath.Dir(thisFile), "..", ".."))
	// A Bazel runfiles tree has no module to build against, even where `go` is on PATH.
	if _, err := os.Stat(filepath.Join(root, "go.mod")); err != nil && os.Getenv("TEST_SRCDIR") != "" {
		t.Skip("no module root (Bazel runfiles)")
	}
	tmp := t.TempDir()
	probe := filepath.Join(tmp, "probe.go")
	require.NoError(t, os.WriteFile(probe, []byte(src), 0o644))
	overlay := filepath.Join(tmp, "overlay.json")
	body, err := json.Marshal(map[string]map[string]string{"Replace": {filepath.Join(root, "session", "lockprobe", "probe.go"): probe}})
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(overlay, body, 0o644))

	cmd := safeexec.CommandContext(context.Background(), goBin, "build", "-o", os.DevNull, "-overlay", overlay, "./session/lockprobe")
	cmd.Dir = root
	out, runErr := cmd.CombinedOutput()
	return string(out), runErr == nil
}

const probeHeader = `package lockprobe

import (
	"sync"

	"github.com/tstapler/stapler-squad/session/instance"
)

var inst *instance.Instance
var _ sync.Locker
`

// The lock, the snapshot and the embedded record must be unreachable from outside session/instance
// while the promoted data fields stay usable. Each probe is its own build so one compiler error
// cannot hide another. The probes need the go tool and the module tree, so they skip under Bazel;
// the native `go test` CI jobs run them for real. The shape test in
// instance_record_shape_test.go needs no tool and runs everywhere.
func TestInstanceRecord_should_KeepTheLockPrivate_When_UsedFromAnotherPackage(t *testing.T) {
	t.Parallel()

	t.Run("promoted data fields compile", func(t *testing.T) {
		t.Parallel()
		out, ok := probeBuild(t, probeHeader+"\nfunc _() string { return inst.Title }\n")
		require.True(t, ok, "control probe must build, got:\n%s", out)
	})

	failing := []struct{ name, body, want string }{
		{"lock method", "func _() { inst.mu().Lock() }", "cannot refer to unexported method mu"},
		{"embedded record", "func _() { _ = inst.rec }", "cannot refer to unexported field rec"},
		{"private core", "func _() { _ = inst.core }", "cannot refer to unexported field core"},
		{"data block", "func _() { _ = inst.data }", "cannot refer to unexported field data"},
		{"snapshot pointer", "func _() { _ = inst.snapshot() }", "inst.snapshot undefined"},
		{"sync.Locker", "var _ sync.Locker = inst", "Locker"},
		{"record package", "import _ \"github.com/tstapler/stapler-squad/session/instance/internal/record\"", "use of internal package"},
	}
	for _, tc := range failing {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			src := probeHeader + "\n" + tc.body + "\n"
			if strings.HasPrefix(tc.body, "import") {
				src = strings.Replace(probeHeader, "var inst", tc.body+"\n\nvar inst", 1)
			}
			out, ok := probeBuild(t, src)
			require.False(t, ok, "%s must not compile from outside the package, but the build succeeded", tc.name)
			require.Contains(t, out, tc.want, "the probe failed for a different reason than the private lock")
		})
	}
}
