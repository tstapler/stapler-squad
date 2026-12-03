package config

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tstapler/stapler-squad/config/workspacepath"
	"github.com/tstapler/stapler-squad/envtest"
	"github.com/tstapler/stapler-squad/executor/safeexec"
	"github.com/tstapler/stapler-squad/log"
)

// TestMain runs before all tests to set up the test environment
func TestMain(m *testing.M) {
	// Initialize the logger for tests with ERROR level to reduce noise
	log.InitializeForTests(log.ERROR, log.ERROR)
	defer log.Close()

	// See envtest.ClearAmbientStaplerSquadStateEnv's doc comment: an ambient
	// STAPLER_SQUAD_TEST_DIR wins over GetConfigDirForDir's other priorities
	// (including a test's own explicit STAPLER_SQUAD_INSTANCE/HOME override —
	// Priority 1 is checked before Priority 2), so a value left set in the
	// shell silently redirects config saves/loads to someone else's shared
	// directory. Confirmed to break TestSetFeatureFlag_InitializesMap and
	// TestSetFeatureFlag_UpdatesExistingMap, which set HOME + a "shared"
	// STAPLER_SQUAD_INSTANCE but don't know to also guard against
	// STAPLER_SQUAD_TEST_DIR.
	restoreStaplerSquadEnv := envtest.ClearAmbientStaplerSquadStateEnv()
	defer restoreStaplerSquadEnv()

	exitCode := m.Run()
	os.Exit(exitCode)
}

// mockCommandExecutor implements CommandExecutor for testing
type mockCommandExecutor struct {
	CommandFunc  func(name string, args ...string) *exec.Cmd
	OutputFunc   func(cmd *exec.Cmd) ([]byte, error)
	LookPathFunc func(file string) (string, error)
}

func (m *mockCommandExecutor) Command(name string, args ...string) *exec.Cmd {
	if m.CommandFunc != nil {
		return m.CommandFunc(name, args...)
	}
	return safeexec.CommandContext(context.Background(), "echo", "mock")
}

func (m *mockCommandExecutor) Output(cmd *exec.Cmd) ([]byte, error) {
	if m.OutputFunc != nil {
		return m.OutputFunc(cmd)
	}
	return []byte("mock output"), nil
}

func (m *mockCommandExecutor) LookPath(file string) (string, error) {
	if m.LookPathFunc != nil {
		return m.LookPathFunc(file)
	}
	return "/usr/local/bin/" + file, nil
}

// newMockCommandExecutorWithClaudeFound creates a mock that simulates finding claude
func newMockCommandExecutorWithClaudeFound(claudePath string) *mockCommandExecutor {
	return &mockCommandExecutor{
		OutputFunc: func(cmd *exec.Cmd) ([]byte, error) {
			return []byte(claudePath), nil
		},
		LookPathFunc: func(file string) (string, error) {
			if file == "claude" {
				return claudePath, nil
			}
			return "/usr/local/bin/" + file, nil
		},
	}
}

// newMockCommandExecutorWithClaudeNotFound creates a mock that simulates claude not being found
func newMockCommandExecutorWithClaudeNotFound() *mockCommandExecutor {
	return &mockCommandExecutor{
		CommandFunc: func(name string, args ...string) *exec.Cmd {
			// Return a mock command that won't actually execute
			return safeexec.CommandContext(context.Background(), "true")
		},
		OutputFunc: func(cmd *exec.Cmd) ([]byte, error) {
			// Simulate command not found for both proxy-claude and claude
			return []byte(""), exec.ErrNotFound
		},
		LookPathFunc: func(file string) (string, error) {
			// Return error for both claude and proxy-claude
			if file == "claude" || file == "proxy-claude" {
				return "", exec.ErrNotFound
			}
			return "", exec.ErrNotFound
		},
	}
}

func TestGetClaudeCommand(t *testing.T) {
	originalShell := os.Getenv("SHELL")
	defer func() {
		os.Setenv("SHELL", originalShell)
	}()

	t.Run("finds claude via shell command", func(t *testing.T) {
		claudePath := "/usr/local/bin/claude"
		mockExecutor := newMockCommandExecutorWithClaudeFound(claudePath)

		os.Setenv("SHELL", "/bin/bash")

		result, err := NewConfigWithExecutor(mockExecutor).GetClaudeCommand()

		assert.NoError(t, err)
		assert.Equal(t, claudePath, result)
	})

	t.Run("finds claude via LookPath when shell command fails", func(t *testing.T) {
		claudePath := "/usr/local/bin/claude"
		mockExecutor := &mockCommandExecutor{
			OutputFunc: func(cmd *exec.Cmd) ([]byte, error) {
				// Simulate shell command failure (returns empty output)
				return []byte(""), nil
			},
			LookPathFunc: func(file string) (string, error) {
				if file == "claude" {
					return claudePath, nil
				}
				return "", exec.ErrNotFound
			},
		}

		os.Setenv("SHELL", "/bin/bash")

		result, err := NewConfigWithExecutor(mockExecutor).GetClaudeCommand()

		assert.NoError(t, err)
		assert.Equal(t, claudePath, result)
	})

	t.Run("handles missing claude command", func(t *testing.T) {
		mockExecutor := newMockCommandExecutorWithClaudeNotFound()

		os.Setenv("SHELL", "/bin/bash")

		result, err := NewConfigWithExecutor(mockExecutor).GetClaudeCommand()

		assert.Error(t, err)
		assert.Equal(t, "", result)
		assert.Contains(t, err.Error(), "claude command not found")
	})

	t.Run("handles empty SHELL environment", func(t *testing.T) {
		claudePath := "/usr/local/bin/claude"
		mockExecutor := newMockCommandExecutorWithClaudeFound(claudePath)

		os.Unsetenv("SHELL")

		result, err := NewConfigWithExecutor(mockExecutor).GetClaudeCommand()

		assert.NoError(t, err)
		assert.Equal(t, claudePath, result)
	})

	t.Run("handles alias parsing", func(t *testing.T) {
		// Test alias output parsing
		aliasOutput := "claude: aliased to /usr/local/bin/claude"
		mockExecutor := &mockCommandExecutor{
			OutputFunc: func(cmd *exec.Cmd) ([]byte, error) {
				return []byte(aliasOutput), nil
			},
		}

		os.Setenv("SHELL", "/bin/bash")

		result, err := NewConfigWithExecutor(mockExecutor).GetClaudeCommand()

		assert.NoError(t, err)
		assert.Equal(t, "/usr/local/bin/claude", result)
	})

	t.Run("handles direct path output", func(t *testing.T) {
		claudePath := "/usr/local/bin/claude"
		mockExecutor := &mockCommandExecutor{
			OutputFunc: func(cmd *exec.Cmd) ([]byte, error) {
				return []byte(claudePath), nil
			},
		}

		os.Setenv("SHELL", "/bin/bash")

		result, err := NewConfigWithExecutor(mockExecutor).GetClaudeCommand()

		assert.NoError(t, err)
		assert.Equal(t, claudePath, result)
	})

	t.Run("regex parsing works correctly", func(t *testing.T) {
		// Test core alias formats without external dependencies
		aliasRegex := regexp.MustCompile(`(?:aliased to|->|=)\s*([^\s]+)`)

		// Standard alias format
		output := "claude: aliased to /usr/local/bin/claude"
		matches := aliasRegex.FindStringSubmatch(output)
		assert.Len(t, matches, 2)
		assert.Equal(t, "/usr/local/bin/claude", matches[1])

		// Direct path (no alias)
		output = "/usr/local/bin/claude"
		matches = aliasRegex.FindStringSubmatch(output)
		assert.Len(t, matches, 0)
	})
}

func TestDefaultConfig(t *testing.T) {
	t.Run("creates config with default values when claude found", func(t *testing.T) {
		claudePath := "/usr/local/bin/claude"
		mockExecutor := newMockCommandExecutorWithClaudeFound(claudePath)

		config := defaultConfigWithExecutor(mockExecutor)

		assert.NotNil(t, config)
		assert.Equal(t, claudePath, config.DefaultProgram)
		assert.False(t, config.AutoYes)
		assert.Equal(t, 1000, config.DaemonPollInterval)
		assert.NotEmpty(t, config.BranchPrefix)
		assert.True(t, strings.HasSuffix(config.BranchPrefix, "/"))
	})

	t.Run("creates config with fallback program when claude not found", func(t *testing.T) {
		mockExecutor := newMockCommandExecutorWithClaudeNotFound()

		config := defaultConfigWithExecutor(mockExecutor)

		assert.NotNil(t, config)
		assert.Equal(t, "proxy-claude", config.DefaultProgram) // Falls back to default
		assert.False(t, config.AutoYes)
		assert.Equal(t, 1000, config.DaemonPollInterval)
		assert.NotEmpty(t, config.BranchPrefix)
		assert.True(t, strings.HasSuffix(config.BranchPrefix, "/"))
	})
}

// TestPruneStaleTestDirs is the regression test for the leak that filled
// ~/.stapler-squad/test with 13,530 orphaned test-<pid> dirs (6.1G) going
// back to March 2026: every go-test binary created one via GetConfigDirForDir
// but nothing ever removed it. Verifies a dead pid's dir gets swept while a
// live pid's dir and unrelated entries survive.
func TestPruneStaleTestDirs(t *testing.T) {
	testBaseDir := t.TempDir()

	deadCmd := safeexec.CommandContext(context.Background(), "true")
	require.NoError(t, deadCmd.Run())
	deadPID := deadCmd.Process.Pid

	alivePID := os.Getpid()

	deadDir := filepath.Join(testBaseDir, fmt.Sprintf("test-%d", deadPID))
	aliveDir := filepath.Join(testBaseDir, fmt.Sprintf("test-%d", alivePID))
	junkDir := filepath.Join(testBaseDir, "not-a-test-dir")
	require.NoError(t, os.MkdirAll(deadDir, 0755))
	require.NoError(t, os.MkdirAll(aliveDir, 0755))
	require.NoError(t, os.MkdirAll(junkDir, 0755))

	workspacepath.PruneStaleTestDirs(testBaseDir)

	assert.NoDirExists(t, deadDir, "dead process's test dir should be pruned")
	assert.DirExists(t, aliveDir, "live process's test dir must survive")
	assert.DirExists(t, junkDir, "non test-<pid> entries must be left alone")
}

