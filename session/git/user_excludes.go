package git

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/go-git/go-billy/v5/osfs"
	"github.com/go-git/go-git/v5/plumbing/format/gitignore"

	"github.com/tstapler/stapler-squad/session/git/ignorewalk"
	"github.com/tstapler/stapler-squad/session/git/native/gitconfig"
)

const maxExcludesFileSize = 4 << 20

// systemGitConfigs are the usual compiled-in system config locations; missing ones are skipped.
func systemGitConfigs() []string {
	return []string{"/usr/local/etc/gitconfig", "/opt/homebrew/etc/gitconfig", "/etc/gitconfig"}
}

// ignoredByGit reports whether git, run with environ, would ignore the untracked file rel.
// go-git's `add -A` reads neither core.excludesFile (or its XDG default) nor a linked
// worktree's shared info/exclude, so it stages files git would leave alone.
func ignoredByGit(environ []string, worktreePath, rel string) (bool, error) {
	gitDir, commonDir, err := gitDirsOf(worktreePath)
	if err != nil {
		return false, err
	}
	excludesFile, err := userExcludesFile(environ, worktreePath, gitconfig.Repo{GitDir: gitDir, CommonDir: commonDir})
	if err != nil {
		return false, err
	}
	// Lowest priority first, as gitignore.NewMatcher expects.
	var patterns []gitignore.Pattern
	for _, path := range []string{excludesFile, filepath.Join(commonDir, "info", "exclude")} {
		ps, err := readExcludePatterns(path)
		if err != nil {
			return false, err
		}
		patterns = append(patterns, ps...)
	}
	repoPatterns, err := ignorewalk.ReadPatterns(osfs.New(worktreePath))
	if err != nil {
		return false, fmt.Errorf("read ignore files of %s: %w", worktreePath, err)
	}
	matcher := gitignore.NewMatcher(append(patterns, repoPatterns...))
	parts := strings.Split(rel, "/")
	// git never re-includes a file under an excluded directory, so each prefix is asked.
	for i := 1; i <= len(parts); i++ {
		if matcher.Match(parts[:i], i < len(parts)) {
			return true, nil
		}
	}
	return false, nil
}

func gitDirsOf(worktreePath string) (gitDir, commonDir string, err error) {
	indexPath, err := resolveWorktreeIndexPath(worktreePath)
	if err != nil {
		return "", "", fmt.Errorf("locate git dir of %s: %w", worktreePath, err)
	}
	gitDir = absoluteIn(worktreePath, filepath.Dir(indexPath))
	data, err := os.ReadFile(filepath.Join(gitDir, "commondir"))
	if errors.Is(err, fs.ErrNotExist) {
		return gitDir, gitDir, nil
	}
	if err != nil {
		return "", "", fmt.Errorf("read commondir of %s: %w", gitDir, err)
	}
	return gitDir, absoluteIn(gitDir, strings.TrimSpace(string(data))), nil
}

func absoluteIn(base, path string) string {
	if filepath.IsAbs(path) {
		return filepath.Clean(path)
	}
	return filepath.Join(base, path)
}

// userExcludesFile is core.excludesFile as git resolves it, else git's XDG default; "" is none.
func userExcludesFile(environ []string, worktreePath string, repo gitconfig.Repo) (string, error) {
	cfg, err := gitconfig.Resolve(context.Background(), gitconfig.Env{Environ: environ, SystemDefault: systemGitConfigs()}, repo)
	if err != nil {
		return "", fmt.Errorf("resolve git config: %w", err)
	}
	env := map[string]string{}
	for _, kv := range environ {
		k, v, _ := strings.Cut(kv, "=")
		env[k] = v
	}
	var set *gitconfig.Source
	for i, e := range cfg.Entries {
		if e.Section == "core" && !e.HasSubsection && e.Key == "excludesfile" {
			set = &cfg.Entries[i]
		}
	}
	if set == nil {
		switch {
		case env["XDG_CONFIG_HOME"] != "":
			return filepath.Join(env["XDG_CONFIG_HOME"], "git", "ignore"), nil
		case env["HOME"] != "":
			return filepath.Join(env["HOME"], ".config", "git", "ignore"), nil
		}
		return "", nil
	}
	value := set.Value
	switch {
	case !set.HasValue:
		return "", fmt.Errorf("core.excludesFile in %s has no value", set.Origin)
	case value == "":
		return "", nil
	case strings.HasPrefix(value, "~/") && env["HOME"] != "":
		return filepath.Join(env["HOME"], value[2:]), nil
	case strings.HasPrefix(value, "~"), strings.HasPrefix(value, "%("):
		return "", fmt.Errorf("core.excludesFile %q: unsupported path form", value)
	}
	return absoluteIn(worktreePath, value), nil
}

func readExcludePatterns(path string) ([]gitignore.Pattern, error) {
	if path == "" || path == os.DevNull {
		return nil, nil
	}
	data, err := gitconfig.ReadRegularFile(path, maxExcludesFileSize)
	if errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read excludes file %s: %w", path, err)
	}
	var ps []gitignore.Pattern
	sc := bufio.NewScanner(bytes.NewReader(bytes.TrimPrefix(data, []byte("\ufeff"))))
	for sc.Scan() {
		if s := sc.Text(); !strings.HasPrefix(s, "#") && strings.TrimSpace(s) != "" {
			ps = append(ps, gitignore.ParsePattern(s, nil))
		}
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("read excludes file %s: %w", path, err)
	}
	return ps, nil
}
