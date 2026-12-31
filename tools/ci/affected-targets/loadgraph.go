package main

import (
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
)

// bzlLabel is the Bazel label of a workspace-relative file: "//dir:name", or "//:name" at the root.
func bzlLabel(rel string) string {
	if dir := path.Dir(rel); dir != "." {
		return "//" + dir + ":" + path.Base(rel)
	}
	return "//:" + path.Base(rel)
}

// loadGraph is the load() relation among the repository's .bzl files. rbuildfiles reports only BUILD files, so
// the .bzl-to-.bzl edges are parsed here.
type loadGraph struct {
	loadees map[string][]string // file -> .bzl files it loads
	loaders map[string][]string // file -> .bzl files that load it
}

func (g *bazelGraph) buildLoadGraph() (*loadGraph, error) {
	lg := &loadGraph{loadees: map[string][]string{}, loaders: map[string][]string{}}
	err := filepath.WalkDir(g.root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(g.root, p)
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			if n := d.Name(); n == ".git" || n == "node_modules" || strings.HasPrefix(n, "bazel-") || (rel != "." && g.Ignored(rel)) {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(rel, ".bzl") {
			return nil
		}
		raw, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		for _, st := range statementsCalling(string(raw), map[string]bool{"load": true}) {
			if to, ok := resolveLoad(firstString(st), path.Dir(rel)); ok {
				lg.loadees[rel] = append(lg.loadees[rel], to)
				lg.loaders[to] = append(lg.loaders[to], rel)
			}
		}
		return nil
	})
	return lg, err
}

// resolveLoad maps a load label to a workspace path; external labels do not resolve.
func resolveLoad(lbl, fromDir string) (string, bool) {
	switch {
	case strings.HasPrefix(lbl, "//"):
		pkg, name, found := strings.Cut(strings.TrimPrefix(lbl, "//"), ":")
		if !found {
			return "", false
		}
		return path.Join(pkg, name), true
	case strings.HasPrefix(lbl, ":"):
		return path.Join(fromDir, lbl[1:]), true
	}
	return "", false
}

// closure returns every file reachable from the reverse starts through loaders and from the forward starts
// through loadees, the starts included.
func (lg *loadGraph) closure(reverse, forward []string) []string {
	files := map[string]bool{}
	walk := func(starts []string, edges map[string][]string) {
		stack := append([]string(nil), starts...)
		seen := map[string]bool{}
		for len(stack) > 0 {
			f := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			if seen[f] {
				continue
			}
			seen[f], files[f] = true, true
			stack = append(stack, edges[f]...)
		}
	}
	walk(reverse, lg.loaders)
	walk(forward, lg.loadees)
	out := make([]string, 0, len(files))
	for f := range files {
		out = append(out, f)
	}
	sort.Strings(out)
	return out
}
