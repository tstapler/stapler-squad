package git

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/format/index"
	"github.com/go-git/go-git/v5/plumbing/object"

	"github.com/tstapler/stapler-squad/log"
)

// injectedSettingsFile is rewritten in session worktrees to wire stapler-squad's hooks.
// Only those hook entries are kept out of commits and dirty checks; other edits are the
// user's.
const injectedSettingsFile = ".claude/settings.local.json"

func isInjectedSettingsPath(p string) bool {
	return p == injectedSettingsFile || strings.HasSuffix(p, "/"+injectedSettingsFile)
}

// isInjectedHookCommand recognizes the commands server/services/approvals writes: the local
// curl callback and the remote socat relay.
func isInjectedHookCommand(command string) bool {
	local := strings.Contains(command, "/api/hooks/") && strings.Contains(command, "X-CS-Session-ID")
	remote := strings.Contains(command, "socat") && strings.Contains(command, "UNIX-LISTEN:") && strings.Contains(command, `{"token":`)
	return local || remote
}

// userSettings is a settings file with the injected hooks removed.
type userSettings struct {
	value    map[string]any
	injected bool // whether any injected hook was removed
}

func parseUserSettings(data []byte) (userSettings, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var s userSettings
	if err := dec.Decode(&s.value); err != nil {
		return userSettings{}, fmt.Errorf("parse settings: %w", err)
	}
	hooks, ok := s.value["hooks"].(map[string]any)
	if !ok {
		return s, nil
	}
	for event, raw := range hooks {
		groups, ok := raw.([]any)
		if !ok {
			continue
		}
		had := len(groups)
		kept := slices.DeleteFunc(groups, s.stripGroup)
		// A group is deleted only when removing injected hooks emptied it, so an event
		// that was already empty is the user's and stays.
		if len(kept) == 0 && had > 0 {
			delete(hooks, event)
		} else {
			hooks[event] = kept
		}
	}
	if len(hooks) == 0 && s.injected {
		delete(s.value, "hooks")
	}
	return s, nil
}

// stripGroup removes injected hooks from one matcher group and reports whether that emptied it.
func (s *userSettings) stripGroup(raw any) bool {
	group, ok := raw.(map[string]any)
	if !ok {
		return false
	}
	entries, ok := group["hooks"].([]any)
	if !ok {
		return false
	}
	before := len(entries)
	entries = slices.DeleteFunc(entries, func(e any) bool {
		entry, _ := e.(map[string]any)
		command, _ := entry["command"].(string)
		return isInjectedHookCommand(command)
	})
	if len(entries) == before {
		return false
	}
	s.injected = true
	group["hooks"] = entries
	return len(entries) == 0
}

// sameUserSettings reports whether two settings files differ only by injected hooks.
func sameUserSettings(a, b []byte) bool {
	left, errA := parseUserSettings(a)
	right, errB := parseUserSettings(b)
	return errA == nil && errB == nil && reflect.DeepEqual(left.value, right.value)
}

func readBlob(repo *git.Repository, hash plumbing.Hash) ([]byte, error) {
	blob, err := repo.BlobObject(hash)
	if err != nil {
		return nil, fmt.Errorf("read blob %s: %w", hash, err)
	}
	r, err := blob.Reader()
	if err != nil {
		return nil, fmt.Errorf("open blob %s: %w", hash, err)
	}
	defer r.Close()
	data, err := io.ReadAll(r)
	if err != nil {
		return nil, fmt.Errorf("read blob %s: %w", hash, err)
	}
	return data, nil
}

func writeBlob(repo *git.Repository, data []byte) (plumbing.Hash, error) {
	obj := repo.Storer.NewEncodedObject()
	obj.SetType(plumbing.BlobObject)
	w, err := obj.Writer()
	if err != nil {
		return plumbing.ZeroHash, fmt.Errorf("create blob: %w", err)
	}
	if _, err := w.Write(data); err != nil {
		return plumbing.ZeroHash, fmt.Errorf("write blob: %w", err)
	}
	if err := w.Close(); err != nil {
		return plumbing.ZeroHash, fmt.Errorf("close blob: %w", err)
	}
	hash, err := repo.Storer.SetEncodedObject(obj)
	if err != nil {
		return plumbing.ZeroHash, fmt.Errorf("store blob: %w", err)
	}
	return hash, nil
}

// settingsToStage returns the index entry to commit for one staged settings file: nil to
// leave it out. committed is HEAD's entry, nil when HEAD has none; an untracked local
// settings file is never committed.
func settingsToStage(repo *git.Repository, staged *index.Entry, committed *object.TreeEntry) (*index.Entry, error) {
	if committed == nil {
		return nil, nil //nolint:nilnil // nil entry is the "drop it" answer
	}
	// Zeroed stat data makes git re-read the file instead of trusting the entry.
	head := &index.Entry{Name: staged.Name, Hash: committed.Hash, Mode: committed.Mode}
	if staged.Hash == committed.Hash {
		return staged, nil
	}
	worktreeData, err := readBlob(repo, staged.Hash)
	if err != nil {
		return nil, err
	}
	headData, err := readBlob(repo, committed.Hash)
	if err != nil {
		return nil, err
	}
	user, err := parseUserSettings(worktreeData)
	if err != nil {
		log.Warn("settings file is not valid JSON, committing HEAD's version", "path", staged.Name, "err", err)
		return head, nil
	}
	if !user.injected {
		return staged, nil
	}
	if sameUserSettings(worktreeData, headData) {
		return head, nil
	}
	out, err := encodeSettings(user.value)
	if err != nil {
		return nil, fmt.Errorf("encode %s: %w", staged.Name, err)
	}
	hash, err := writeBlob(repo, out)
	if err != nil {
		return nil, err
	}
	return &index.Entry{Name: staged.Name, Hash: hash, Mode: staged.Mode}, nil
}