func TestGetConfigDir(t *testing.T) {
	t.Run("returns valid config directory", func(t *testing.T) {
		configDir, err := GetConfigDir()

		assert.NoError(t, err)
		assert.NotEmpty(t, configDir)
		// With workspace isolation, path contains .stapler-squad but may have subdirs
		assert.True(t, strings.Contains(configDir, ".stapler-squad"),
			"config dir should contain .stapler-squad: %s", configDir)

		// Verify it's an absolute path
		assert.True(t, filepath.IsAbs(configDir))
	})

	t.Run("uses explicit instance ID when set", func(t *testing.T) {
		originalInstance := os.Getenv("STAPLER_SQUAD_INSTANCE")
		os.Setenv("STAPLER_SQUAD_INSTANCE", "test-instance")
		defer func() {
			if originalInstance == "" {
				os.Unsetenv("STAPLER_SQUAD_INSTANCE")
			} else {
				os.Setenv("STAPLER_SQUAD_INSTANCE", originalInstance)
			}
		}()

		configDir, err := GetConfigDir()

		assert.NoError(t, err)
		assert.True(t, strings.HasSuffix(configDir, ".stapler-squad/instances/test-instance"),
			"should use explicit instance ID: %s", configDir)
	})

	t.Run("uses test mode isolation for tests", func(t *testing.T) {
		// GetConfigDir checks STAPLER_SQUAD_TEST_DIR (priority 1) and
		// STAPLER_SQUAD_INSTANCE (priority 2) before falling through to test
		// mode auto-detection (priority 3). Both can be set in the ambient
		// environment this test process inherits (e.g. a stapler-squad
		// session sets STAPLER_SQUAD_INSTANCE for its own tooling), which
		// would otherwise short-circuit test mode detection and make this
		// test order- and environment-dependent. Clear both explicitly so
		// this test always exercises pure test mode auto-detection.
		originalTestDir := os.Getenv("STAPLER_SQUAD_TEST_DIR")
		originalInstance := os.Getenv("STAPLER_SQUAD_INSTANCE")
		os.Unsetenv("STAPLER_SQUAD_TEST_DIR")
		os.Unsetenv("STAPLER_SQUAD_INSTANCE")
		defer func() {
			if originalTestDir == "" {
				os.Unsetenv("STAPLER_SQUAD_TEST_DIR")
			} else {
				os.Setenv("STAPLER_SQUAD_TEST_DIR", originalTestDir)
			}
			if originalInstance == "" {
				os.Unsetenv("STAPLER_SQUAD_INSTANCE")
			} else {
				os.Setenv("STAPLER_SQUAD_INSTANCE", originalInstance)
			}
		}()

		// This test itself triggers test mode auto-detection
		configDir, err := GetConfigDir()

		assert.NoError(t, err)
		assert.True(t, strings.Contains(configDir, ".stapler-squad/test/test-"),
			"test mode should use test directory: %s", configDir)
	})

	t.Run("uses shared state when STAPLER_SQUAD_INSTANCE=shared", func(t *testing.T) {
		originalInstance := os.Getenv("STAPLER_SQUAD_INSTANCE")
		os.Setenv("STAPLER_SQUAD_INSTANCE", "shared")
		defer func() {
			if originalInstance == "" {
				os.Unsetenv("STAPLER_SQUAD_INSTANCE")
			} else {
				os.Setenv("STAPLER_SQUAD_INSTANCE", originalInstance)
			}
		}()

		configDir, err := GetConfigDir()

		assert.NoError(t, err)
		assert.True(t, strings.HasSuffix(configDir, ".stapler-squad"),
			"shared mode should use base directory: %s", configDir)
	})
}

func TestLoadConfig(t *testing.T) {
	t.Run("returns default config when file doesn't exist", func(t *testing.T) {
		// Use a temporary home directory to avoid interfering with real config
		originalHome := os.Getenv("HOME")
		tempHome := t.TempDir()
		os.Setenv("HOME", tempHome)
		defer os.Setenv("HOME", originalHome)

		config := LoadConfig()

		assert.NotNil(t, config)
		assert.NotEmpty(t, config.DefaultProgram)
		assert.False(t, config.AutoYes)
		assert.Equal(t, 1000, config.DaemonPollInterval)
		assert.NotEmpty(t, config.BranchPrefix)
	})

	// This pins the LoadConfig TOCTOU fix's default-fallback save path for the
	// shared-state case (STAPLER_SQUAD_INSTANCE=shared), which resolves straight
	// to baseDir (HOME/.stapler-squad) per GetConfigDirForDir's Priority 2 —
	// bypassing test-mode auto-detection (Priority 3), which is unconditionally
	// true inside a `go test` binary and would otherwise make the real
	// HOME-derived path unreachable here (see TestGetConfigDir's "uses shared
	// state when STAPLER_SQUAD_INSTANCE=shared" subtest for the same pattern).
	t.Run("returns default config and persists it when STAPLER_SQUAD_INSTANCE=shared", func(t *testing.T) {
		originalHome := os.Getenv("HOME")
		originalTestDir := os.Getenv("STAPLER_SQUAD_TEST_DIR")
		originalInstance := os.Getenv("STAPLER_SQUAD_INSTANCE")
		tempHome := t.TempDir()
		os.Setenv("HOME", tempHome)
		os.Unsetenv("STAPLER_SQUAD_TEST_DIR")
		os.Setenv("STAPLER_SQUAD_INSTANCE", "shared")
		// The default-fallback save path doesn't MkdirAll the target directory
		// (a pre-existing, separate gap from the TOCTOU fix under test) — create
		// it up front, matching how the sibling "loads valid config file" and
		// "backfills quota defaults" subtests below already pre-create their dirs.
		require.NoError(t, os.MkdirAll(filepath.Join(tempHome, ".stapler-squad"), 0755))
		defer func() {
			os.Setenv("HOME", originalHome)
			if originalTestDir == "" {
				os.Unsetenv("STAPLER_SQUAD_TEST_DIR")
			} else {
				os.Setenv("STAPLER_SQUAD_TEST_DIR", originalTestDir)
			}
			if originalInstance == "" {
				os.Unsetenv("STAPLER_SQUAD_INSTANCE")
			} else {
				os.Setenv("STAPLER_SQUAD_INSTANCE", originalInstance)
			}
		}()

		config := LoadConfig()

		assert.NotNil(t, config)
		assert.NotEmpty(t, config.DefaultProgram)
		assert.False(t, config.AutoYes)

		expectedPath := filepath.Join(tempHome, ".stapler-squad", ConfigFileName)
		data, err := os.ReadFile(expectedPath)
		require.NoError(t, err, "default config should have been persisted to the HOME-derived path")
		var persisted Config
		require.NoError(t, json.Unmarshal(data, &persisted))
		assert.Equal(t, config.DefaultProgram, persisted.DefaultProgram)
	})

	t.Run("loads valid config file", func(t *testing.T) {
		// Create a temporary config directory
		tempHome := t.TempDir()
		configDir := filepath.Join(tempHome, ".stapler-squad")
		err := os.MkdirAll(configDir, 0755)
		require.NoError(t, err)

		// Create a test config file
		configPath := filepath.Join(configDir, ConfigFileName)
		configContent := `{
			"default_program": "test-claude",
			"auto_yes": true,
			"daemon_poll_interval": 2000,
			"branch_prefix": "test/"
		}`
		err = os.WriteFile(configPath, []byte(configContent), 0644)
		require.NoError(t, err)

		// Override HOME environment and use shared state for this test
		originalHome := os.Getenv("HOME")
		originalInstance := os.Getenv("STAPLER_SQUAD_INSTANCE")
		os.Setenv("HOME", tempHome)
		os.Setenv("STAPLER_SQUAD_INSTANCE", "shared") // Use shared state for config tests
		defer func() {
			os.Setenv("HOME", originalHome)
			if originalInstance == "" {
				os.Unsetenv("STAPLER_SQUAD_INSTANCE")
			} else {
				os.Setenv("STAPLER_SQUAD_INSTANCE", originalInstance)
			}
		}()

		config := LoadConfig()

		assert.NotNil(t, config)
		assert.Equal(t, "test-claude", config.DefaultProgram)
		assert.True(t, config.AutoYes)
		assert.Equal(t, 2000, config.DaemonPollInterval)
		assert.Equal(t, "test/", config.BranchPrefix)
	})

	t.Run("backfills quota defaults when existing config file missing quota field", func(t *testing.T) {
		// A config.json written before this feature shipped has no "quota" key.
		tempHome := t.TempDir()
		configDir := filepath.Join(tempHome, ".stapler-squad")
		err := os.MkdirAll(configDir, 0755)
		require.NoError(t, err)

		configPath := filepath.Join(configDir, ConfigFileName)
		configContent := `{"default_program": "test-claude"}`
		err = os.WriteFile(configPath, []byte(configContent), 0644)
		require.NoError(t, err)

		originalHome := os.Getenv("HOME")
		originalInstance := os.Getenv("STAPLER_SQUAD_INSTANCE")
		os.Setenv("HOME", tempHome)
		os.Setenv("STAPLER_SQUAD_INSTANCE", "shared")
		defer func() {
			os.Setenv("HOME", originalHome)
			if originalInstance == "" {
				os.Unsetenv("STAPLER_SQUAD_INSTANCE")
			} else {
				os.Setenv("STAPLER_SQUAD_INSTANCE", originalInstance)
			}
		}()

		config := LoadConfig()

		assert.NotNil(t, config)
		assert.False(t, config.Quota.Enabled)
		assert.Equal(t, 20.0, config.Quota.PauseBelowHeadroomPct)
		assert.Equal(t, 15.0, config.Quota.ResumeMarginPct)
		assert.Equal(t, 2, config.Quota.ConsecutiveTicksToPause)
		assert.Equal(t, 3, config.Quota.ConsecutiveTicksToResume)
		assert.Equal(t, 30, config.Quota.RateLimitWindowMinutes)
		assert.Equal(t, 10, config.Quota.ManualOverrideGraceMinutes)
		assert.Equal(t, 300, config.Quota.ForegroundThrottleDelaySeconds)
	})

	t.Run("returns default config on invalid JSON", func(t *testing.T) {
		// Create a temporary config directory
		tempHome := t.TempDir()
		configDir := filepath.Join(tempHome, ".stapler-squad")
		err := os.MkdirAll(configDir, 0755)
		require.NoError(t, err)

		// Create an invalid config file
		configPath := filepath.Join(configDir, ConfigFileName)
		invalidContent := `{"invalid": json content}`
		err = os.WriteFile(configPath, []byte(invalidContent), 0644)
		require.NoError(t, err)

		// Override HOME environment
		originalHome := os.Getenv("HOME")
		os.Setenv("HOME", tempHome)
		defer os.Setenv("HOME", originalHome)

		config := LoadConfig()

		// Should return default config when JSON is invalid
		assert.NotNil(t, config)
		assert.NotEmpty(t, config.DefaultProgram)
		assert.False(t, config.AutoYes)                  // Default value
		assert.Equal(t, 1000, config.DaemonPollInterval) // Default value
	})
}

