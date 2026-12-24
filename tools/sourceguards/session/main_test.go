// Package sessionguards holds the guards that read other packages' sources. They live outside
// session so that editing one of those sources does not rerun session_test.
package sessionguards

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// The guards name files relative to session, so run them from there.
func TestMain(m *testing.M) {
	if err := chdirToSession(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Exit(m.Run())
}

func chdirToSession() error {
	dir, err := os.Getwd()
	if err != nil {
		return err
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return os.Chdir(filepath.Join(dir, "session"))
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return fmt.Errorf("go.mod not found above the test directory")
		}
		dir = parent
	}
}