// encodeSettings renders settings without HTML escaping, which would rewrite the &, < and >
// of the user's own commands.
func encodeSettings(value map[string]any) ([]byte, error) {
	var out bytes.Buffer
	enc := json.NewEncoder(&out)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(value); err != nil {
		return nil, fmt.Errorf("encode settings: %w", err)
	}
	return out.Bytes(), nil
}

// unstageInjectedSettings rewrites staged settings files so a commit carries the user's
// edits but no injected hooks. The working-tree file is left alone, and a tracked file is
// never recorded as deleted.
func unstageInjectedSettings(worktreePath string) error {
	mu := lockForWorktree(worktreePath)
	mu.Lock()
	defer mu.Unlock()

	repo, err := OpenRepo(worktreePath)
	if err != nil {
		return fmt.Errorf("open repo: %w", err)
	}
	idx, err := repo.Storer.Index()
	if err != nil {
		return fmt.Errorf("read git index: %w", err)
	}
	headTree, err := headTreeOf(repo)
	if err != nil {
		return err
	}

	var drop []string
	changed := false
	for _, e := range idx.Entries {
		if !isInjectedSettingsPath(e.Name) {
			continue
		}
		committed, err := findTreeEntry(headTree, e.Name)
		if err != nil {
			return err
		}
		next, err := settingsToStage(repo, e, committed)
		switch {
		case err != nil:
			return err
		case next == nil:
			drop = append(drop, e.Name)
		case next != e:
			*e, changed = *next, true
		}
	}
	for _, name := range drop {
		if _, err := idx.Remove(name); err != nil {
			return fmt.Errorf("remove %s from index: %w", name, err)
		}
	}
	if !changed && len(drop) == 0 {
		return nil
	}
	if err := repo.Storer.SetIndex(idx); err != nil {
		return fmt.Errorf("write git index: %w", err)
	}
	return nil
}

// findTreeEntry returns nil, without error, when tree has no such path.
func findTreeEntry(tree *object.Tree, name string) (*object.TreeEntry, error) {
	entry, err := tree.FindEntry(name)
	if errors.Is(err, object.ErrEntryNotFound) || errors.Is(err, object.ErrDirectoryNotFound) {
		return nil, nil //nolint:nilnil // absence is an answer, not a failure
	}
	if err != nil {
		return nil, fmt.Errorf("look up %s in HEAD: %w", name, err)
	}
	return entry, nil
}

// headTreeOf returns HEAD's tree, or an empty one on a repository with no commits yet.
func headTreeOf(repo *git.Repository) (*object.Tree, error) {
	head, err := repo.Head()
	if errors.Is(err, plumbing.ErrReferenceNotFound) {
		return &object.Tree{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("resolve HEAD: %w", err)
	}
	commit, err := repo.CommitObject(head.Hash())
	if err != nil {
		return nil, fmt.Errorf("read HEAD commit: %w", err)
	}
	tree, err := commit.Tree()
	if err != nil {
		return nil, fmt.Errorf("read HEAD tree: %w", err)
	}
	return tree, nil
}

// onlyInjectedSettingsDirty reports whether everything dirty in the worktree is injected
// hooks: nothing a commit would carry. Any doubt answers false.
func onlyInjectedSettingsDirty(worktreePath string, cache *gitignoreFSCache) bool {
	// Cheap precondition, so ordinary dirty worktrees skip the full status walk.
	data, err := os.ReadFile(filepath.Join(worktreePath, injectedSettingsFile))
	if err != nil {
		return false
	}
	if s, err := parseUserSettings(data); err != nil || !s.injected {
		return false
	}
	repo, err := OpenRepo(worktreePath)
	if err != nil {
		return false
	}
	worktree, err := repo.Worktree()
	if err != nil {
		return false
	}
	worktree.Filesystem = newCachedFilesystem(worktree.Filesystem, cache)
	status, err := worktree.Status()
	if err != nil {
		return false
	}
	idx, err := repo.Storer.Index()
	if err != nil {
		return false
	}
	for path, st := range status {
		if st.Staging == git.Unmodified && st.Worktree == git.Unmodified {
			continue
		}
		if !isInjectedSettingsPath(path) || !injectedOnly(repo, idx, worktreePath, path, st) {
			return false
		}
	}
	return true
}

func injectedOnly(repo *git.Repository, idx *index.Index, worktreePath, path string, st *git.FileStatus) bool {
	data, err := os.ReadFile(filepath.Join(worktreePath, filepath.FromSlash(path)))
	if err != nil {
		return false
	}
	if st.Worktree == git.Untracked {
		s, err := parseUserSettings(data)
		return err == nil && s.injected
	}
	if st.Staging != git.Unmodified && st.Staging != git.Untracked {
		return false
	}
	entry, err := idx.Entry(path)
	if err != nil {
		return false
	}
	indexed, err := readBlob(repo, entry.Hash)
	return err == nil && sameUserSettings(indexed, data)
}
