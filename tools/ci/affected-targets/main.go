package main

import (
	"bytes"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr interface{ Write([]byte) (int, error) }) int {
	fs := flag.NewFlagSet("affected-targets", flag.ContinueOnError)
	fs.SetOutput(stderr)
	base := fs.String("base", "origin/main", "git ref to diff against (merge-base form base...HEAD)")
	fromFile := fs.String("name-status", "", "read `git diff --name-status` output from this file ('-' = stdin) instead of running git")
	root := fs.String("root", ".", "repository root")
	global := fs.String("global-inputs", "tools/bzl/global-inputs.txt", "GlobalInputs file")
	nonBazel := fs.String("non-bazel-inputs", "tools/bzl/non-bazel-inputs.txt", "non-Bazel inputs file")
	buildsOut := fs.String("builds-out", "", "also write every affected buildable rule (tests and non-tests, one per line) to this file")
	gatesOut := fs.String("gates-out", "", "also write `mode=` and per-advisory-step `name=true|false` lines (GITHUB_OUTPUT format) to this file")
	explain := fs.Bool("explain", false, "print each changed path's disposition to stderr")
	bazel := fs.String("bazel", envOr("BAZEL", "bazel"), "bazel binary")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	rules, err := loadRules(filepath.Join(*root, *global), filepath.Join(*root, *nonBazel))
	if err != nil {
		fmt.Fprintln(stderr, "affected-targets:", err)
		return 2
	}
	raw, err := nameStatus(*root, *base, *fromFile)
	if err != nil {
		fmt.Fprintln(stderr, "affected-targets:", err)
		return 2
	}
	changes, err := ParseNameStatus(bytes.NewReader(raw))
	if err != nil {
		fmt.Fprintln(stderr, "affected-targets:", err)
		return 2
	}
	res, disp := SelectExplained(changes, rules, &bazelGraph{root: *root, bazel: *bazel, base: *base, ignored: readBazelIgnore(*root)})
	if *explain {
		for _, c := range changes {
			fmt.Fprintf(stderr, "affected-targets: %-10s %s\n", disp[c.Path], c.Path)
		}
	}
	for _, t := range res.Targets {
		fmt.Fprintln(stdout, t)
	}
	if *gatesOut != "" {
		if err := os.WriteFile(*gatesOut, []byte(FormatGates(Gates(res, changes))), 0o644); err != nil {
			fmt.Fprintln(stderr, "affected-targets:", err)
			return 2
		}
	}
	if *buildsOut != "" {
		if err := os.WriteFile(*buildsOut, []byte(strings.Join(res.Builds, "\n")+"\n"), 0o644); err != nil {
			fmt.Fprintln(stderr, "affected-targets:", err)
			return 2
		}
	}
	for _, j := range res.Jobs {
		fmt.Fprintln(stdout, "job:"+j)
	}
	return 0
}

func envOr(k, d string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return d
}

func loadRules(globalPath, nonBazelPath string) (Rules, error) {
	var r Rules
	f, err := os.Open(globalPath)
	if err != nil {
		return r, err
	}
	defer f.Close()
	if r.Global, err = ParseGlobList(f); err != nil {
		return r, err
	}
	nb, err := os.Open(nonBazelPath)
	if err != nil {
		return r, err
	}
	defer nb.Close()
	r.NonBazel, err = ParseNonBazel(nb)
	return r, err
}

func nameStatus(root, base, from string) ([]byte, error) {
	switch from {
	case "":
		cmd := exec.Command("git", "-C", root, "diff", "--name-status", "-M", base+"...HEAD")
		return cmd.Output()
	case "-":
		var b bytes.Buffer
		_, err := b.ReadFrom(os.Stdin)
		return b.Bytes(), err
	}
	return os.ReadFile(from)
}

func readBazelIgnore(root string) []string {
	raw, err := os.ReadFile(filepath.Join(root, ".bazelignore"))
	if err != nil {
		return nil
	}
	var out []string
	for _, l := range strings.Split(string(raw), "\n") {
		if l = strings.TrimSpace(l); l != "" && !strings.HasPrefix(l, "#") {
			out = append(out, strings.TrimSuffix(l, "/"))
		}
	}
	return out
}

// bazelGraph answers Graph questions from the filesystem and `bazel query`.
type bazelGraph struct {
	root    string
	bazel   string
	base    string // the -base ref; DefinitionSeeds diffs BUILD files against its merge-base with HEAD
	memoKey string
	memo    map[string]string
	ignored []string
	scratch string                                                 // where the base worktree goes; the user cache dir when empty
	exec    func(dir, name string, args ...string) ([]byte, error) // test seam for DefinitionSeeds
}

