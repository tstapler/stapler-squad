package git

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// worktreeWithSubmodule returns a linked worktree holding an initialized submodule "lib".
func worktreeWithSubmodule(t *testing.T) (repoDir, worktree string) {
	t.Helper()
	lib := setupTestRepo(t)
	repoDir = setupTestRepo(t)
	runGit(t, repoDir, "-c", "protocol.file.allow=always", "submodule", "add", lib, "lib")
	runGit(t, repoDir, "commit", "-m", "add submodule")
	worktree = filepath.Join(t.TempDir(), "wt")
	runGit(t, repoDir, "worktree", "add", "-b", "work", worktree)
	runGit(t, worktree, "-c", "protocol.file.allow=always", "submodule", "update", "--init")
	return repoDir, worktree
}

func TestCommitForRemoval_should_Succeed_When_SubmoduleHoldsNothingToLose(t *testing.T) {
	t.Parallel()
	for name, change := range map[string]func(t *testing.T, wt string){
		"untouched": func(*testing.T, string) {},
		"parent work": func(t *testing.T, wt string) {
			require.NoError(t, os.WriteFile(filepath.Join(wt, "feature.txt"), []byte("work"), 0o600))
		},
		"touched file inside": func(t *testing.T, wt string) {
			later := time.Now().Add(time.Hour)
			require.NoError(t, os.Chtimes(filepath.Join(wt, "lib", "README.md"), later, later))
		},
		"not initialized": func(t *testing.T, wt string) {
			runGit(t, wt, "submodule", "deinit", "--force", "lib")
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			repoDir, worktree := worktreeWithSubmodule(t)
			change(t, worktree)
			wt := NewGitWorktreeFromStorage(repoDir, worktree, "test-submodule", "work", "")

			require.NoError(t, wt.CommitForRemoval("save"))

			assert.Contains(t, runGit(t, worktree, "ls-files", "--stage", "lib"), "160000")
		})
	}
}

// A new session's worktree never runs `submodule update`, so "lib" is an empty directory;
// the commit's go-git add leaves a .git there that has no HEAD.
func TestCommitForRemoval_should_Succeed_When_SubmoduleWasNeverInitializedInTheWorktree(t *testing.T) {
	t.Parallel()
	for name, parentWork := range map[string]bool{"clean": false, "parent work": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			repoDir, _ := worktreeWithSubmodule(t)
			worktree := filepath.Join(t.TempDir(), "fresh")
			runGit(t, repoDir, "worktree", "add", "-b", "fresh", worktree)
			if parentWork {
				require.NoError(t, os.WriteFile(filepath.Join(worktree, "feature.txt"), []byte("work"), 0o600))
			}
			wt := NewGitWorktreeFromStorage(repoDir, worktree, "test-submodule", "fresh", "")

			require.NoError(t, wt.CommitForRemoval("save"))
			require.NoError(t, wt.CommitForRemoval("save again"))

			assert.Contains(t, runGit(t, worktree, "ls-files", "--stage", "lib"), "160000")
		})
	}
}

// Without a HEAD the repository is only disposable while it holds nothing else.
func TestCommitForRemoval_should_Refuse_When_HeadlessSubmoduleHoldsContent(t *testing.T) {
	t.Parallel()
	for name, change := range map[string]func(t *testing.T, lib string){
		"a file": func(t *testing.T, lib string) {
			require.NoError(t, os.WriteFile(filepath.Join(lib, "new.txt"), []byte("only here"), 0o600))
		},
		"a staged file since deleted": func(t *testing.T, lib string) {
			require.NoError(t, os.WriteFile(filepath.Join(lib, "new.txt"), []byte("only here"), 0o600))
			runGit(t, lib, "add", "new.txt")
			require.NoError(t, os.Remove(filepath.Join(lib, "new.txt")))
		},
		"a branch": func(t *testing.T, lib string) {
			require.NoError(t, os.WriteFile(filepath.Join(lib, "new.txt"), []byte("only here"), 0o600))
			runGit(t, lib, "add", "new.txt")
			runGit(t, lib, "-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-m", "local")
			runGit(t, lib, "symbolic-ref", "HEAD", "refs/heads/unborn")
			require.NoError(t, os.Remove(filepath.Join(lib, "new.txt")))
			runGit(t, lib, "read-tree", "--empty")
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			repoDir, _ := worktreeWithSubmodule(t)
			worktree := filepath.Join(t.TempDir(), "fresh")
			runGit(t, repoDir, "worktree", "add", "-b", "fresh", worktree)
			require.NoError(t, os.WriteFile(filepath.Join(worktree, "feature.txt"), []byte("work"), 0o600))
			wt := NewGitWorktreeFromStorage(repoDir, worktree, "test-submodule", "fresh", "")
			require.NoError(t, wt.CommitForRemoval("save"))
			change(t, filepath.Join(worktree, "lib"))

			assert.ErrorContains(t, wt.CommitForRemoval("save"), "lib")
		})
	}
}