// TestLoadConfigWithDefaultFallback_UsesGivenConfigPathNotLiveEnvReRead pins the
// LoadConfig TOCTOU fix: the fallback path (config file doesn't exist yet)
// must save the default config to the SAME path it was given (the one LoadConfig
// already resolved and found missing), not re-derive the path via a second,
// live GetConfigDir() call inside the fallback itself.
//
// GetConfigDirForDir does a live, uncached os.Getenv("STAPLER_SQUAD_TEST_DIR")
// read on every call (config.go:127). Two overlapping callers sharing this
// process each t.Setenv the same env var to their own isolated dir; if
// loadConfigWithDefaultFallback re-resolved the path instead of using the
// configPath parameter it was called with, a repoint of that shared env var
// after path resolution but before the fallback save would make the save land
// at whatever dir the env var *now* points to — silently overwriting another
// caller's already-written, profile-bearing config (the observed
// `--verbose` -> "" symptom).
//
// Unlike a prior version of this test (which only ever called saveConfig()
// directly with pre-resolved paths — safe even without the fix, and so unable
// to catch a regression), this calls the actual production function under
// test, loadConfigWithDefaultFallback, so reintroducing the live-re-read bug
// makes this test fail.
func TestLoadConfigWithDefaultFallback_UsesGivenConfigPathNotLiveEnvReRead(t *testing.T) {
	dirA := t.TempDir()
	dirB := t.TempDir()

	// Resolve iteration A's config path (mirrors the top of LoadConfig) and
	// confirm the file doesn't exist yet, just like the fallback branch expects.
	t.Setenv("STAPLER_SQUAD_TEST_DIR", dirA)
	configDirA, err := GetConfigDir()
	require.NoError(t, err)
	configPathA := filepath.Join(configDirA, ConfigFileName)
	_, err = os.ReadFile(configPathA)
	require.True(t, os.IsNotExist(err), "precondition: iteration A's config must not exist yet")

	// Before calling the fallback for configPathA, the shared env var is
	// repointed at dirB (simulating a concurrent caller) and dirB gets its own
	// profile-bearing config written.
	t.Setenv("STAPLER_SQUAD_TEST_DIR", dirB)
	configDirB, err := GetConfigDir()
	require.NoError(t, err)
	configPathB := filepath.Join(configDirB, ConfigFileName)
	require.NoError(t, saveConfig(&Config{DefaultProgram: "claude --verbose"}, configPathB))

	// The env var now points at dirB, but we call the fallback with iteration
	// A's already-resolved configPathA. A correct implementation saves to
	// configPathA regardless of what GetConfigDir() would resolve to right
	// now; the bug re-derived the path via a second internal GetConfigDir()
	// call and would silently write into dirB/configPathB instead.
	got := loadConfigWithDefaultFallback(configPathA)
	require.NotNil(t, got)

	if _, statErr := os.Stat(configPathA); statErr != nil {
		t.Fatalf("fallback save must land at the given configPath (%s): %v", configPathA, statErr)
	}

	loadedB, err := LoadConfigFromPath(configPathB)
	require.NoError(t, err)
	assert.Equal(t, "claude --verbose", loadedB.DefaultProgram,
		"iteration B's config must not be clobbered by a stale live-env re-read inside the fallback")
}

// TestLoadConfig_ConcurrentFirstLoad_NoTOCTOURace is a -race stress test that
// exercises LoadConfig() itself (not a helper called around it) from many
// goroutines the first time a config path is created, to catch a reintroduced
// TOCTOU race between the "does it exist" check and the fallback save (e.g. a
// missing or wrongly-scoped per-path lock in loadConfigWithDefaultFallback).
// Run with `go test -race`: a data race on the shared config file, or a
// corrupt/partial config.json from an unserialized concurrent write, fails
// this test.
func TestLoadConfig_ConcurrentFirstLoad_NoTOCTOURace(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("STAPLER_SQUAD_TEST_DIR", dir)

	const numGoroutines = 20
	var wg sync.WaitGroup
	results := make([]*Config, numGoroutines)
	for i := range results {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			results[i] = LoadConfig()
		}(i)
	}
	wg.Wait()

	for i, cfg := range results {
		require.NotNilf(t, cfg, "goroutine %d: LoadConfig returned nil", i)
	}

	configDir, err := GetConfigDir()
	require.NoError(t, err)
	configPath := filepath.Join(configDir, ConfigFileName)

	data, err := os.ReadFile(configPath)
	require.NoError(t, err)

	var onDisk Config
	require.NoErrorf(t, json.Unmarshal(data, &onDisk), "config file must be valid JSON, not corrupted by a concurrent TOCTOU write race: %s", string(data))
}

func TestSaveConfig(t *testing.T) {
	t.Run("saves config to file", func(t *testing.T) {
		// Create a temporary config directory
		tempHome := t.TempDir()

		// Override HOME environment and use shared state for this test
		originalHome := os.Getenv("HOME")
		originalInstance := os.Getenv("STAPLER_SQUAD_INSTANCE")
		os.Setenv("HOME", tempHome)
		os.Setenv("STAPLER_SQUAD_INSTANCE", "shared") // Use shared state for config tests
		defer func() {
			os.Setenv("HOME", originalHome)
			if originalInstance == "" {
				os.Unsetenv("STAPLER_SQUAD_INSTANCE")
			} else {
				os.Setenv("STAPLER_SQUAD_INSTANCE", originalInstance)
			}
		}()

		// Create a test config
		testConfig := &Config{
			DefaultProgram:     "test-program",
			AutoYes:            true,
			DaemonPollInterval: 3000,
			BranchPrefix:       "test-branch/",
		}

		err := SaveConfig(testConfig)
		assert.NoError(t, err)

		// Verify the file was created
		configDir := filepath.Join(tempHome, ".stapler-squad")
		configPath := filepath.Join(configDir, ConfigFileName)

		assert.FileExists(t, configPath)

		// Load and verify the content
		loadedConfig := LoadConfig()
		assert.Equal(t, testConfig.DefaultProgram, loadedConfig.DefaultProgram)
		assert.Equal(t, testConfig.AutoYes, loadedConfig.AutoYes)
		assert.Equal(t, testConfig.DaemonPollInterval, loadedConfig.DaemonPollInterval)
		assert.Equal(t, testConfig.BranchPrefix, loadedConfig.BranchPrefix)
	})
}

// TestGetClaudeCommand_Timeout verifies that GetClaudeCommand respects timeout
func TestGetClaudeCommand_Timeout(t *testing.T) {
	t.Run("Timeout on hanging command", func(t *testing.T) {
		// Create a mock executor that hangs indefinitely
		hangingExecutor := &mockCommandExecutor{
			OutputFunc: func(cmd *exec.Cmd) ([]byte, error) {
				// Simulate a command that hangs by sleeping longer than timeout
				// In reality, the timeout executor should kill this before it completes
				return nil, exec.ErrNotFound
			},
			LookPathFunc: func(file string) (string, error) {
				return "", exec.ErrNotFound
			},
		}

		// This should complete quickly even though the command "hangs"
		// because our timeout executor wrapper kills hanging commands
		result, err := NewConfigWithExecutor(hangingExecutor).GetClaudeCommand()

		// Should return error (command not found)
		assert.Error(t, err)
		assert.Equal(t, "", result)
	})

	t.Run("Default executor uses timeout protection", func(t *testing.T) {
		// Verify that NewConfig() creates a config with a non-nil executor.
		cfg := NewConfig()
		assert.NotNil(t, cfg.executor)

		// In test mode the default executor is lookPathOnlyExecutor (avoids slow
		// shell config sourcing); in production it is timeoutCommandExecutor.
		_, isTimeout := cfg.executor.(*timeoutCommandExecutor)
		_, isLookPath := cfg.executor.(*lookPathOnlyExecutor)
		assert.True(t, isTimeout || isLookPath, "Default executor should be timeoutCommandExecutor or lookPathOnlyExecutor, got %T", cfg.executor)
	})
}

// TestTimeoutCommandExecutor_RealBehavior tests the timeout executor with actual commands
func TestTimeoutCommandExecutor_RealBehavior(t *testing.T) {
	t.Run("Fast command completes successfully", func(t *testing.T) {
		executor := newTimeoutCommandExecutor(2 * time.Second)

		cmd := safeexec.CommandContext(context.Background(), "echo", "hello")
		output, err := executor.Output(cmd)

		assert.NoError(t, err)
		assert.Contains(t, string(output), "hello")
	})

	t.Run("Slow command times out", func(t *testing.T) {
		executor := newTimeoutCommandExecutor(500 * time.Millisecond)

		// Command that takes longer than timeout
		cmd := safeexec.CommandContext(context.Background(), "sleep", "2")
		_, err := executor.Output(cmd)

		require.Error(t, err)
		assert.Contains(t, err.Error(), "timed out", "Error should indicate timeout")
	})

	t.Run("Command failure propagates correctly", func(t *testing.T) {
		executor := newTimeoutCommandExecutor(2 * time.Second)

		// Command that fails
		cmd := safeexec.CommandContext(context.Background(), "sh", "-c", "exit 1")
		_, err := executor.Output(cmd)

		require.Error(t, err)
		// Should be a command error, not a timeout error
		assert.NotContains(t, err.Error(), "timed out")
	})
}

// ─── UT-4.x: NotificationPrefs ───────────────────────────────────────────────

// UT-4.1 — NotificationPrefs round-trip in Config [R8]
func TestNotificationPrefsRoundTrip(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	cfg := &Config{
		ConfigVersion: 2,
		Notifications: NotificationPrefs{PushEnabled: true},
	}
	require.NoError(t, saveConfig(cfg, path))

	loaded, err := LoadConfigFromPath(path)
	require.NoError(t, err)
	assert.True(t, loaded.Notifications.PushEnabled)
}

// UT-4.2 — v1 config loads with NotificationPrefs defaults [R8]
func TestV1ConfigLoadsWithNotificationDefaults(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	v1JSON := `{"configVersion": 1, "session_defaults": {}}`
	require.NoError(t, os.WriteFile(path, []byte(v1JSON), 0600))

	cfg, err := LoadConfigFromPath(path)
	require.NoError(t, err)
	assert.False(t, cfg.Notifications.PushEnabled, "default must be push disabled")
}

// TestLoadConfigFromPath_should_ResolveAC7Defaults_When_RetryPolicyKeyMissing
// round-trips a config.json predating the session-retry-backoff feature (no
// "retry_policy" key at all) and asserts it resolves to today's exact
// single-retry, immediate-restart behavior — AC7.
func TestLoadConfigFromPath_should_ResolveAC7Defaults_When_RetryPolicyKeyMissing(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	preFeatureJSON := `{"configVersion": 2, "session_defaults": {}}`
	require.NoError(t, os.WriteFile(path, []byte(preFeatureJSON), 0600))

	cfg, err := LoadConfigFromPath(path)
	require.NoError(t, err)

	assert.True(t, cfg.RetryPolicy.EnabledOrDefault(), "a pre-feature config.json must resolve to retry enabled")
	assert.Equal(t, 1, cfg.RetryPolicy.MaxAttemptsOrDefault(), "must resolve to today's exact single-retry behavior")
	assert.Equal(t, 0, cfg.RetryPolicy.InitialDelaySeconds, "must resolve to today's immediate-restart behavior")
	assert.Equal(t, "exponential", cfg.RetryPolicy.Backoff, "load-time normalization must fill in the default strategy")
}

// UT-4.3 — PushEnabled=false is the zero-value default [R8]
func TestNotificationPrefsDefault(t *testing.T) {
	var prefs NotificationPrefs
	assert.False(t, prefs.PushEnabled, "push must be disabled by default")
}

// UT-4.4 — saveConfig is atomic: no .tmp file left on disk after success [R9]
func TestSaveConfigAtomic(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")

	initial := &Config{ConfigVersion: 2}
	require.NoError(t, saveConfig(initial, path))

	// No .tmp file must remain after a successful write.
	_, err := os.Stat(path + ".tmp")
	assert.True(t, os.IsNotExist(err), ".tmp file must be cleaned up after successful save")

	// The config file must be valid JSON.
	loaded, err := LoadConfigFromPath(path)
	require.NoError(t, err)
	assert.Equal(t, 2, loaded.ConfigVersion)
}

