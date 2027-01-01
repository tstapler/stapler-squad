package classifier

import (
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/tstapler/stapler-squad/config"
)

// grepReachesCredential reports whether a Grep of a directory would search a known credential
// file that exists. Without a path the search starts in cwd.
func grepReachesCredential(input map[string]interface{}, cwd string) bool {
	root, _ := input["path"].(string)
	if root == "" {
		root = cwd
	}
	if root == "" {
		return false
	}
	glob, _ := input["glob"].(string)
	roots, _ := pathCandidates(root, cwd)
	for _, file := range credentialFiles() {
		if !globMayMatch(glob, filepath.Base(file)) {
			continue
		}
		names := []string{file}
		if real, ok := resolvePath(file); ok {
			names = append(names, real)
		}
		for _, r := range roots {
			if slices.ContainsFunc(names, func(name string) bool { return isBelow(name, r) }) {
				return true
			}
		}
	}
	return false
}

func isBelow(name, dir string) bool {
	rel, err := filepath.Rel(dir, name)
	return err == nil && filepath.IsLocal(rel)
}

// credentialFiles lists the Claude and app credential files present on this machine.
func credentialFiles() []string {
	var claudeDirs, appDirs, found []string
	if home, err := os.UserHomeDir(); err == nil {
		claudeDirs = append(claudeDirs, filepath.Join(home, ".claude"))
		appDirs = append(appDirs, filepath.Join(home, ".stapler-squad"), filepath.Join(home, ".config", "stapler-squad"))
		found = append(found, existing(filepath.Join(home, ".claude.json"))...)
	}
	if dir := os.Getenv("CLAUDE_CONFIG_DIR"); filepath.IsAbs(dir) {
		claudeDirs = append(claudeDirs, dir)
	}
	for _, dir := range claudeDirs {
		found = append(found, existing(filepath.Join(dir, ".credentials.json"), filepath.Join(dir, ".claude.json"))...)
	}
	if dir, err := config.GetConfigDir(); err == nil {
		appDirs = append(appDirs, dir)
	}
	for _, app := range appDirs {
		// Named instances and workspaces each keep their own stores.
		stores := []string{app}
		for _, group := range []string{"instances", "workspaces"} {
			for _, name := range entries(filepath.Join(app, group)) {
				stores = append(stores, filepath.Join(app, group, name))
			}
		}
		for _, store := range stores {
			for _, name := range entries(store) {
				// Stores hold thousands of entries; filter by name before any file system work.
				if classifyAppDir([]string{strings.ToLower(name)}) != credentialFile {
					continue
				}
				found = append(found, filepath.Join(store, name))
			}
			for _, name := range entries(filepath.Join(store, "auth")) {
				found = append(found, filepath.Join(store, "auth", name))
			}
		}
	}
	return found
}

func existing(paths ...string) []string {
	return slices.DeleteFunc(paths, func(p string) bool {
		_, err := os.Stat(p)
		return err != nil
	})
}

func entries(dir string) []string {
	list, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	names := make([]string, len(list))
	for i, e := range list {
		names[i] = e.Name()
	}
	return names
}

// globMayMatch is false only when the Grep glob certainly excludes a file of this name.
// Anything it cannot judge (negation, a bad pattern) counts as a match.
func globMayMatch(glob, name string) bool {
	patterns := splitGlobs(glob)
	if len(patterns) == 0 {
		return true
	}
	return slices.ContainsFunc(patterns, func(p string) bool {
		if strings.HasPrefix(p, "!") {
			return true
		}
		last := p[strings.LastIndex(p, "/")+1:]
		ok, err := path.Match(last, name)
		return ok || err != nil
	})
}

// splitGlobs splits on spaces and commas and expands {a,b} alternatives.
func splitGlobs(glob string) []string {
	var out []string
	depth, start := 0, 0
	for i, r := range glob + " " {
		switch {
		case r == '{':
			depth++
		case r == '}':
			depth--
		case depth <= 0 && (r == ' ' || r == ','):
			if i > start {
				out = append(out, expandBraces(glob[start:i])...)
			}
			start = i + 1
		}
	}
	return out
}

func expandBraces(p string) []string {
	open := strings.Index(p, "{")
	if open < 0 {
		return []string{p}
	}
	length := strings.Index(p[open:], "}")
	if length < 0 {
		return []string{p}
	}
	var out []string
	for _, alt := range strings.Split(p[open+1:open+length], ",") {
		out = append(out, expandBraces(p[:open]+alt+p[open+length+1:])...)
	}
	return out
}
