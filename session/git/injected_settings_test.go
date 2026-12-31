package git

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	injectedHookGroup = `{"hooks":[{"type":"command","command":"curl -s -X POST 'http://localhost:8543/api/hooks/permission-request' -H 'X-CS-Session-ID: s' -d @-","timeout":300}]}`
	userHookGroup     = `{"matcher":"Bash","hooks":[{"type":"command","command":"./lint.sh"}]}`
	committedSettings = `{"permissions":{"allow":["Read"]}}`
	hooksOnlyAdded    = `{"hooks":{"PermissionRequest":[` + injectedHookGroup + `]},"permissions":{"allow":["Read"]}}`
	editedWithHooks   = `{"hooks":{"PermissionRequest":[` + injectedHookGroup + `],"PreToolUse":[` + userHookGroup + `]},"permissions":{"allow":["Read","Edit"]}}`
)

func repoTrackingSettings(t *testing.T) (string, *GitWorktree) {
	t.Helper()
	repoDir := setupTestRepo(t)
	writeInjectedSettings(t, repoDir, committedSettings)
	runGit(t, repoDir, "add", "-f", injectedSettings)
	runGit(t, repoDir, "commit", "-m", "track settings")
	return repoDir, NewGitWorktreeFromStorage(repoDir, repoDir, "test-settings", "main", "")
}

func assertDirty(t *testing.T, wt *GitWorktree, want bool) {
	t.Helper()
	wt.InvalidateDirtyCache()
	dirty, err := wt.IsDirty()
	require.NoError(t, err)
	assert.Equal(t, want, dirty)
}

// A worktree whose only difference is the injected hooks has nothing to commit; calling it
// dirty would keep it from retention and keep an "uncommitted changes" item alive.
func TestIsDirty_should_ReportClean_When_OnlyHooksWereInjected(t *testing.T) {
	t.Parallel()
	t.Run("untracked file", func(t *testing.T) {
		t.Parallel()
		repoDir := setupTestRepo(t)
		writeInjectedSettings(t, repoDir, `{"hooks":{"PermissionRequest":[`+injectedHookGroup+`]}}`)
		assertDirty(t, NewGitWorktreeFromStorage(repoDir, repoDir, "test-settings", "main", ""), false)
	})
	t.Run("tracked file", func(t *testing.T) {
		t.Parallel()
		repoDir, wt := repoTrackingSettings(t)
		writeInjectedSettings(t, repoDir, hooksOnlyAdded)
		assertDirty(t, wt, false)
	})
	t.Run("another change", func(t *testing.T) {
		t.Parallel()
		repoDir, wt := repoTrackingSettings(t)
		writeInjectedSettings(t, repoDir, hooksOnlyAdded)
		require.NoError(t, os.WriteFile(filepath.Join(repoDir, "feature.txt"), []byte("work"), 0o600))
		assertDirty(t, wt, true)
	})
	t.Run("intentional settings edit", func(t *testing.T) {
		t.Parallel()
		repoDir, wt := repoTrackingSettings(t)
		writeInjectedSettings(t, repoDir, editedWithHooks)
		assertDirty(t, wt, true)
	})
}

func TestCommitChanges_should_CommitIntentionalSettingsEdits_When_HooksAreAlsoInjected(t *testing.T) {
	t.Parallel()
	repoDir, wt := repoTrackingSettings(t)
	writeInjectedSettings(t, repoDir, editedWithHooks)

	require.NoError(t, wt.CommitChanges("edit settings"))

	committed := runGit(t, repoDir, "show", "HEAD:"+injectedSettings)
	assert.Contains(t, committed, `"Edit"`)
	assert.Contains(t, committed, "./lint.sh")
	assert.NotContains(t, committed, "/api/hooks/")
	onDisk, err := os.ReadFile(filepath.Join(repoDir, injectedSettings))
	require.NoError(t, err)
	assert.Equal(t, editedWithHooks, string(onDisk), "the running session keeps its hooks")
	assertDirty(t, wt, false)
}

func TestCommitChanges_should_CommitSettingsVerbatim_When_NoHooksWereInjected(t *testing.T) {
	t.Parallel()
	repoDir, wt := repoTrackingSettings(t)
	writeInjectedSettings(t, repoDir, `{"permissions":{"allow":["Write"]}}`)

	require.NoError(t, wt.CommitChanges("edit settings"))

	assert.Equal(t, `{"permissions":{"allow":["Write"]}}`, runGit(t, repoDir, "show", "HEAD:"+injectedSettings))
}

// Which events survive must not depend on map iteration order.
func TestParseUserSettings_should_KeepUsersEmptyEvents_When_StrippingHooks(t *testing.T) {
	t.Parallel()
	data := []byte(`{"hooks":{"PermissionRequest":[` + injectedHookGroup + `],"A":[],"B":[],"C":[],"D":[],"E":[],"F":[],"G":[],"H":[]}}`)

	for range 50 {
		got, err := parseUserSettings(data)
		require.NoError(t, err)
		require.Len(t, got.value["hooks"], 8)
		require.NotContains(t, got.value["hooks"], "PermissionRequest")
	}
}