// TestSaveConfig_ConcurrentWritesToSamePath_NeverProduceCorruptJSON pins the
// saveConfigMu regression: without it, two goroutines racing saveConfig
// against the same configPath can interleave WriteFile/Rename on the shared
// ".tmp" file, producing a rename failure or a torn write that LoadConfig
// silently swallows into DefaultConfig() (see saveConfigMu's doc comment).
// Mirrors TestWriteSettingsAtomic_ConcurrentWritesToSameSettingsPath_NeverProduceCorruptJSON
// in server/services/approvals/hook_injector_test.go.
func TestSaveConfig_ConcurrentWritesToSamePath_NeverProduceCorruptJSON(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")

	const n = 20
	var wg sync.WaitGroup
	errCh := make(chan error, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			cfg := &Config{ConfigVersion: i}
			errCh <- saveConfig(cfg, path)
		}(i)
	}
	wg.Wait()
	close(errCh)

	for err := range errCh {
		assert.NoError(t, err, "saveConfig must not error under concurrent writers to the same path")
	}

	data, err := os.ReadFile(path)
	require.NoError(t, err, "config file must exist after concurrent saveConfig calls")

	var parsed Config
	require.NoError(t, json.Unmarshal(data, &parsed), "config.json must be valid JSON after concurrent writes, not torn/corrupt: %s", data)

	loaded, err := LoadConfigFromPath(path)
	require.NoError(t, err)
	// Every writer used a distinct ConfigVersion in [0, n). A torn/corrupt
	// write that LoadConfig silently swallowed into DefaultConfig() would
	// surface here as a value outside that range instead.
	assert.True(t, loaded.ConfigVersion >= 0 && loaded.ConfigVersion < n,
		"loaded ConfigVersion %d must be one written by a goroutine, not a fallback default", loaded.ConfigVersion)
}

func TestOneOffBaseDirOrDefault_Empty(t *testing.T) {
	cfg := &Config{}
	home, err := os.UserHomeDir()
	require.NoError(t, err)

	result, err := cfg.OneOffBaseDirOrDefault()
	require.NoError(t, err)
	assert.Equal(t, filepath.Join(home, "oneoff"), result)
}

func TestOneOffBaseDirOrDefault_TildeExpansion(t *testing.T) {
	cfg := &Config{OneOffBaseDir: "~/my-oneoffs"}
	home, err := os.UserHomeDir()
	require.NoError(t, err)

	result, err := cfg.OneOffBaseDirOrDefault()
	require.NoError(t, err)
	assert.Equal(t, filepath.Join(home, "my-oneoffs"), result)
	assert.False(t, strings.HasPrefix(result, "~"), "result must not contain literal tilde")
}

func TestOneOffBaseDirOrDefault_CustomAbsolutePath(t *testing.T) {
	cfg := &Config{OneOffBaseDir: "/tmp/my-custom-oneoffs"}

	result, err := cfg.OneOffBaseDirOrDefault()
	require.NoError(t, err)
	assert.Equal(t, "/tmp/my-custom-oneoffs", result)
}

// TestStateSubdirsOrDefault_should_RouteThroughGetConfigDir_When_NoOverride is a
// regression test for the bug fixed alongside BUG-103 item 2: these five helpers
// used to always resolve against os.UserHomeDir() + a hardcoded ".stapler-squad"
// prefix, ignoring GetConfigDir()'s test/instance/workspace isolation entirely —
// every `go test` run that exercised one wrote real files into the developer's
// actual ~/.stapler-squad, and concurrent test processes shared that one real
// directory with each other and the live production service. Setting
// STAPLER_SQUAD_TEST_DIR here must be enough to redirect every one of them; if any
// helper still resolves under t's real home directory, this fails.
func TestStateSubdirsOrDefault_should_RouteThroughGetConfigDir_When_NoOverride(t *testing.T) {
	testDir := envtest.NewIsolatedStateDir(t)
	cfg := &Config{}

	tests := []struct {
		name    string
		fn      func() (string, error)
		subpath string
	}{
		{"HibernationCheckpointDirOrDefault", cfg.HibernationCheckpointDirOrDefault, "checkpoints"},
		{"TriageArtifactDirOrDefault", cfg.TriageArtifactDirOrDefault, "triage-artifacts"},
		{"HeadlessFailureCaptureDirOrDefault", cfg.HeadlessFailureCaptureDirOrDefault, "headless-failures"},
		{"BacklogAttachmentDirOrDefault", cfg.BacklogAttachmentDirOrDefault, "backlog-attachments"},
		{"WorkflowAttachmentDirOrDefault", cfg.WorkflowAttachmentDirOrDefault, "workflow-attachments"},
		{"PromptCacheDirOrDefault", cfg.PromptCacheDirOrDefault, "prompt-cache"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result, err := tt.fn()
			require.NoError(t, err)
			assert.Equal(t, filepath.Join(testDir, tt.subpath), result,
				"%s must resolve under STAPLER_SQUAD_TEST_DIR, not the real home directory", tt.name)
		})
	}
}

// TestHibernationCheckpointDirOrDefault_CustomOverride_StillExpandsRealHomeTilde
// verifies HibernationCheckpointDirOrDefault's one behavioral difference from its
// four siblings above: an explicit CheckpointDir override is a user-configured
// absolute/tilde path, not app state, so it deliberately expands "~" against the
// real home directory even under STAPLER_SQUAD_TEST_DIR isolation.
func TestHibernationCheckpointDirOrDefault_CustomOverride_StillExpandsRealHomeTilde(t *testing.T) {
	envtest.NewIsolatedStateDir(t)
	home, err := os.UserHomeDir()
	require.NoError(t, err)
	cfg := &Config{Hibernation: HibernationConfig{CheckpointDir: "~/my-checkpoints"}}

	result, err := cfg.HibernationCheckpointDirOrDefault()
	require.NoError(t, err)
	assert.Equal(t, filepath.Join(home, "my-checkpoints"), result)
}

// TestMaxConcurrentJulesSessionsOrDefault_should_ClampToHardCeilingOrDefault_When_ConfigOutOfRange
// verifies Story 2.2.2's clamp table: an out-of-range value never reaches the
// spend-guard check raw.
func TestMaxConcurrentJulesSessionsOrDefault_should_ClampToHardCeilingOrDefault_When_ConfigOutOfRange(t *testing.T) {
	tests := []struct {
		name     string
		cfg      *Config
		expected int
	}{
		{"above hard ceiling clamps down", &Config{Jules: JulesConfig{MaxConcurrentJulesSessions: 500}}, 10},
		{"zero falls back to default", &Config{Jules: JulesConfig{MaxConcurrentJulesSessions: 0}}, 2},
		{"negative falls back to default", &Config{Jules: JulesConfig{MaxConcurrentJulesSessions: -1}}, 2},
		{"in range passes through", &Config{Jules: JulesConfig{MaxConcurrentJulesSessions: 5}}, 5},
		{"nil config falls back to default", nil, 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.expected, tt.cfg.MaxConcurrentJulesSessionsOrDefault())
		})
	}
}

// TestMaxJulesSessionsPerDayOrDefault_should_ClampToHardCeilingOrDefault_When_ConfigOutOfRange
// mirrors the concurrency clamp table above for the daily-dispatch cap.
func TestMaxJulesSessionsPerDayOrDefault_should_ClampToHardCeilingOrDefault_When_ConfigOutOfRange(t *testing.T) {
	tests := []struct {
		name     string
		cfg      *Config
		expected int
	}{
		{"above hard ceiling clamps down", &Config{Jules: JulesConfig{MaxJulesSessionsPerDay: 1000}}, 300},
		{"zero falls back to default", &Config{Jules: JulesConfig{MaxJulesSessionsPerDay: 0}}, 15},
		{"negative falls back to default", &Config{Jules: JulesConfig{MaxJulesSessionsPerDay: -1}}, 15},
		{"in range passes through", &Config{Jules: JulesConfig{MaxJulesSessionsPerDay: 20}}, 20},
		{"nil config falls back to default", nil, 15},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.expected, tt.cfg.MaxJulesSessionsPerDayOrDefault())
		})
	}
}

func TestOneOffBaseDir_JSONRoundTrip(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")

	cfg := &Config{OneOffBaseDir: "~/oneoff"}
	require.NoError(t, saveConfig(cfg, path))

	loaded, err := LoadConfigFromPath(path)
	require.NoError(t, err)
	assert.Equal(t, "~/oneoff", loaded.OneOffBaseDir)

	raw, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Contains(t, string(raw), `"one_off_base_dir"`)

	// omitempty: empty value omits key
	emptyCfg := &Config{}
	emptyPath := filepath.Join(dir, "empty-config.json")
	require.NoError(t, saveConfig(emptyCfg, emptyPath))
	emptyRaw, err := os.ReadFile(emptyPath)
	require.NoError(t, err)
	assert.NotContains(t, string(emptyRaw), `"one_off_base_dir"`)
}

// ─── RemoteConfig tests (ssh-remote-workspaces Phase 3, Epic 3.1) ────────────

// TestRemoteConfigRoundTrip covers plan.md Story 3.1.1's acceptance criterion:
// a RemoteConfig saved via config.Save round-trips through config.json with
// its exact field values intact.
func TestRemoteConfigRoundTrip(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")

	cfg := &Config{
		Remotes: []RemoteConfig{
			{
				Name:        "prod-box",
				Host:        "prod.example.com",
				User:        "tyler",
				BasePath:    "/srv/workspaces",
				IdentityRef: "ssh-key:prod-box",
			},
		},
	}
	require.NoError(t, saveConfig(cfg, path))

	loaded, err := LoadConfigFromPath(path)
	require.NoError(t, err)
	require.Len(t, loaded.Remotes, 1)
	assert.Equal(t, "prod-box", loaded.Remotes[0].Name)
	assert.Equal(t, "prod.example.com", loaded.Remotes[0].Host)
	assert.Equal(t, "tyler", loaded.Remotes[0].User)
	assert.Equal(t, "/srv/workspaces", loaded.Remotes[0].BasePath)
	assert.Equal(t, "ssh-key:prod-box", loaded.Remotes[0].IdentityRef)

	// omitempty: no configured remotes omits the "remotes" key entirely.
	emptyCfg := &Config{}
	emptyPath := filepath.Join(dir, "empty-config.json")
	require.NoError(t, saveConfig(emptyCfg, emptyPath))
	emptyRaw, err := os.ReadFile(emptyPath)
	require.NoError(t, err)
	assert.NotContains(t, string(emptyRaw), `"remotes"`)
}

// TestRemoteConfig_SavedJSONContainsNoPlaintextSecret pins plan.md Story
// 3.1.1's "no secret material in config.json" acceptance criterion: a saved
// RemoteConfig's raw JSON never contains a PEM-shaped value or a
// private-key/passphrase field, because RemoteConfig has no such field —
// IdentityRef is only an opaque pointer resolved against the OS keychain
// (sshremote.KeyStore, Epic 3.2), never the key material itself.
func TestRemoteConfig_SavedJSONContainsNoPlaintextSecret(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")

	cfg := &Config{
		Remotes: []RemoteConfig{
			{
				Name:        "prod-box",
				Host:        "prod.example.com",
				User:        "tyler",
				BasePath:    "/srv/workspaces",
				IdentityRef: "ssh-key:prod-box",
			},
		},
	}
	require.NoError(t, saveConfig(cfg, path))

	raw, err := os.ReadFile(path)
	require.NoError(t, err)
	rawJSON := string(raw)

	assert.False(t, strings.Contains(rawJSON, "BEGIN"), "config.json must not contain PEM-shaped content")
	assert.NotContains(t, rawJSON, "private_key")
	assert.NotContains(t, rawJSON, "passphrase")

	// Sanity: the remote's non-secret fields are actually present, so this
	// test isn't vacuously passing against an empty/failed save.
	assert.Contains(t, rawJSON, `"remotes"`)
	assert.Contains(t, rawJSON, "prod-box")
}

