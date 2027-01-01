package socket

import (
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Not parallel: t.Setenv changes TMPDIR.
func TestShortTempSocketDir_should_BeBindable_When_TMPDIRIsLong(t *testing.T) {
	long := filepath.Join(t.TempDir(), strings.Repeat("d", 120))
	if err := os.MkdirAll(long, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TMPDIR", long)

	l, err := net.Listen("unix", filepath.Join(ShortTempSocketDir(t), "hook.sock"))
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	_ = l.Close()
}
