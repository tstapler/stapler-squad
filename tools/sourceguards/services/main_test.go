// Package servicesguards holds the guards that read other packages' sources. They live outside
// server/services so that editing one of those sources does not rerun services_test.
package servicesguards

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// The guards name files relative to server/services, so run them from there.
func TestMain(m *testing.M) {
	if err := chdirToServices(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Exit(m.Run())
}

func chdirToServices() error {
	dir, err := os.Getwd()
	if err != nil {
		return err
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return os.Chdir(filepath.Join(dir, "server", "services"))
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return fmt.Errorf("go.mod not found above the test directory")
		}
		dir = parent
	}
}