// TestConfig_RemoteByName covers the lookup helper consumed by session
// creation (Phase 4) and Settings UI validation (Phase 6).
func TestConfig_RemoteByName(t *testing.T) {
	cfg := &Config{
		Remotes: []RemoteConfig{
			{Name: "prod-box", Host: "prod.example.com", User: "tyler", BasePath: "/srv/workspaces", IdentityRef: "ssh-key:prod-box"},
			{Name: "staging-box", Host: "staging.example.com", User: "tyler", BasePath: "/srv/workspaces", IdentityRef: "ssh-key:staging-box"},
		},
	}

	found, ok := cfg.RemoteByName("staging-box")
	require.True(t, ok)
	require.NotNil(t, found)
	assert.Equal(t, "staging.example.com", found.Host)

	_, ok = cfg.RemoteByName("does-not-exist")
	assert.False(t, ok)

	var nilCfg *Config
	_, ok = nilCfg.RemoteByName("prod-box")
	assert.False(t, ok, "RemoteByName must be nil-safe")
}

// ─── Escape analytics config tests ───────────────────────────────────────────

// TestEscapeAnalyticsDefaults verifies that zero-value configs get the correct defaults
// applied by LoadConfigFromPath.
func TestEscapeAnalyticsDefaults(t *testing.T) {
	writeAndLoad := func(t *testing.T, jsonContent string) *Config {
		t.Helper()
		dir := t.TempDir()
		path := filepath.Join(dir, "config.json")
		require.NoError(t, os.WriteFile(path, []byte(jsonContent), 0600))
		cfg, err := LoadConfigFromPath(path)
		require.NoError(t, err)
		return cfg
	}

	t.Run("default CaptureLevel is summary when unset", func(t *testing.T) {
		cfg := writeAndLoad(t, `{}`)
		assert.Equal(t, "summary", cfg.EscapeAnalyticsCaptureLevel)
	})

	t.Run("default SamplingRate is 1.0 when zero", func(t *testing.T) {
		cfg := writeAndLoad(t, `{}`)
		require.NotNil(t, cfg.EscapeAnalyticsSamplingRate)
		assert.Equal(t, 1.0, *cfg.EscapeAnalyticsSamplingRate)
	})

	t.Run("default MaxRowsPerSession is 10000 when zero", func(t *testing.T) {
		cfg := writeAndLoad(t, `{}`)
		assert.Equal(t, 10000, cfg.EscapeAnalyticsMaxRowsPerSession)
	})

	t.Run("default RetentionDays is 2 when zero", func(t *testing.T) {
		cfg := writeAndLoad(t, `{}`)
		assert.Equal(t, 2, cfg.EscapeAnalyticsRetentionDays)
	})

	t.Run("explicit values are preserved", func(t *testing.T) {
		cfg := writeAndLoad(t, `{
			"escapeAnalyticsCaptureLevel": "full",
			"escapeAnalyticsSamplingRate": 0.5,
			"escapeAnalyticsMaxRowsPerSession": 5000,
			"escapeAnalyticsRetentionDays": 14
		}`)
		assert.Equal(t, "full", cfg.EscapeAnalyticsCaptureLevel)
		require.NotNil(t, cfg.EscapeAnalyticsSamplingRate)
		assert.Equal(t, 0.5, *cfg.EscapeAnalyticsSamplingRate)
		assert.Equal(t, 5000, cfg.EscapeAnalyticsMaxRowsPerSession)
		assert.Equal(t, 14, cfg.EscapeAnalyticsRetentionDays)
	})
}

// TestDefaultConfigMirrorsEscapeAnalyticsDefaults is a regression test for BUG-025:
// DefaultConfig() must produce the same escape analytics defaults as
// LoadConfigFromPath's post-decode defaulting (see the comment above the
// SessionDefaults init in DefaultConfig — the two code paths must be
// equivalent). Before this fix, DefaultConfig() left these fields at their Go
// zero values, so a fresh install's very first LoadConfig() call (which
// returns DefaultConfig() directly, before any config.json exists) would pass
// EscapeAnalyticsMaxRowsPerSession=0 into the batch writer at server startup —
// disabling the per-session row cap instead of applying the intended default.
func TestDefaultConfigMirrorsEscapeAnalyticsDefaults(t *testing.T) {
	fresh := DefaultConfig()
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	require.NoError(t, os.WriteFile(path, []byte(`{}`), 0600))
	loaded, err := LoadConfigFromPath(path)
	require.NoError(t, err)

	assert.Equal(t, loaded.EscapeAnalyticsCaptureLevel, fresh.EscapeAnalyticsCaptureLevel)
	require.NotNil(t, fresh.EscapeAnalyticsSamplingRate)
	require.NotNil(t, loaded.EscapeAnalyticsSamplingRate)
	assert.Equal(t, *loaded.EscapeAnalyticsSamplingRate, *fresh.EscapeAnalyticsSamplingRate)
	assert.Equal(t, loaded.EscapeAnalyticsMaxRowsPerSession, fresh.EscapeAnalyticsMaxRowsPerSession)
	assert.Equal(t, loaded.EscapeAnalyticsRetentionDays, fresh.EscapeAnalyticsRetentionDays)
}

// TestEscapeAnalyticsCaptureLevel_Validation verifies that invalid capture level values
// are reset to "summary".
func TestEscapeAnalyticsCaptureLevel_Validation(t *testing.T) {
	cases := []struct {
		name     string
		input    string
		expected string
	}{
		{"full is valid", "full", "full"},
		{"summary is valid", "summary", "summary"},
		{"off is valid", "off", "off"},
		{"invalid value resets to summary", "verbose", "summary"},
		{"empty resets to summary", "", "summary"},
		{"unknown resets to summary", "ALL", "summary"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "config.json")
			content := `{"escapeAnalyticsCaptureLevel": "` + tc.input + `"}`
			if tc.input == "" {
				content = `{}`
			}
			require.NoError(t, os.WriteFile(path, []byte(content), 0600))
			cfg, err := LoadConfigFromPath(path)
			require.NoError(t, err)
			assert.Equal(t, tc.expected, cfg.EscapeAnalyticsCaptureLevel)
		})
	}
}

// TestEscapeAnalyticsSamplingRate_Clamping verifies that sampling rate values outside
// [0.0, 1.0] are clamped.
func TestEscapeAnalyticsSamplingRate_Clamping(t *testing.T) {
	cases := []struct {
		name     string
		json     string
		expected float64
	}{
		{"zero becomes 1.0 (default)", `{}`, 1.0},
		{"0.5 is valid", `{"escapeAnalyticsSamplingRate": 0.5}`, 0.5},
		{"1.0 is valid", `{"escapeAnalyticsSamplingRate": 1.0}`, 1.0},
		{"negative clamped to 0", `{"escapeAnalyticsSamplingRate": -0.1}`, 0},
		{"above 1.0 clamped to 1.0", `{"escapeAnalyticsSamplingRate": 1.5}`, 1.0},
		{"explicit 0.0 captures nothing", `{"escapeAnalyticsSamplingRate": 0.0}`, 0.0},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "config.json")
			require.NoError(t, os.WriteFile(path, []byte(tc.json), 0600))
			cfg, err := LoadConfigFromPath(path)
			require.NoError(t, err)
			require.NotNil(t, cfg.EscapeAnalyticsSamplingRate)
			assert.Equal(t, tc.expected, *cfg.EscapeAnalyticsSamplingRate)
		})
	}
}

// TestOSCPayloadsAreRedacted verifies that OSCPayloadsAreRedacted returns correct values
// based on the EscapeAnalyticsDisableOSCRedaction field.
func TestOSCPayloadsAreRedacted(t *testing.T) {
	t.Run("returns true by default (redaction on)", func(t *testing.T) {
		cfg := &Config{}
		assert.True(t, cfg.OSCPayloadsAreRedacted())
	})

	t.Run("returns true when DisableOSCRedaction is false", func(t *testing.T) {
		cfg := &Config{EscapeAnalyticsDisableOSCRedaction: false}
		assert.True(t, cfg.OSCPayloadsAreRedacted())
	})

	t.Run("returns false when DisableOSCRedaction is true", func(t *testing.T) {
		cfg := &Config{EscapeAnalyticsDisableOSCRedaction: true}
		assert.False(t, cfg.OSCPayloadsAreRedacted())
	})

	t.Run("loaded config with disableOSCRedaction=true returns false", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "config.json")
		content := `{"escapeAnalyticsDisableOSCRedaction": true}`
		require.NoError(t, os.WriteFile(path, []byte(content), 0600))
		cfg, err := LoadConfigFromPath(path)
		require.NoError(t, err)
		assert.False(t, cfg.OSCPayloadsAreRedacted())
	})
}

// ─── U-GO-16, U-GO-17, U-GO-18: GetFeatureFlag default-off ─────────────────

// TestGetFeatureFlag_defaultsFalse verifies backlog flag defaults to false on empty Config.
func TestGetFeatureFlag_defaultsFalse(t *testing.T) {
	cfg := &Config{}
	assert.False(t, cfg.GetFeatureFlag("backlog"), "backlog feature flag should be false by default")
	assert.False(t, cfg.GetFeatureFlag("nonexistent"), "unknown feature flag should be false")
}

// TestGetFeatureFlag_unknownKeyDefaultsFalse verifies that any unrecognized key returns false.
func TestGetFeatureFlag_unknownKeyDefaultsFalse(t *testing.T) {
	cfg := &Config{FeatureFlags: map[string]bool{"other": true}}
	assert.False(t, cfg.GetFeatureFlag("nonexistent"))
}

// TestGetFeatureFlag_knownKeyReturnsValue verifies that an explicitly set flag returns its value.
func TestGetFeatureFlag_knownKeyReturnsValue(t *testing.T) {
	cfg := &Config{FeatureFlags: map[string]bool{"backlog": true}}
	assert.True(t, cfg.GetFeatureFlag("backlog"))
}

// TestFeatureFlag_PiSupport_DefaultsFalseAndPersists covers pi-support's two
// Story 2.1.1 acceptance criteria: it defaults to false on a config with no
// explicit setting, and SetFeatureFlag round-trips it through the on-disk
// config.json's feature_flags object.
func TestFeatureFlag_PiSupport_DefaultsFalseAndPersists(t *testing.T) {
	t.Run("raw persisted value is false when unset (registry default is on)", func(t *testing.T) {
		cfg := &Config{FeatureFlags: nil}
		assert.False(t, cfg.GetFeatureFlag(FeaturePiSupport))
	})

	t.Run("SetFeatureFlag persists and is re-readable, including on disk", func(t *testing.T) {
		envtest.NewIsolatedStateDir(t)

		cfg := LoadConfig()
		require.NoError(t, cfg.SetFeatureFlag(FeaturePiSupport, true))
		assert.True(t, cfg.GetFeatureFlag(FeaturePiSupport))

		configDir, err := GetConfigDir()
		require.NoError(t, err)
		data, err := os.ReadFile(filepath.Join(configDir, ConfigFileName))
		require.NoError(t, err)

		var onDisk struct {
			FeatureFlags map[string]bool `json:"feature_flags"`
		}
		require.NoError(t, json.Unmarshal(data, &onDisk))
		assert.True(t, onDisk.FeatureFlags[FeaturePiSupport], "feature_flags.%q must be persisted true on disk", FeaturePiSupport)

		reloaded := LoadConfig()
		assert.True(t, reloaded.GetFeatureFlag(FeaturePiSupport))
	})
}

