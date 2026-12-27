package git

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/executor/safeexec"
)

func globallyIgnoringRepo(t *testing.T, pattern string) string {
	t.Helper()
	repoDir := setupTestRepo(t)
	excludes := filepath.Join(t.TempDir(), "ignore")
	require.NoError(t, os.WriteFile(excludes, []byte(pattern+"\n"), 0o600))
	runGit(t, repoDir, "config", "core.excludesFile", excludes)
	return repoDir
}

func excludedSettingsWorktree(t *testing.T, content string) (string, *GitWorktree) {
	t.Helper()
	repoDir := globallyIgnoringRepo(t, "**/"+injectedSettings)
	writeInjectedSettings(t, repoDir, content)
	wt := NewGitWorktreeFromStorage(repoDir, repoDir, "test-excludes", "main", "")
	wt.settingsAsideRoot = filepath.Join(t.TempDir(), "aside")
	return repoDir, wt
}

// savedSettings returns the contents of every saved copy.
func savedSettings(t *testing.T, wt *GitWorktree) []string {
	t.Helper()
	dir, err := wt.settingsAsideDir()
	require.NoError(t, err)
	paths, err := filepath.Glob(filepath.Join(dir, "*", injectedSettings))
	require.NoError(t, err)
	contents := make([]string, 0, len(paths))
	for _, p := range paths {
		info, err := os.Stat(p)
		require.NoError(t, err)
		assert.Equal(t, os.FileMode(0o600), info.Mode().Perm())
		for parent := filepath.Dir(p); parent != filepath.Dir(wt.settingsAsideRoot); parent = filepath.Dir(parent) {
			info, err := os.Stat(parent)
			require.NoError(t, err)
			assert.Equal(t, os.FileMode(0o700), info.Mode().Perm(), parent)
		}
		data, err := os.ReadFile(p)
		require.NoError(t, err)
		contents = append(contents, string(data))
	}
	return contents
}

// A settings file the user keeps out of git may hold secrets: it must not be committed, and
// its content must survive the worktree.
func TestCommitForRemoval_should_SaveSettingsAsideAndNotCommit_When_UserExcludesThem(t *testing.T) {
	t.Parallel()
	for name, content := range map[string]string{
		"beside injected hooks":  `{"hooks":{"PermissionRequest":[` + injectedHookGroup + `]},"env":{"TOKEN":"s3cret"}}`,
		"with no injected hooks": `{"env":{"TOKEN":"s3cret"}}`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			repoDir, wt := excludedSettingsWorktree(t, content)
			require.NoError(t, os.WriteFile(filepath.Join(repoDir, "feature.txt"), []byte("work"), 0o600))

			require.NoError(t, wt.CommitForRemoval("save"))

			tracked := runGit(t, repoDir, "ls-files")
			assert.Contains(t, tracked, "feature.txt")
			assert.NotContains(t, tracked, injectedSettings)
			saved := savedSettings(t, wt)
			require.Len(t, saved, 1)
			assert.JSONEq(t, `{"env":{"TOKEN":"s3cret"}}`, saved[0])

			require.NoError(t, wt.CommitForRemoval("again"))
			assert.Len(t, savedSettings(t, wt), 2, "an earlier copy is never overwritten")
		})
	}
}

func TestCommitForRemoval_should_KeepWorktree_When_ExcludedSettingsAreNotValidJSON(t *testing.T) {
	t.Parallel()
	_, wt := excludedSettingsWorktree(t, "// s3cret\n"+hooksOnlyAdded)

	err := wt.CommitForRemoval("save")

	require.ErrorIs(t, err, ErrUncommittedAfterCommit)
	assert.ErrorContains(t, err, injectedSettings)
	assert.Empty(t, savedSettings(t, wt))
}

