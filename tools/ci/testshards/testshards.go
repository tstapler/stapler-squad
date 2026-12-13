// Command testshards prints the packages of one shard of a full-suite test run: main-ci.yml's
// coverage gate, or with -pr the Go test shards of build.yml. The last shard of a plan is a
// catch-all, so a new package under its roots is always tested. Balance: docs/reference/ci-job-budget.md.
package main

import (
	"errors"
	"fmt"
	"slices"
	"strings"
)

const module = "github.com/tstapler/stapler-squad/"

type shard struct {
	name string
	// patterns are module-relative packages; a "/..." suffix includes subpackages.
	// A shard with no patterns takes every package the others did not.
	patterns []string
}

// plan splits the packages `go list roots...` prints over shards.
type plan struct {
	roots  []string
	shards []shard
}

// sessionSlice holds the slowest session packages outside the real-tmux group.
var sessionSlice = []string{"session/artifacts/...", "session/backlog/...", "session/unfinished/..."}

var mainPlan = plan{
	// Everything main-ci.yml's coverage gate tests.
	roots: []string{"./server/...", "./session/...", "./config/..."},
	shards: []shard{
		// Fork real tmux servers at high fan-out, so they run in their own go test invocation.
		{name: "tmux", patterns: []string{"session", "session/mux", "session/sshtransport", "session/tmux"}},
		// Runs after "tmux" in the same job, which has the spare budget.
		{name: "session-slice", patterns: sessionSlice},
		{name: "rest"},
	},
}

var prPlan = plan{
	// build.yml's full-suite fallback: the whole module.
	roots: []string{"./..."},
	shards: []shard{
		{name: "session-slice", patterns: sessionSlice},
		// First match wins, so "session/..." is what session-slice left. tools evens out the shards.
		{name: "session", patterns: []string{"session/...", "tools/..."}},
		{name: "rest"},
	},
}

func matches(pattern, pkg string) bool {
	if prefix, ok := strings.CutSuffix(pattern, "/..."); ok {
		return pkg == module+prefix || strings.HasPrefix(pkg, module+prefix+"/")
	}
	return pkg == module+pattern
}

// assign returns the one shard that owns pkg and the pattern that claimed it ("" for the catch-all).
func assign(shards []shard, pkg string) (name, pattern string) {
	catchAll := ""
	for _, s := range shards {
		if i := slices.IndexFunc(s.patterns, func(p string) bool { return matches(p, pkg) }); i >= 0 {
			return s.name, s.patterns[i]
		}
		if len(s.patterns) == 0 {
			catchAll = s.name
		}
	}
	return catchAll, ""
}

// partition assigns every package to exactly one shard. A pattern that matches nothing is an
// error: a renamed package would otherwise move to the catch-all and unbalance the jobs.
func partition(shards []shard, pkgs []string) (map[string][]string, error) {
	out := map[string][]string{}
	used := map[string]bool{}
	for _, pkg := range pkgs {
		name, pattern := assign(shards, pkg)
		out[name] = append(out[name], pkg)
		used[name+" "+pattern] = true
	}
	var errs []error
	for _, s := range shards {
		for _, p := range s.patterns {
			if !used[s.name+" "+p] {
				errs = append(errs, fmt.Errorf("shard %q: pattern %q matches no package", s.name, p))
			}
		}
		if len(out[s.name]) == 0 {
			errs = append(errs, fmt.Errorf("shard %q is empty", s.name))
		}
	}
	return out, errors.Join(errs...)
}