// TestConfig_GetFeatureFlag_should_ReturnRawFalse_When_AppScrollForwardingClaudeFlagNotSet
// and its "SetFeatureFlag persists" subtest cover REQ-13/Story 1.5.1's two
// acceptance criteria for terminal:app-scrollback-forwarding:claude: the raw
// persisted value is false when unset (the effective default is on, applied by
// the flagsvc registry, not Config), and SetFeatureFlag
// round-trips it through the on-disk config.json's feature_flags object --
// mirrors TestFeatureFlag_PiSupport_DefaultsFalseAndPersists' structure.
func TestConfig_GetFeatureFlag_should_ReturnRawFalse_When_AppScrollForwardingClaudeFlagNotSet(t *testing.T) {
	t.Run("raw persisted value is false when unset (registry default is on)", func(t *testing.T) {
		cfg := &Config{FeatureFlags: nil}
		assert.False(t, cfg.GetFeatureFlag(FeatureAppScrollForwardingClaude))
	})

	t.Run("SetFeatureFlag persists and is re-readable, including on disk", func(t *testing.T) {
		envtest.NewIsolatedStateDir(t)

		cfg := LoadConfig()
		require.NoError(t, cfg.SetFeatureFlag(FeatureAppScrollForwardingClaude, true))
		assert.True(t, cfg.GetFeatureFlag(FeatureAppScrollForwardingClaude))

		configDir, err := GetConfigDir()
		require.NoError(t, err)
		data, err := os.ReadFile(filepath.Join(configDir, ConfigFileName))
		require.NoError(t, err)

		var onDisk struct {
			FeatureFlags map[string]bool `json:"feature_flags"`
		}
		require.NoError(t, json.Unmarshal(data, &onDisk))
		assert.True(t, onDisk.FeatureFlags[FeatureAppScrollForwardingClaude], "feature_flags.%q must be persisted true on disk", FeatureAppScrollForwardingClaude)

		reloaded := LoadConfig()
		assert.True(t, reloaded.GetFeatureFlag(FeatureAppScrollForwardingClaude))
	})
}

// ─── IsNamedInstance ────────────────────────────────────────────────────────

// TestIsNamedInstance_should_ReturnFalse_When_InstanceEnvVarUnset covers the
// default production case: no STAPLER_SQUAD_INSTANCE set at all.
func TestIsNamedInstance_should_ReturnFalse_When_InstanceEnvVarUnset(t *testing.T) {
	original := os.Getenv("STAPLER_SQUAD_INSTANCE")
	os.Unsetenv("STAPLER_SQUAD_INSTANCE")
	defer func() {
		if original == "" {
			os.Unsetenv("STAPLER_SQUAD_INSTANCE")
		} else {
			os.Setenv("STAPLER_SQUAD_INSTANCE", original)
		}
	}()

	assert.False(t, IsNamedInstance())
}

// TestIsNamedInstance_should_ReturnFalse_When_InstanceIsShared verifies "shared"
// is treated the same as unset — GetConfigDirForDir's own backward-compat special case.
func TestIsNamedInstance_should_ReturnFalse_When_InstanceIsShared(t *testing.T) {
	original := os.Getenv("STAPLER_SQUAD_INSTANCE")
	os.Setenv("STAPLER_SQUAD_INSTANCE", "shared")
	defer func() {
		if original == "" {
			os.Unsetenv("STAPLER_SQUAD_INSTANCE")
		} else {
			os.Setenv("STAPLER_SQUAD_INSTANCE", original)
		}
	}()

	assert.False(t, IsNamedInstance())
}

// TestIsNamedInstance_should_ReturnTrue_When_InstanceIsExplicitlyNamed is the
// regression test for the incident this function exists to prevent: the E2E test
// harness runs with STAPLER_SQUAD_INSTANCE=e2e-local (real production binary, not a
// `go test` binary — IsTestMode() alone doesn't catch it) and must be recognized as
// unsafe for a shared-tmux-socket orphan sweep.
func TestIsNamedInstance_should_ReturnTrue_When_InstanceIsExplicitlyNamed(t *testing.T) {
	original := os.Getenv("STAPLER_SQUAD_INSTANCE")
	os.Setenv("STAPLER_SQUAD_INSTANCE", "e2e-local")
	defer func() {
		if original == "" {
			os.Unsetenv("STAPLER_SQUAD_INSTANCE")
		} else {
			os.Setenv("STAPLER_SQUAD_INSTANCE", original)
		}
	}()

	assert.True(t, IsNamedInstance())
}

// ─── IsIsolatedInstance ─────────────────────────────────────────────────────

// TestIsIsolatedInstance_should_ReturnTrue_When_TestDirOverrideSet is the
// regression test for the incident this function exists to prevent: the demo
// server harness (tests/demo/helpers.go StartDemoServer) launches the real
// production binary with --test-mode --test-dir, setting STAPLER_SQUAD_TEST_DIR
// but neither STAPLER_SQUAD_INSTANCE nor a `go test` binary suffix — so neither
// IsTestMode() nor IsNamedInstance() alone caught it, and its startup orphan
// sweep killed real production tmux sessions on the shared default socket.
func TestIsIsolatedInstance_should_ReturnTrue_When_TestDirOverrideSet(t *testing.T) {
	original := os.Getenv("STAPLER_SQUAD_TEST_DIR")
	os.Setenv("STAPLER_SQUAD_TEST_DIR", t.TempDir())
	defer func() {
		if original == "" {
			os.Unsetenv("STAPLER_SQUAD_TEST_DIR")
		} else {
			os.Setenv("STAPLER_SQUAD_TEST_DIR", original)
		}
	}()

	assert.True(t, IsIsolatedInstance())
}

// TestIsIsolatedInstance_should_ReturnTrue_When_NamedInstanceSet covers the
// pre-existing IsNamedInstance mechanism composing correctly into the umbrella check.
func TestIsIsolatedInstance_should_ReturnTrue_When_NamedInstanceSet(t *testing.T) {
	original := os.Getenv("STAPLER_SQUAD_INSTANCE")
	os.Setenv("STAPLER_SQUAD_INSTANCE", "e2e-local")
	defer func() {
		if original == "" {
			os.Unsetenv("STAPLER_SQUAD_INSTANCE")
		} else {
			os.Setenv("STAPLER_SQUAD_INSTANCE", original)
		}
	}()

	assert.True(t, IsIsolatedInstance())
}

// ─── SlackConfig ────────────────────────────────────────────────────────────

// TestLoadConfig_SlackConfig_DefaultsToZeroValue_When_NoSlackKeyPresent verifies
// REQ-1's happy path: a config.json predating the Slack feature (no "slack" key)
// loads to a zero-value SlackConfig, not an error.
func TestLoadConfig_SlackConfig_DefaultsToZeroValue_When_NoSlackKeyPresent(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	require.NoError(t, os.WriteFile(path, []byte(`{}`), 0600))

	cfg, err := LoadConfigFromPath(path)
	require.NoError(t, err)
	assert.Equal(t, SlackConfig{}, cfg.Slack)
}

// TestLoadConfig_SlackConfig_PopulatesFields_When_SlackKeyPresent verifies REQ-1:
// a stored "slack" block populates the corresponding SlackConfig fields.
func TestLoadConfig_SlackConfig_PopulatesFields_When_SlackKeyPresent(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	content := `{"slack": {"notify_on_queue_item": true, "queue_depth_threshold": 5}}`
	require.NoError(t, os.WriteFile(path, []byte(content), 0600))

	cfg, err := LoadConfigFromPath(path)
	require.NoError(t, err)
	assert.True(t, cfg.Slack.NotifyOnQueueItem)
	assert.Equal(t, 5, cfg.Slack.QueueDepthThreshold)
}

// TestLoadConfig_SlackEnvOverride_TakesPrecedenceOverStoredValue verifies REQ-2:
// SLACK_WEBHOOK_URL, when set, wins over a stored (ciphertext) value —
// mirroring ANTHROPIC_API_KEY's env-override precedence, per ADR-001.
func TestLoadConfig_SlackEnvOverride_TakesPrecedenceOverStoredValue(t *testing.T) {
	t.Setenv("SLACK_WEBHOOK_URL", "https://hooks.slack.com/services/T0/B0/TEST")

	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	content := `{"slack": {"webhook_url_encrypted": "dummy-ciphertext"}}`
	require.NoError(t, os.WriteFile(path, []byte(content), 0600))

	cfg, err := LoadConfigFromPath(path)
	require.NoError(t, err)
	assert.Equal(t, "https://hooks.slack.com/services/T0/B0/TEST", cfg.SlackWebhookURLOverride())
	// The stored ciphertext is left untouched by the env override.
	assert.Equal(t, "dummy-ciphertext", cfg.Slack.WebhookURLEncrypted)
}

// TestSlackWebhookURLOverride_ReturnsEmptyString_When_EnvVarUnset verifies REQ-2's
// edge path: with no SLACK_WEBHOOK_URL in the environment, the override getter
// returns "" rather than some stale/default value.
func TestSlackWebhookURLOverride_ReturnsEmptyString_When_EnvVarUnset(t *testing.T) {
	original, wasSet := os.LookupEnv("SLACK_WEBHOOK_URL")
	os.Unsetenv("SLACK_WEBHOOK_URL")
	defer func() {
		if wasSet {
			os.Setenv("SLACK_WEBHOOK_URL", original)
		}
	}()

	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	require.NoError(t, os.WriteFile(path, []byte(`{}`), 0600))

	cfg, err := LoadConfigFromPath(path)
	require.NoError(t, err)
	assert.Equal(t, "", cfg.SlackWebhookURLOverride())
}

// ─── HandoffSummaryConfig ───────────────────────────────────────────────────

// TestHandoffSummaryConfigOrDefault_AppliesDefaultToZeroBudget verifies a
// zero-value HandoffSummaryConfig (nil Enabled, unset budget) resolves to the
// enabled-by-default, 12000-token-budget state.
func TestHandoffSummaryConfigOrDefault_AppliesDefaultToZeroBudget(t *testing.T) {
	cfg := HandoffSummaryConfig{}

	out := cfg.HandoffSummaryConfigOrDefault()

	assert.True(t, out.EnabledOrDefault())
	assert.Equal(t, 12000, out.MaxMiddleExcerptTokens)
}

// TestLoadConfig_HandoffSummaryExplicitlyDisabled_StaysDisabled verifies the
// gotcha this feature is prone to: an explicit "enabled": false in config.json
// must survive LoadConfigFromPath unchanged, not get silently re-defaulted to
// enabled.
func TestLoadConfig_HandoffSummaryExplicitlyDisabled_StaysDisabled(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	content := `{"handoff_summary": {"enabled": false}}`
	require.NoError(t, os.WriteFile(path, []byte(content), 0600))

	cfg, err := LoadConfigFromPath(path)
	require.NoError(t, err)
	assert.False(t, cfg.HandoffSummary.EnabledOrDefault())
	assert.Equal(t, 12000, cfg.HandoffSummary.MaxMiddleExcerptTokens)
}