func TestCommitForRemoval_should_KeepWorktree_When_SettingsCannotBeSaved(t *testing.T) {
	t.Parallel()
	_, wt := excludedSettingsWorktree(t, `{"env":{}}`)
	require.NoError(t, os.WriteFile(wt.settingsAsideRoot, []byte("not a directory"), 0o600))

	require.ErrorIs(t, wt.CommitForRemoval("save"), ErrUncommittedAfterCommit)
}

func TestCommitForRemoval_should_SaveNothing_When_ExcludedSettingsHoldOnlyInjectedHooks(t *testing.T) {
	t.Parallel()
	_, wt := excludedSettingsWorktree(t, `{"hooks":{"PermissionRequest":[`+injectedHookGroup+`]}}`)

	require.NoError(t, wt.CommitForRemoval("save"))

	assert.NoDirExists(t, wt.settingsAsideRoot)
}

// The matching must agree with `git check-ignore`, including the XDG default file used when
// core.excludesFile is unset.
func TestIgnoredByGit_should_AgreeWithGit_When_UsingTheXDGDefaultExcludes(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		global, repo string
		want         bool
	}{
		"nothing":                       {want: false},
		"exact path":                    {global: injectedSettings, want: true},
		"double star":                   {global: "**/" + injectedSettings, want: true},
		"basename":                      {global: "settings.local.json", want: true},
		"directory":                     {global: ".claude/", want: true},
		"repo re-includes":              {global: "settings.local.json", repo: "!settings.local.json", want: false},
		"no re-include under directory": {global: ".claude/", repo: "!settings.local.json", want: true},
		"unrelated":                     {global: "*.log", want: false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			repoDir := setupTestRepo(t)
			xdg := t.TempDir()
			require.NoError(t, os.MkdirAll(filepath.Join(xdg, "git"), 0o750))
			require.NoError(t, os.WriteFile(filepath.Join(xdg, "git", "ignore"), []byte(tc.global+"\n"), 0o600))
			if tc.repo != "" {
				require.NoError(t, os.WriteFile(filepath.Join(repoDir, ".gitignore"), []byte(tc.repo+"\n"), 0o600))
			}
			writeInjectedSettings(t, repoDir, "{}")
			environ := []string{"HOME=" + t.TempDir(), "XDG_CONFIG_HOME=" + xdg, "GIT_CONFIG_NOSYSTEM=1", "PATH=" + os.Getenv("PATH")}

			got, err := ignoredByGit(environ, repoDir, injectedSettings)

			require.NoError(t, err)
			assert.Equal(t, tc.want, got)
			assert.Equal(t, tc.want, gitIgnores(t, repoDir, environ), "git check-ignore disagrees with the case")
		})
	}
}

// A linked worktree shares info/exclude with its repository.
func TestIgnoredByGit_should_ReadSharedInfoExclude_When_InALinkedWorktree(t *testing.T) {
	t.Parallel()
	repoDir := setupTestRepo(t)
	require.NoError(t, os.MkdirAll(filepath.Join(repoDir, ".git", "info"), 0o750))
	require.NoError(t, os.WriteFile(filepath.Join(repoDir, ".git", "info", "exclude"), []byte(injectedSettings+"\n"), 0o600))
	linked := filepath.Join(t.TempDir(), "linked")
	runGit(t, repoDir, "worktree", "add", "-b", "linked", linked)
	writeInjectedSettings(t, linked, "{}")

	got, err := ignoredByGit([]string{"HOME=" + t.TempDir(), "GIT_CONFIG_NOSYSTEM=1"}, linked, injectedSettings)

	require.NoError(t, err)
	assert.True(t, got)
}

func gitIgnores(t *testing.T, repoDir string, environ []string) bool {
	t.Helper()
	cmd := safeexec.CommandContext(t.Context(), "git", "-C", repoDir, "check-ignore", "-q", injectedSettings)
	cmd.Env = environ
	err := cmd.Run()
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 1 {
		return false
	}
	require.NoError(t, err)
	return true
}
