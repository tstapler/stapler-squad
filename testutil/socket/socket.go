// Package socket provides test helpers for AF_UNIX socket paths. It is
// intentionally dependency-free (no import of the session package tree) so
// it can be imported from test files anywhere, including packages that
// session itself depends on, without creating an import cycle.
package socket

import (
	"os"
	"testing"
)

// ShortTempSocketDir returns a short-lived temp directory suitable for
// unix-domain-socket paths, which are limited to 104 bytes on macOS and 108 on
// Linux (sockaddr_un.sun_path). It is made under /tmp, ignoring TMPDIR and
// t.TempDir()'s test-name paths, either of which can exceed that limit.
func ShortTempSocketDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "ssq-appr-")
	if err != nil { // no usable /tmp (Windows): fall back to TMPDIR
		dir, err = os.MkdirTemp("", "ssq-appr-")
	}
	if err != nil {
		t.Fatalf("os.MkdirTemp() error: %v", err)
	}
	t.Cleanup(func() {
		_ = os.RemoveAll(dir)
	})
	return dir
}