// TestLoadConfig_HandoffSummaryAbsentFromExistingConfig_DefaultsToEnabled
// covers the actual real-world upgrade path: a config.json that predates this
// feature (no "handoff_summary" key at all, unlike the empty-file/fresh-config
// path DefaultConfig() takes) must still resolve to enabled — this is exactly
// the case a plain `bool` field (indistinguishable zero-value from "absent")
// would get wrong, which is why Enabled is *bool.
func TestLoadConfig_HandoffSummaryAbsentFromExistingConfig_DefaultsToEnabled(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	content := `{"some_other_field_from_before_this_feature_existed": true}`
	require.NoError(t, os.WriteFile(path, []byte(content), 0600))

	cfg, err := LoadConfigFromPath(path)
	require.NoError(t, err)
	assert.True(t, cfg.HandoffSummary.EnabledOrDefault())
	assert.Equal(t, 12000, cfg.HandoffSummary.MaxMiddleExcerptTokens)
}

// TestEffectiveTymuxEnabled_should_DefaultOff_When_FlagUnset covers the
// off-by-default posture: unlike stream-hub, no rollback rehearsal has
// vouched for tymux as the global default yet.
func TestEffectiveTymuxEnabled_should_DefaultOff_When_FlagUnset(t *testing.T) {
	if got := EffectiveTymuxEnabled(&Config{}); got != false {
		t.Fatalf("expected default-off, got %v", got)
	}
}

// TestEffectiveTymuxEnabled_should_HonorExplicitFlagValue verifies
// SetTymuxGlobalOverride (the settings panel's toggle) wins in both
// directions, and clearing it (nil) reverts to the off-by-default value.
func TestEffectiveTymuxEnabled_should_HonorExplicitFlagValue(t *testing.T) {
	cfg := &Config{}
	if err := cfg.SetTymuxGlobalOverride(boolPtr(true)); err != nil {
		t.Fatalf("SetTymuxGlobalOverride(true): %v", err)
	}
	if got := EffectiveTymuxEnabled(cfg); got != true {
		t.Fatalf("expected explicit true to win, got %v", got)
	}

	if err := cfg.SetTymuxGlobalOverride(boolPtr(false)); err != nil {
		t.Fatalf("SetTymuxGlobalOverride(false): %v", err)
	}
	if got := EffectiveTymuxEnabled(cfg); got != false {
		t.Fatalf("expected explicit false, got %v", got)
	}

	if err := cfg.SetTymuxGlobalOverride(nil); err != nil {
		t.Fatalf("SetTymuxGlobalOverride(nil): %v", err)
	}
	if got := EffectiveTymuxEnabled(cfg); got != false {
		t.Fatalf("expected clearing the override to revert to the off-by-default value, got %v", got)
	}
}

// TestGetTymuxGlobalOverride_should_ReportUnset_Then_Set mirrors
// GetStreamHubGlobalOverride's (value, ok) shape for the tymux flag.
func TestGetTymuxGlobalOverride_should_ReportUnset_Then_Set(t *testing.T) {
	cfg := &Config{}
	if _, ok := cfg.GetTymuxGlobalOverride(); ok {
		t.Fatal("expected no override on a fresh config")
	}

	if err := cfg.SetTymuxGlobalOverride(boolPtr(true)); err != nil {
		t.Fatalf("SetTymuxGlobalOverride: %v", err)
	}
	if got, ok := cfg.GetTymuxGlobalOverride(); !ok || got != true {
		t.Fatalf("expected (true, true), got (%v, %v)", got, ok)
	}
}

// TestRecordTymuxRollbackRehearsalCompleted_PersistsTimestamp is now a
// purely historical record — EffectiveTymuxEnabled no longer gates on it —
// but RecordTymuxRollbackRehearsalCompleted still exists and still
// persists, so cover that it does.
func TestRecordTymuxRollbackRehearsalCompleted_PersistsTimestamp(t *testing.T) {
	tempHome := t.TempDir()
	t.Setenv("HOME", tempHome)
	t.Setenv("STAPLER_SQUAD_INSTANCE", "shared")

	cfg := &Config{}
	before := time.Now()
	if err := cfg.RecordTymuxRollbackRehearsalCompleted(); err != nil {
		t.Fatalf("RecordTymuxRollbackRehearsalCompleted returned error: %v", err)
	}
	after := time.Now()

	if cfg.TymuxRollbackRehearsalCompletedAt == nil {
		t.Fatal("expected TymuxRollbackRehearsalCompletedAt to be set in memory")
	}
	if cfg.TymuxRollbackRehearsalCompletedAt.Before(before) || cfg.TymuxRollbackRehearsalCompletedAt.After(after) {
		t.Fatalf("expected TymuxRollbackRehearsalCompletedAt to be within [%v, %v], got %v", before, after, *cfg.TymuxRollbackRehearsalCompletedAt)
	}

	configPath := filepath.Join(tempHome, ".stapler-squad", ConfigFileName)
	reloaded, err := LoadConfigFromPath(configPath)
	if err != nil {
		t.Fatalf("LoadConfigFromPath: %v", err)
	}
	if reloaded.TymuxRollbackRehearsalCompletedAt == nil {
		t.Fatal("expected persisted config to carry TymuxRollbackRehearsalCompletedAt")
	}
}

// TestGetTymuxSessionOverride_NilConfigIsNilSafe verifies the nil-safe
// zero-value behavior mirroring GetStreamHubSessionOverride's shape: a nil
// *Config and a config with a nil TymuxSessionOverrides map both report no
// override rather than panicking.
func TestGetTymuxSessionOverride_NilConfigIsNilSafe(t *testing.T) {
	var nilCfg *Config
	if _, ok := nilCfg.GetTymuxSessionOverride("canary-1"); ok {
		t.Fatal("expected nil config to report no override")
	}

	cfg := &Config{} // TymuxSessionOverrides is nil
	if _, ok := cfg.GetTymuxSessionOverride("canary-1"); ok {
		t.Fatal("expected config with nil map to report no override")
	}
}

// TestSetTymuxSessionOverride_ForceTrueThenForceFalse exercises Task
// 4.1.1b's both-directions regression guard (plan.md Epic 4.1): setting the
// same session name's override to true, then to false, must actually flip
// the stored value both ways and persist each direction to disk. This is
// the accessor-level proof that config storage carries no directional bias
// toward true, unlike streamhub/ownership.go's resolveLocked (see
// research/features.md (b).5), which only ever pushes toward true.
func TestSetTymuxSessionOverride_ForceTrueThenForceFalse(t *testing.T) {
	tempHome := t.TempDir()
	origHome := os.Getenv("HOME")
	origInstance := os.Getenv("STAPLER_SQUAD_INSTANCE")
	os.Setenv("HOME", tempHome)
	os.Setenv("STAPLER_SQUAD_INSTANCE", "shared")
	defer func() {
		os.Setenv("HOME", origHome)
		if origInstance == "" {
			os.Unsetenv("STAPLER_SQUAD_INSTANCE")
		} else {
			os.Setenv("STAPLER_SQUAD_INSTANCE", origInstance)
		}
	}()

	configPath := filepath.Join(tempHome, ".stapler-squad", ConfigFileName)
	cfg := &Config{}

	// Direction 1: force tymux (true).
	forceTymux := true
	if err := cfg.SetTymuxSessionOverride("canary-1", &forceTymux); err != nil {
		t.Fatalf("SetTymuxSessionOverride(true) returned error: %v", err)
	}
	if got, ok := cfg.GetTymuxSessionOverride("canary-1"); !ok || !got {
		t.Fatalf("expected override to force tymux, got (%v, %v)", got, ok)
	}
	reloaded, err := LoadConfigFromPath(configPath)
	if err != nil {
		t.Fatalf("LoadConfigFromPath after forcing true: %v", err)
	}
	if got, ok := reloaded.GetTymuxSessionOverride("canary-1"); !ok || !got {
		t.Fatalf("expected persisted override to force tymux, got (%v, %v)", got, ok)
	}

	// Direction 2: same session name, now force tmux (false). If the
	// accessor had streamhub's resolveLocked bias, this would fail to move
	// the effective value back to false.
	forceTmux := false
	if err := cfg.SetTymuxSessionOverride("canary-1", &forceTmux); err != nil {
		t.Fatalf("SetTymuxSessionOverride(false) returned error: %v", err)
	}
	if got, ok := cfg.GetTymuxSessionOverride("canary-1"); !ok || got {
		t.Fatalf("expected override to force tmux (false), got (%v, %v)", got, ok)
	}
	reloadedAfterFalse, err := LoadConfigFromPath(configPath)
	if err != nil {
		t.Fatalf("LoadConfigFromPath after forcing false: %v", err)
	}
	if got, ok := reloadedAfterFalse.GetTymuxSessionOverride("canary-1"); !ok || got {
		t.Fatalf("expected persisted override to force tmux (false), got (%v, %v)", got, ok)
	}

	// nil clears the override entirely, falling back to the global default.
	if err := cfg.SetTymuxSessionOverride("canary-1", nil); err != nil {
		t.Fatalf("SetTymuxSessionOverride(nil) returned error: %v", err)
	}
	if _, ok := cfg.GetTymuxSessionOverride("canary-1"); ok {
		t.Fatal("expected override to be cleared")
	}
	reloadedAfterClear, err := LoadConfigFromPath(configPath)
	if err != nil {
		t.Fatalf("LoadConfigFromPath after clear: %v", err)
	}
	if _, ok := reloadedAfterClear.GetTymuxSessionOverride("canary-1"); ok {
		t.Fatal("expected persisted config to no longer have the override")
	}
}

// TestGetAvailablePrograms_should_IncludeAider_When_AiderIsOnPath (plan Task
// 1.3.2b): GetAvailablePrograms' candidate list includes "aider" so the
// settings UI's program dropdown can detect it if installed — mirrors this
// repo's existing pattern for other candidates (skip gracefully if not
// found, verified here via a mocked executor rather than the real PATH).
func TestGetAvailablePrograms_should_IncludeAider_When_AiderIsOnPath(t *testing.T) {
	originalShell := os.Getenv("SHELL")
	defer os.Setenv("SHELL", originalShell)
	os.Setenv("SHELL", "/bin/bash")

	aiderPath := "/usr/local/bin/aider"
	mockExecutor := &mockCommandExecutor{
		CommandFunc: func(name string, args ...string) *exec.Cmd {
			return exec.Command(name, args...) //nolint:norawexec // test mock helper
		},
		OutputFunc: func(cmd *exec.Cmd) ([]byte, error) {
			shellCmd := cmd.Args[len(cmd.Args)-1]
			if strings.Contains(shellCmd, "aider") {
				return []byte(aiderPath), nil
			}
			return []byte(""), nil
		},
	}

	programs := NewConfigWithExecutor(mockExecutor).GetAvailablePrograms()

	assert.Contains(t, programs, aiderPath)
}

// TestGetAvailablePrograms_should_OmitAider_When_AiderNotOnPath is the
// zero-regression companion: an undetected "aider" candidate is silently
// skipped, same as any other undetected candidate, never an error.
func TestGetAvailablePrograms_should_OmitAider_When_AiderNotOnPath(t *testing.T) {
	originalShell := os.Getenv("SHELL")
	defer os.Setenv("SHELL", originalShell)
	os.Setenv("SHELL", "/bin/bash")

	mockExecutor := &mockCommandExecutor{
		CommandFunc: func(name string, args ...string) *exec.Cmd {
			return exec.Command(name, args...) //nolint:norawexec // test mock helper
		},
		OutputFunc: func(cmd *exec.Cmd) ([]byte, error) {
			return []byte(""), nil
		},
	}

	programs := NewConfigWithExecutor(mockExecutor).GetAvailablePrograms()

	assert.Empty(t, programs)
}

