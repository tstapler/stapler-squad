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

// A settings file the user keeps out of git may hold secrets: it must not be committed, and
// the worktree holding the only copy must not be removed.
func TestCommitForRemoval_should_KeepWorktreeAndNotCommit_When_UserExcludesTheSettings(t *testing.T) {
	t.Parallel()
	for name, content := range map[string]string{
		"beside injected hooks":  `{"hooks":{"PermissionRequest":[` + injectedHookGroup + `]},"env":{"TOKEN":"s3cret"}}`,
		"with no injected hooks": `{"env":{"TOKEN":"s3cret"}}`,
		"invalid JSON":           "// s3cret\n" + hooksOnlyAdded,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			repoDir := globallyIgnoringRepo(t, "**/"+injectedSettings)
			writeInjectedSettings(t, repoDir, content)
			require.NoError(t, os.WriteFile(filepath.Join(repoDir, "feature.txt"), []byte("work"), 0o600))
			wt := NewGitWorktreeFromStorage(repoDir, repoDir, "test-excludes", "main", "")

			err := wt.CommitForRemoval("save")

			require.ErrorIs(t, err, ErrUncommittedAfterCommit)
			assert.ErrorContains(t, err, injectedSettings)
			tracked := runGit(t, repoDir, "ls-files")
			assert.Contains(t, tracked, "feature.txt")
			assert.NotContains(t, tracked, injectedSettings)
			assert.FileExists(t, filepath.Join(repoDir, injectedSettings))
		})
	}
}

func TestCommitForRemoval_should_Succeed_When_ExcludedSettingsHoldOnlyInjectedHooks(t *testing.T) {
	t.Parallel()
	repoDir := globallyIgnoringRepo(t, injectedSettings)
	writeInjectedSettings(t, repoDir, `{"hooks":{"PermissionRequest":[`+injectedHookGroup+`]}}`)
	wt := NewGitWorktreeFromStorage(repoDir, repoDir, "test-excludes", "main", "")

	require.NoError(t, wt.CommitForRemoval("save"))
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