func TestCommitChanges_should_NotHTMLEscapeUserCommands_When_RewritingSettings(t *testing.T) {
	t.Parallel()
	repoDir, wt := repoTrackingSettings(t)
	writeInjectedSettings(t, repoDir, `{"hooks":{"PermissionRequest":[`+injectedHookGroup+`],"Stop":[{"hooks":[{"type":"command","command":"make a && make b <in >out"}]}]}}`)

	require.NoError(t, wt.CommitChanges("edit settings"))

	assert.Contains(t, runGit(t, repoDir, "show", "HEAD:"+injectedSettings), `"make a && make b <in >out"`)
}

// ignoreNothing overrides the host's global excludes, which may well list the settings file.
func ignoreNothing(t *testing.T, repoDir string) {
	t.Helper()
	runGit(t, repoDir, "config", "core.excludesFile", os.DevNull)
}

// Content the user put in a new settings file must reach the branch: the worktree is removed
// after the commit, and a clean verdict lets it be removed without one.
func TestCommitChanges_should_KeepUsersContent_When_SettingsFileIsUntracked(t *testing.T) {
	t.Parallel()
	for name, content := range map[string]string{
		"beside injected hooks":  `{"hooks":{"PermissionRequest":[` + injectedHookGroup + `]},"permissions":{"allow":["Edit"]}}`,
		"with no injected hooks": `{"permissions":{"allow":["Edit"]}}`,
		"not JSON, no hooks":     "// \"Edit\"\n{}",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			repoDir := setupTestRepo(t)
			ignoreNothing(t, repoDir)
			writeInjectedSettings(t, repoDir, content)
			wt := NewGitWorktreeFromStorage(repoDir, repoDir, "test-settings", "main", "")
			assertDirty(t, wt, true)

			require.NoError(t, wt.CommitChanges("save"))

			committed := runGit(t, repoDir, "show", "HEAD:"+injectedSettings)
			assert.Contains(t, committed, `"Edit"`)
			assert.NotContains(t, committed, "/api/hooks/")
			assertDirty(t, wt, false)
		})
	}
}

// A file that mixes injected hooks with something unparseable cannot be committed without
// either leaking the hooks or dropping the user's edit, so the commit must fail.
func TestCommitChanges_should_Fail_When_SettingsWithInjectedHooksAreNotValidJSON(t *testing.T) {
	t.Parallel()
	for name, content := range map[string]string{
		"comment":       "// mine\n" + editedWithHooks,
		"trailing data": editedWithHooks + "\n// mine",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			repoDir, wt := repoTrackingSettings(t)
			head := runGit(t, repoDir, "rev-parse", "HEAD")
			writeInjectedSettings(t, repoDir, content)
			require.NoError(t, os.WriteFile(filepath.Join(repoDir, "feature.txt"), []byte("work"), 0o600))
			assertDirty(t, wt, true)

			require.Error(t, wt.CommitChanges("save"))

			assert.Equal(t, committedSettings, runGit(t, repoDir, "show", ":"+injectedSettings), "no hooks stay staged")
			assert.Equal(t, head, runGit(t, repoDir, "rev-parse", "HEAD"))
			assertDirty(t, wt, true)
		})
	}
}

func TestCommitChanges_should_LeaveNothingStaged_When_UntrackedSettingsAreNotValidJSON(t *testing.T) {
	t.Parallel()
	repoDir := setupTestRepo(t)
	ignoreNothing(t, repoDir)
	writeInjectedSettings(t, repoDir, "// mine\n"+editedWithHooks)
	wt := NewGitWorktreeFromStorage(repoDir, repoDir, "test-settings", "main", "")

	require.Error(t, wt.CommitChanges("save"))

	assert.NotContains(t, runGit(t, repoDir, "ls-files"), injectedSettings)
}

func TestHasInjectedMarkers_should_RecognizeBothHookCommands_When_JSONEscaped(t *testing.T) {
	t.Parallel()
	assert.True(t, hasInjectedMarkers([]byte(injectedHookGroup)))
	assert.True(t, hasInjectedMarkers([]byte(`{"command":"socat UNIX-LISTEN:/s - ; echo '{\"token\":1}'",`)))
	assert.False(t, hasInjectedMarkers([]byte(userHookGroup)))
}

func TestIsDirty_should_ReportDirty_When_UserOnlyReformattedSettings(t *testing.T) {
	t.Parallel()
	repoDir, wt := repoTrackingSettings(t)
	writeInjectedSettings(t, repoDir, "{\n  \"permissions\": {\"allow\": [\"Read\"]}\n}\n")
	assertDirty(t, wt, true)
}

// With injected hooks present, the verdict must follow other files as they come and go. A
// full status walk through the cached gitignore filesystem kept answering from old listings.
func TestIsDirtyUncached_should_ReportClean_When_OtherFileWasRemovedAgain(t *testing.T) {
	t.Parallel()
	repoDir, wt := repoTrackingSettings(t)
	writeInjectedSettings(t, repoDir, hooksOnlyAdded)
	other := filepath.Join(repoDir, "scratch.txt")

	for _, present := range []bool{true, false} {
		if present {
			require.NoError(t, os.WriteFile(other, []byte("x"), 0o600))
		} else {
			require.NoError(t, os.Remove(other))
		}
		dirty, err := wt.IsDirtyUncached()
		require.NoError(t, err)
		assert.Equal(t, present, dirty)
	}
}