func (g *bazelGraph) PackageOf(p string) (string, bool) {
	for _, ig := range g.ignored {
		if p == ig || strings.HasPrefix(p, ig+"/") {
			return "", false
		}
	}
	for dir := filepath.Dir(p); ; dir = filepath.Dir(dir) {
		for _, name := range []string{"BUILD.bazel", "BUILD"} {
			if st, err := os.Stat(filepath.Join(g.root, dir, name)); err == nil && !st.IsDir() {
				if dir == "." {
					return "//", true
				}
				return "//" + filepath.ToSlash(dir), true
			}
		}
		if dir == "." || dir == "/" {
			return "", false
		}
	}
}

func (g *bazelGraph) query(expr string, extra ...string) ([]string, error) {
	// A file, not an argument: an affected set of thousands of labels would near the argv limit.
	f, err := os.CreateTemp("", "affected-query-*")
	if err != nil {
		return nil, err
	}
	defer os.Remove(f.Name())
	if _, err := f.WriteString(expr); err != nil {
		return nil, err
	}
	f.Close()
	defer g.timed("query")()
	out, err := g.run(g.bazel, g.queryArgs(append(extra, "--output=label", "--query_file="+f.Name())...)...)
	if err != nil {
		return nil, err
	}
	lines := strings.Fields(string(out))
	sort.Strings(lines)
	return lines, nil
}

// queryArgs adds BAZEL_QUERY_ARGS (CI passes the build's --config so the query and the build can share one
// loaded graph in the Bazel server) to a query command.
func (g *bazelGraph) queryArgs(rest ...string) []string {
	args := append([]string{"query"}, strings.Fields(os.Getenv("BAZEL_QUERY_ARGS"))...)
	return append(append(args, "--keep_going=false"), rest...)
}

func (g *bazelGraph) timed(what string) func() {
	start := time.Now()
	return func() {
		fmt.Fprintf(os.Stderr, "affected-targets: %s took %s\n", what, time.Since(start).Round(time.Millisecond))
	}
}

func (g *bazelGraph) Ignored(p string) bool {
	for _, ig := range g.ignored {
		if p == ig || strings.HasPrefix(p, ig+"/") {
			return true
		}
	}
	return false
}

func (g *bazelGraph) InGraph(label string) bool {
	_, err := g.query(label)
	return err == nil
}

// rules returns every rule that depends on seeds, with its kind ("go_test"). rdeps over //... is the one
// expensive query (it walks the whole graph), so both Builds and Tests share one evaluation per seed set.
func (g *bazelGraph) rules(seeds []string) (map[string]string, error) {
	key := strings.Join(seeds, " ")
	if g.memoKey == key && g.memo != nil {
		return g.memo, nil
	}
	cmd := exec.Command(g.bazel, g.queryArgs("--output=label_kind",
		fmt.Sprintf(`kind(".* rule", rdeps(//..., set(%s)))`, key))...)
	cmd.Dir = g.root
	defer g.timed("rdeps")()
	out, err := cmd.Output()
	if err != nil {
		return nil, err
	}
	m := map[string]string{}
	for _, line := range strings.Split(string(out), "\n") {
		// "go_test rule //pkg:name"
		f := strings.Fields(line)
		if len(f) == 3 && f[1] == "rule" {
			m[f[2]] = f[0]
		}
	}
	g.memoKey, g.memo = key, m
	return m, nil
}

func (g *bazelGraph) Builds(seeds []string) ([]string, error) {
	m, err := g.rules(seeds)
	if err != nil {
		return nil, err
	}
	all := make([]string, 0, len(m))
	for l := range m {
		all = append(all, l)
	}
	sort.Strings(all)
	if len(all) == 0 {
		return nil, nil
	}
	manual, err := g.query(fmt.Sprintf(`attr(tags, manual, set(%s))`, strings.Join(all, " ")))
	if err != nil {
		return nil, err
	}
	skip := map[string]bool{}
	for _, l := range manual {
		skip[l] = true
	}
	var out []string
	for _, l := range all {
		if !skip[l] {
			out = append(out, l)
		}
	}
	return out, nil
}

func (g *bazelGraph) Tests(seeds []string) ([]string, error) {
	m, err := g.rules(seeds)
	if err != nil {
		return nil, err
	}
	var out []string
	for l, kind := range m {
		if strings.HasSuffix(kind, "_test") {
			out = append(out, l)
		}
	}
	sort.Strings(out)
	return out, nil
}