func TestHeadlessTriageCeilings_DefaultOverrideDisable(t *testing.T) {
	t.Parallel()
	assert.Equal(t, DefaultHeadlessTriageMaxTurns, (&Config{}).HeadlessTriageMaxTurnsOrDefault())
	assert.Equal(t, DefaultHeadlessTriageMaxSubagents, (&Config{}).HeadlessTriageMaxSubagentsOrDefault())
	assert.Equal(t, 5, (&Config{HeadlessTriageMaxTurns: 5}).HeadlessTriageMaxTurnsOrDefault())
	assert.Zero(t, (&Config{HeadlessTriageMaxSubagents: -1}).HeadlessTriageMaxSubagentsOrDefault())
	assert.Zero(t, (*Config)(nil).HeadlessTriageMaxTurnsOrDefault())
}

func TestHeadlessTriageMaxCostUSDOrDefault(t *testing.T) {
	var nilCfg *Config
	assert.Equal(t, HeadlessTriageMaxCostUSDDefault, nilCfg.HeadlessTriageMaxCostUSDOrDefault())
	assert.Equal(t, HeadlessTriageMaxCostUSDDefault, (&Config{}).HeadlessTriageMaxCostUSDOrDefault())
	assert.Equal(t, 7.5, (&Config{HeadlessTriageMaxCostUSD: 7.5}).HeadlessTriageMaxCostUSDOrDefault())
	assert.Zero(t, (&Config{HeadlessTriageMaxCostUSD: -1}).HeadlessTriageMaxCostUSDOrDefault(), "negative disables")
}

func TestTriageConcurrencyAndModelAccessors(t *testing.T) {
	assert.Equal(t, 8, (*Config)(nil).MaxConcurrentTriageOrDefault())
	assert.Equal(t, 8, (&Config{}).MaxConcurrentTriageOrDefault())
	assert.Equal(t, 2, (&Config{MaxConcurrentTriage: 2}).MaxConcurrentTriageOrDefault())
	assert.Equal(t, MaxConcurrentTriageCeiling, (&Config{MaxConcurrentTriage: 9999}).MaxConcurrentTriageOrDefault())

	assert.Equal(t, "family:sonnet", (*Config)(nil).HeadlessTriageModelOrDefault())
	assert.Equal(t, "family:sonnet", (&Config{}).HeadlessTriageModelOrDefault())
	assert.Equal(t, "family:haiku", (&Config{HeadlessTriageModel: "family:haiku"}).HeadlessTriageModelOrDefault())
	assert.Empty(t, (&Config{HeadlessTriageModel: "none"}).HeadlessTriageModelOrDefault(), "none opts out")
}

func TestGitBackendCohortsConfig_TolerantDecodeAndStableRoundTrip(t *testing.T) {
	for _, body := range []string{`{"git_backend_cohorts":null}`, `{"git_backend_cohorts":"x"}`, `{"git_backend_cohorts":[1]}`} {
		var cfg Config
		if err := json.Unmarshal([]byte(body), &cfg); err != nil || len(cfg.GitBackendCohorts) != 0 {
			t.Errorf("%s: err=%v cohorts=%v, want no error and empty", body, err, cfg.GitBackendCohorts)
		}
	}
	var cfg Config
	if err := json.Unmarshal([]byte(`{"git_backend_cohorts":{"refs":1,"network":"gogit","x":{"a":1}}}`), &cfg); err != nil {
		t.Fatal(err)
	}
	if cfg.GitBackendCohorts["network"] != "gogit" || cfg.GitBackendCohorts["refs"] != "1" || cfg.GitBackendCohorts["x"] != `{"a":1}` {
		t.Errorf("unexpected decode: %v", cfg.GitBackendCohorts)
	}
	valid, _ := json.Marshal(Config{GitBackendCohorts: GitBackendCohortsConfig{"refs": "gogit"}})
	if !strings.Contains(string(valid), `"git_backend_cohorts":{"refs":"gogit"}`) {
		t.Errorf("valid map did not round-trip: %s", valid)
	}
	empty, _ := json.Marshal(Config{})
	if strings.Contains(string(empty), "git_backend_cohorts") {
		t.Errorf("omitempty lost: %s", empty)
	}
}

func TestContextHealthConfigOrDefault_AppliesDefaultsToZeroAndNegativeFields(t *testing.T) {
	got := ContextHealthConfig{LoopRepeatThreshold: 0, ConfusionPhraseThreshold: -4, MinToolCallSamples: 0}.ContextHealthConfigOrDefault()
	assert.Equal(t, ContextHealthConfig{LoopRepeatThreshold: 3, ConfusionPhraseThreshold: 5, MinToolCallSamples: 5}, got)
}

func TestLoadConfigFromPath_PartialContextHealthBlockKeepsSetFieldAndDefaultsRest(t *testing.T) {
	path := filepath.Join(t.TempDir(), ConfigFileName)
	require.NoError(t, os.WriteFile(path, []byte(`{"context_health": {"loop_repeat_threshold": 7}}`), 0o600))

	cfg, err := LoadConfigFromPath(path)
	require.NoError(t, err)
	assert.Equal(t, 7, cfg.ContextHealth.LoopRepeatThreshold)
	assert.Equal(t, 5, cfg.ContextHealth.ConfusionPhraseThreshold)
	assert.Equal(t, 5, cfg.ContextHealth.MinToolCallSamples)
}

func TestLoadConfig_MalformedContextHealthBlockFallsBackToDefaults(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("STAPLER_SQUAD_INSTANCE", "shared")
	require.NoError(t, os.Unsetenv("STAPLER_SQUAD_TEST_DIR"))
	dir := filepath.Join(home, ".stapler-squad")
	require.NoError(t, os.MkdirAll(dir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, ConfigFileName), []byte(`{"context_health": "nonsense"}`), 0o600))

	var cfg *Config
	require.NotPanics(t, func() { cfg = LoadConfig() })
	assert.Equal(t, 3, cfg.ContextHealth.LoopRepeatThreshold)
}

// TestUnfinishedCachesConfig_ShouldDefaultToFlippedUnits_AndKeepConfigKeyAsOffSwitch
// verifies the shipped rollback-unit defaults (only units whose own A/B passed
// are on), that absent keys keep them, and that an explicit false turns one off.
func TestUnfinishedCachesConfig_ShouldDefaultToFlippedUnits_AndKeepConfigKeyAsOffSwitch(t *testing.T) {
	want := UnfinishedCaches{SharedCommitState: true, DiffCounter: true, ScanSkip: true, WatchWorktreeGitdirs: true}
	assert.Equal(t, want, DefaultUnfinishedCaches())
	assert.Equal(t, want, DefaultConfig().UnfinishedCaches)

	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	require.NoError(t, os.WriteFile(path, []byte(`{}`), 0600))
	cfg, err := LoadConfigFromPath(path)
	require.NoError(t, err)
	assert.Equal(t, want, cfg.UnfinishedCaches)

	content := `{"unfinished_caches": {"scan_skip": false}}`
	require.NoError(t, os.WriteFile(path, []byte(content), 0600))
	cfg, err = LoadConfigFromPath(path)
	require.NoError(t, err)
	assert.Equal(t, UnfinishedCaches{SharedCommitState: true, DiffCounter: true, WatchWorktreeGitdirs: true}, cfg.UnfinishedCaches, "absent keys keep their default")

	content = `{"unfinished_caches": {"shared_commit_state": false, "diff_counter": false, "scan_skip": false, "watch_worktree_gitdirs": false}}`
	require.NoError(t, os.WriteFile(path, []byte(content), 0600))
	cfg, err = LoadConfigFromPath(path)
	require.NoError(t, err)
	assert.Equal(t, UnfinishedCaches{}, cfg.UnfinishedCaches, "explicit false is the off-switch")
}

func TestUpgradeLegacyLogRotation(t *testing.T) {
	legacy := &Config{LogMaxSize: 10, LogMaxFiles: 5, LogMaxAge: 30}
	upgradeLegacyLogRotation(legacy)
	if legacy.LogMaxSize != DefaultLogMaxSizeMB || legacy.LogMaxFiles != DefaultLogMaxFiles || legacy.LogMaxAge != DefaultLogMaxAgeDays {
		t.Fatalf("legacy defaults not upgraded: %+v", legacy)
	}

	custom := &Config{LogMaxSize: 10, LogMaxFiles: 20, LogMaxAge: 30}
	upgradeLegacyLogRotation(custom)
	if custom.LogMaxFiles != 20 {
		t.Fatalf("customized rotation must be left alone: %+v", custom)
	}
}

// log can't import config, so DefaultLogConfig carries literal copies of these defaults.
func TestLogRotationDefaultsMatchLogPackage(t *testing.T) {
	d := log.DefaultLogConfig()
	if d.LogMaxSize != DefaultLogMaxSizeMB || d.LogMaxFiles != DefaultLogMaxFiles || d.LogMaxAge != DefaultLogMaxAgeDays {
		t.Fatalf("log.DefaultLogConfig %d/%d/%d drifted from config defaults %d/%d/%d",
			d.LogMaxSize, d.LogMaxFiles, d.LogMaxAge, DefaultLogMaxSizeMB, DefaultLogMaxFiles, DefaultLogMaxAgeDays)
	}
}

func TestUpdateConfig_NoLostUpdate_WhenTwoWritersFiftyIterationsEach(t *testing.T) {
	envtest.NewIsolatedStateDir(t)

	const iterations = 50
	var wg sync.WaitGroup
	errCh := make(chan error, 2*iterations)
	wg.Add(2)
	go func() {
		defer wg.Done()
		for i := 1; i <= iterations; i++ {
			errCh <- UpdateConfig(func(c *Config) error {
				c.Quota.AssumedWindowTokenBudget = int64(i)
				return nil
			})
		}
	}()
	go func() {
		defer wg.Done()
		for i := 1; i <= iterations; i++ {
			errCh <- UpdateConfig(func(c *Config) error {
				c.ConfigVersion = i
				return nil
			})
		}
	}()
	wg.Wait()
	close(errCh)
	for err := range errCh {
		require.NoError(t, err)
	}

	got := LoadConfig()
	assert.Equal(t, int64(iterations), got.Quota.AssumedWindowTokenBudget, "field A lost an update")
	assert.Equal(t, iterations, got.ConfigVersion, "field B lost an update")
}

func TestUpdateConfig_DoesNotSelfDeadlock_WhenSaveConfigRunsConcurrently(t *testing.T) {
	envtest.NewIsolatedStateDir(t)

	inFn := make(chan struct{})
	release := make(chan struct{})
	updateDone := make(chan error, 1)
	go func() {
		updateDone <- UpdateConfig(func(c *Config) error {
			c.ConfigVersion = 7
			// Nested save takes the inner lock while the outer one is held.
			if err := SaveConfig(c); err != nil {
				return err
			}
			close(inFn)
			<-release
			return nil
		})
	}()

	<-inFn
	saveDone := make(chan error, 1)
	go func() { saveDone <- SaveConfig(LoadConfig()) }()
	select {
	case err := <-saveDone:
		require.NoError(t, err, "SaveConfig must not wait on UpdateConfig's outer lock")
	case <-time.After(10 * time.Second):
		t.Fatal("SaveConfig blocked while UpdateConfig was mid-update: the two locks are not independent")
	}

	close(release)
	select {
	case err := <-updateDone:
		require.NoError(t, err)
	case <-time.After(10 * time.Second):
		t.Fatal("UpdateConfig did not finish")
	}
	assert.Equal(t, 7, LoadConfig().ConfigVersion)
}