func TestCommitForRemoval_should_NameThePath_When_SubmoduleHoldsContentOnlyThere(t *testing.T) {
	t.Parallel()
	write := func(t *testing.T, wt, name string) {
		require.NoError(t, os.WriteFile(filepath.Join(wt, "lib", name), []byte("only here"), 0o600))
	}
	for name, change := range map[string]func(t *testing.T, wt string){
		"modified file":  func(t *testing.T, wt string) { write(t, wt, "README.md") },
		"untracked file": func(t *testing.T, wt string) { write(t, wt, "new.txt") },
		"staged file": func(t *testing.T, wt string) {
			write(t, wt, "new.txt")
			runGit(t, filepath.Join(wt, "lib"), "add", "new.txt")
		},
		"deleted file": func(t *testing.T, wt string) {
			require.NoError(t, os.Remove(filepath.Join(wt, "lib", "README.md")))
		},
		"files without a repository": func(t *testing.T, wt string) {
			runGit(t, wt, "submodule", "deinit", "--force", "lib")
			write(t, wt, "new.txt")
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			repoDir, worktree := worktreeWithSubmodule(t)
			change(t, worktree)
			wt := NewGitWorktreeFromStorage(repoDir, worktree, "test-submodule", "work", "")

			err := wt.CommitForRemoval("save")

			require.ErrorIs(t, err, ErrUncommittedAfterCommit)
			assert.ErrorContains(t, err, "submodule lib")
		})
	}
}

// The submodule's git dir goes with the worktree, so a commit that reached no remote would
// be destroyed even when the parent records it.
func TestCommitForRemoval_should_Refuse_When_SubmoduleCommitIsOnNoRemote(t *testing.T) {
	t.Parallel()
	identity := []string{"-c", "user.name=t", "-c", "user.email=t@example.com"}
	for name, change := range map[string]func(t *testing.T, wt string){
		"HEAD past the gitlink": func(t *testing.T, wt string) {
			runGit(t, filepath.Join(wt, "lib"), append(identity, "commit", "--allow-empty", "-m", "local")...)
		},
		"recorded by the parent": func(t *testing.T, wt string) {
			runGit(t, filepath.Join(wt, "lib"), append(identity, "commit", "--allow-empty", "-m", "local")...)
			runGit(t, wt, "commit", "-am", "bump lib")
		},
		"on another branch": func(t *testing.T, wt string) {
			lib := filepath.Join(wt, "lib")
			runGit(t, lib, "checkout", "-b", "side")
			runGit(t, lib, append(identity, "commit", "--allow-empty", "-m", "local")...)
			runGit(t, lib, "checkout", "--detach", "origin/main")
		},
		"stashed": func(t *testing.T, wt string) {
			lib := filepath.Join(wt, "lib")
			require.NoError(t, os.WriteFile(filepath.Join(lib, "README.md"), []byte("stashed"), 0o600))
			runGit(t, lib, append(identity, "stash")...)
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			repoDir, worktree := worktreeWithSubmodule(t)
			change(t, worktree)
			wt := NewGitWorktreeFromStorage(repoDir, worktree, "test-submodule", "work", "")

			assert.ErrorContains(t, wt.CommitForRemoval("save"), "lib")
		})
	}
}

// The submodule's git dir outlives its working directory and goes with the worktree.
func TestCommitForRemoval_should_Refuse_When_RemovedSubmoduleKeepsUnpushedCommit(t *testing.T) {
	t.Parallel()
	for name, remove := range map[string]func(t *testing.T, wt string){
		"deinitialized": func(t *testing.T, wt string) {
			runGit(t, wt, "submodule", "deinit", "--force", "lib")
		},
		"directory emptied": func(t *testing.T, wt string) {
			require.NoError(t, os.RemoveAll(filepath.Join(wt, "lib")))
			require.NoError(t, os.Mkdir(filepath.Join(wt, "lib"), 0o750))
		},
		"removed from the branch": func(t *testing.T, wt string) {
			runGit(t, wt, "rm", "--force", "lib")
			runGit(t, wt, "commit", "-m", "drop lib")
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			repoDir, worktree := worktreeWithSubmodule(t)
			lib := filepath.Join(worktree, "lib")
			runGit(t, lib, "checkout", "-b", "side")
			runGit(t, lib, "-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "--allow-empty", "-m", "only here")
			runGit(t, lib, "checkout", "--detach", "origin/main")
			remove(t, worktree)
			wt := NewGitWorktreeFromStorage(repoDir, worktree, "test-submodule", "work", "")

			err := wt.CommitForRemoval("save")

			require.ErrorIs(t, err, ErrUncommittedAfterCommit)
			assert.ErrorContains(t, err, "submodule git dir lib")
		})
	}
}

func TestCommitForRemoval_should_Succeed_When_DeinitializedSubmoduleWasShallow(t *testing.T) {
	t.Parallel()
	lib := setupTestRepo(t)
	repoDir := setupTestRepo(t)
	runGit(t, repoDir, "-c", "protocol.file.allow=always", "submodule", "add", "file://"+lib, "lib")
	runGit(t, repoDir, "commit", "-m", "add submodule")
	for range 3 {
		runGit(t, lib, "-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "--allow-empty", "-m", "upstream")
	}
	runGit(t, lib, "config", "uploadpack.allowAnySHA1InWant", "true")
	worktree := filepath.Join(t.TempDir(), "wt")
	runGit(t, repoDir, "worktree", "add", "-b", "work", worktree)
	runGit(t, worktree, "-c", "protocol.file.allow=always", "submodule", "update", "--init", "--depth", "1")
	runGit(t, worktree, "submodule", "deinit", "--force", "lib")
	wt := NewGitWorktreeFromStorage(repoDir, worktree, "test-submodule", "work", "")

	require.NoError(t, wt.CommitForRemoval("save"))
	require.NoError(t, wt.CheckSubmoduleGitDirs())
}
