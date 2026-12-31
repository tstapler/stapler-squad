package git

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/go-git/go-git/v5/plumbing/format/index"

	"github.com/tstapler/stapler-squad/config"
	"github.com/tstapler/stapler-squad/log"
)

// A settings file git ignores is never committed, so before its worktree is removed the
// user's part of it is saved under the config directory, and put back when the worktree is
// recreated. Saved copies are never overwritten or deleted.

// pendingRestoreFile names the snapshot the next Setup restores.
const pendingRestoreFile = "pending"

// settingsAsideDir is where this worktree's saved settings live.
func (g *GitWorktree) settingsAsideDir() (string, error) {
	root := g.settingsAsideRoot
	if root == "" {
		configDir, err := config.GetConfigDir()
		if err != nil {
			return "", fmt.Errorf("locate config directory: %w", err)
		}
		root = filepath.Join(configDir, "settings-aside")
	}
	sum := sha256.Sum256([]byte(strings.Join([]string{g.repoPath, g.worktreePath, g.branchName}, "\x00")))
	return filepath.Join(root, filepath.Base(g.worktreePath)+"-"+hex.EncodeToString(sum[:8])), nil
}

// settingsToSetAside returns the user's part of rel when rel is an untracked settings file
// that git ignores. Anything doubtful, including unparseable JSON, answers false.
func settingsToSetAside(worktreePath, rel string) ([]byte, bool) {
	if !isInjectedSettingsPath(rel) {
		return nil, false
	}
	repo, err := OpenRepo(worktreePath)
	if err != nil {
		return nil, false
	}
	idx, err := repo.Storer.Index()
	if err != nil {
		return nil, false
	}
	if _, err := idx.Entry(rel); !errors.Is(err, index.ErrEntryNotFound) {
		return nil, false
	}
	if ignored, err := ignoredByGit(os.Environ(), worktreePath, rel); err != nil || !ignored {
		return nil, false
	}
	path := filepath.Join(worktreePath, filepath.FromSlash(rel))
	if info, err := os.Lstat(path); err != nil || !info.Mode().IsRegular() {
		return nil, false
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, false
	}
	user, err := parseUserSettings(data)
	if err != nil {
		return nil, false
	}
	if !user.injected {
		return data, true
	}
	stripped, err := encodeSettings(user.value)
	return stripped, err == nil
}

// setSettingsAside saves files (keyed by worktree-relative path) into a new snapshot and
// marks it for restore. An earlier mark is cleared even when there is nothing to save.
func (g *GitWorktree) setSettingsAside(files map[string][]byte) error {
	dir, err := g.settingsAsideDir()
	if err != nil {
		if len(files) == 0 {
			return nil
		}
		return err
	}
	pending := filepath.Join(dir, pendingRestoreFile)
	if err := os.Remove(pending); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("clear %s: %w", pending, err)
	}
	if len(files) == 0 {
		return nil
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create %s: %w", dir, err)
	}
	snapshot, err := os.MkdirTemp(dir, time.Now().UTC().Format("20060102T150405")+"-*")
	if err != nil {
		return fmt.Errorf("create snapshot in %s: %w", dir, err)
	}
	for rel, data := range files {
		target := filepath.Join(snapshot, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
			return fmt.Errorf("create %s: %w", filepath.Dir(target), err)
		}
		if err := writeNewFile(snapshot, rel, data); err != nil {
			return err
		}
		log.Warn("settings that git ignores were not committed; saved a copy before removing the worktree",
			"worktree", g.worktreePath, "file", rel, "saved_to", target)
	}
	if err := os.WriteFile(pending, []byte(filepath.Base(snapshot)), 0o600); err != nil {
		return fmt.Errorf("mark %s for restore: %w", snapshot, err)
	}
	return nil
}

// writeNewFile creates root/rel with mode 0600. It fails if the file exists, and never
// follows a symlink out of root.
func writeNewFile(rootDir, rel string, data []byte) (retErr error) {
	root, err := os.OpenRoot(rootDir)
	if err != nil {
		return fmt.Errorf("open %s: %w", rootDir, err)
	}
	defer root.Close()
	name := filepath.FromSlash(rel)
	if err := root.MkdirAll(filepath.Dir(name), 0o750); err != nil {
		return fmt.Errorf("create directory for %s in %s: %w", rel, rootDir, err)
	}
	f, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return fmt.Errorf("create %s in %s: %w", rel, rootDir, err)
	}
	defer func() {
		if err := errors.Join(retErr, f.Close()); err != nil {
			retErr = errors.Join(err, root.Remove(name))
		}
	}()
	if _, err := f.Write(data); err != nil {
		return fmt.Errorf("write %s in %s: %w", rel, rootDir, err)
	}
	if err := f.Sync(); err != nil {
		return fmt.Errorf("sync %s in %s: %w", rel, rootDir, err)
	}
	return nil
}

// restoreSettingsAside puts the marked snapshot back into a recreated worktree. It never
// overwrites, and never restores a file git would now commit. Failures only log: the saved
// copy stays where it is.
func (g *GitWorktree) restoreSettingsAside() {
	dir, err := g.settingsAsideDir()
	if err != nil {
		log.Warn("cannot look for saved settings", "worktree", g.worktreePath, "err", err)
		return
	}
	pending := filepath.Join(dir, pendingRestoreFile)
	name, err := os.ReadFile(pending)
	if errors.Is(err, fs.ErrNotExist) {
		return
	}
	if err == nil {
		err = g.restoreSnapshot(filepath.Join(dir, filepath.Base(string(name))))
	}
	if err != nil {
		log.Warn("could not restore saved settings", "worktree", g.worktreePath, "saved_in", dir, "err", err)
		return
	}
	if err := os.Remove(pending); err != nil {
		log.Warn("could not clear the restore mark", "path", pending, "err", err)
	}
}

func (g *GitWorktree) restoreSnapshot(snapshot string) error {
	return filepath.WalkDir(snapshot, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, err := filepath.Rel(snapshot, path)
		if err != nil {
			return fmt.Errorf("relativize %s: %w", path, err)
		}
		rel = filepath.ToSlash(rel)
		ignored, err := ignoredByGit(os.Environ(), g.worktreePath, rel)
		if err != nil {
			return err
		}
		if !ignored {
			log.Warn("saved settings not restored: git would now commit them", "file", rel, "saved_at", path)
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return fmt.Errorf("read %s: %w", path, err)
		}
		err = writeNewFile(g.worktreePath, rel, data)
		if errors.Is(err, fs.ErrExist) {
			log.Warn("saved settings not restored: the file already exists", "file", rel, "saved_at", path)
			return nil
		}
		return err
	})
}
