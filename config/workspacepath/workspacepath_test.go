package workspacepath

import (
	"os"
	"path/filepath"
	"testing"
)

// TestHashWorkspaceID_GoldenValue guards the sha256[:8] hex-truncation scheme
// staying byte-identical across the extraction from config/config.go — a
// changed hash scheme would orphan every existing
// ~/.stapler-squad/workspaces/<hash>/ directory on disk. Value computed from
// the pre-extraction inline logic (sha256.Sum256([]byte(workDir))[:8], hex).
func TestHashWorkspaceID_GoldenValue(t *testing.T) {
	const want = "8d9ab087c69093fa" // sha256("/some/known/path")[:8], hex
	got := HashWorkspaceID("/some/known/path")
	if got != want {
		t.Errorf("HashWorkspaceID(%q) = %q, want %q (hash scheme must stay byte-identical)", "/some/known/path", got, want)
	}
}

func TestIsWithinStateDir(t *testing.T) {
	baseDir := "/Users/tstapler/.stapler-squad"

	cases := []struct {
		name    string
		workDir string
		want    bool
	}{
		{"worktree inside state dir", "/Users/tstapler/.stapler-squad/workspaces/6eb0b580fa0331d5/worktrees/x", true},
		{"state dir itself", baseDir, true},
		{"normal project directory", "/Users/tstapler", false},
		{"sibling dir sharing a string prefix", "/Users/tstapler/.stapler-squad-backup", false},
		{"empty workDir", "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := IsWithinStateDir(tc.workDir, baseDir); got != tc.want {
				t.Errorf("IsWithinStateDir(%q, %q) = %v, want %v", tc.workDir, baseDir, got, tc.want)
			}
		})
	}
}

func TestPreferredWorkspaceDir(t *testing.T) {
	t.Run("no preference file", func(t *testing.T) {
		baseDir := t.TempDir()
		if _, ok := PreferredWorkspaceDir(baseDir); ok {
			t.Error("expected no preferred workspace dir when no preference file exists")
		}
	})

	t.Run("valid preference file", func(t *testing.T) {
		baseDir := t.TempDir()
		prefDir := filepath.Join(baseDir, "workspaces", "abc123")
		if err := os.MkdirAll(prefDir, 0755); err != nil {
			t.Fatalf("MkdirAll: %v", err)
		}
		if err := os.WriteFile(PreferredWorkspaceFile(baseDir), []byte(prefDir), 0644); err != nil {
			t.Fatalf("WriteFile: %v", err)
		}
		got, ok := PreferredWorkspaceDir(baseDir)
		if !ok || got != prefDir {
			t.Errorf("PreferredWorkspaceDir() = (%q, %v), want (%q, true)", got, ok, prefDir)
		}
	})

	t.Run("preference file points outside baseDir", func(t *testing.T) {
		baseDir := t.TempDir()
		outside := t.TempDir()
		if err := os.WriteFile(PreferredWorkspaceFile(baseDir), []byte(outside), 0644); err != nil {
			t.Fatalf("WriteFile: %v", err)
		}
		if _, ok := PreferredWorkspaceDir(baseDir); ok {
			t.Error("expected fallthrough when preference file escapes baseDir")
		}
	})

	t.Run("preference file points at a directory that no longer exists", func(t *testing.T) {
		baseDir := t.TempDir()
		gone := filepath.Join(baseDir, "workspaces", "deleted")
		if err := os.WriteFile(PreferredWorkspaceFile(baseDir), []byte(gone), 0644); err != nil {
			t.Fatalf("WriteFile: %v", err)
		}
		if _, ok := PreferredWorkspaceDir(baseDir); ok {
			t.Error("expected fallthrough when preferred dir doesn't exist on disk")
		}
	})
}

func TestWorkspaceModeEnabled_ExactStringMatch(t *testing.T) {
	cases := []struct {
		envVal string
		want   bool
	}{
		{"true", true},
		{"TRUE", false},
		{"1", false},
		{"", false},
	}
	for _, tc := range cases {
		t.Run(tc.envVal, func(t *testing.T) {
			t.Setenv("STAPLER_SQUAD_WORKSPACE_MODE", tc.envVal)
			if got := WorkspaceModeEnabled(); got != tc.want {
				t.Errorf("WorkspaceModeEnabled() with env=%q = %v, want %v", tc.envVal, got, tc.want)
			}
		})
	}
}

func TestIsTestMode_ShouldOnlyMatchTheGoTestBinary(t *testing.T) {
	saved := os.Args
	t.Cleanup(func() { os.Args = saved })
	t.Setenv("TEST_TMPDIR", "")
	t.Setenv("TEST_SRCDIR", "")

	cases := []struct {
		args []string
		want bool
	}{
		{[]string{"/tmp/go-build1/b001/config.test", "-test.v"}, true},
		{[]string{"/tmp/x/config.test"}, true},
		{[]string{`C:\x\config.test.exe`}, true},
		{[]string{"/usr/bin/stapler-squad", "-test.timeout=10m"}, true},
		{[]string{"/usr/bin/stapler-squad", "serve", "--profile", "--bench-mode"}, false},
		{[]string{"/usr/bin/stapler-squad", "--dir", "/srv/app.testing/data"}, false},
		{[]string{"/usr/bin/stapler-squad", "--name", "my.test-session"}, false},
	}
	for _, tc := range cases {
		os.Args = tc.args
		if got := IsTestMode(); got != tc.want {
			t.Errorf("IsTestMode() with argv %q = %v, want %v", tc.args, got, tc.want)
		}
	}
}

func TestIsTestMode_ShouldDetectBazelTest_WhenArgvHasNoDotTest(t *testing.T) {
	saved := os.Args
	t.Cleanup(func() { os.Args = saved })
	os.Args = []string{"/runfiles/config_test"}

	t.Setenv("TEST_TMPDIR", "")
	t.Setenv("TEST_SRCDIR", "")
	if IsTestMode() {
		t.Fatal("IsTestMode() = true for a plain binary without Bazel test env")
	}
	t.Setenv("TEST_TMPDIR", "/tmp/x")
	t.Setenv("TEST_SRCDIR", "/tmp/y")
	if !IsTestMode() {
		t.Fatal("IsTestMode() = false under Bazel's TEST_TMPDIR/TEST_SRCDIR")
	}
}

// A preference is judged by where it really leads, so a link swapped in under the
// state directory after a switch does not redirect the next boot.
func TestPreferredWorkspaceDir_ShouldRefuseALinkLeadingOutOfTheStateDir(t *testing.T) {
	baseDir := t.TempDir()
	outside := t.TempDir()
	link := filepath.Join(baseDir, "workspaces-link")
	if err := os.Symlink(outside, link); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(PreferredWorkspaceFile(baseDir), []byte(link), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, ok := PreferredWorkspaceDir(baseDir); ok {
		t.Errorf("PreferredWorkspaceDir = %q, want it refused", got)
	}

	inside := filepath.Join(baseDir, "ws")
	if err := os.Mkdir(inside, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(PreferredWorkspaceFile(baseDir), []byte(inside), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, ok := PreferredWorkspaceDir(baseDir); !ok || got != inside {
		t.Errorf("PreferredWorkspaceDir = %q, %v; want %q", got, ok, inside)
	}
}
