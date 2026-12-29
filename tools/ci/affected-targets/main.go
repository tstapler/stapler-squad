package main

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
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
	graph := &bazelGraph{root: *root, bazel: *bazel, base: *base, ignored: readBazelIgnore(*root)}
	res, disp := SelectExplained(changes, rules, graph)
	res.Failed = res.Failed || graph.queryFailed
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
	graph   *ruleGraph
	ignored []string
	// queryFailed records an InGraph probe that broke, which would otherwise read as "not in the graph".
	queryFailed bool
	scratch     string                                                 // where the base worktree goes; the user cache dir when empty
	exec        func(dir, name string, args ...string) ([]byte, error) // test seam for DefinitionSeeds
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

// bazelQueryError is bazel's exit code for a query that ran and failed, such as on an unknown label.
const bazelQueryError = 7

func (g *bazelGraph) InGraph(label string) bool {
	_, err := g.query(label)
	var exit interface{ ExitCode() int }
	if err != nil && !(errors.As(err, &exit) && exit.ExitCode() == bazelQueryError) {
		g.queryFailed = true
	}
	return err == nil
}

// rules returns every non-manual rule that depends on seeds, with its kind ("go_test"). Manual rules are left out
// because //... skips them, and naming one explicitly would build it anyway. A seed the graph does not know is
// an error (the caller then selects //...) unless Bazel can name it, such as an exported file nothing reads.
func (g *bazelGraph) rules(seeds []string) (map[string]string, error) {
	if g.graph == nil {
		done := g.timed("graph query")
		out, err := g.run(g.bazel, g.queryArgs("--output=streamed_jsonproto", "//...:all")...)
		done()
		if err != nil {
			return nil, err
		}
		if g.graph, err = parseRuleGraph(out); err != nil {
			return nil, err
		}
	}
	// A reference left dangling by the diff does not fail this query as rdeps did; pr-guards' `build --nobuild //...`
	// is what turns such a PR red.
	for _, s := range seeds {
		pkg, all := strings.CutSuffix(s, ":all")
		seen := g.graph.known(s) || (all && len(g.graph.packages[pkg]) > 0)
		if !seen && !g.InGraph(s) {
			return nil, fmt.Errorf("%s is not in the build graph", s)
		}
	}
	out := g.graph.dependents(seeds)
	// The one edge the main-repo graph cannot show: rules_go's nogo alias points back at our analyzer, which every
	// Go compile runs.
	if module := g.readModuleText(); strings.Contains(module, "go_sdk.nogo(") {
		m := nogoLabel.FindStringSubmatch(module)
		if m == nil || g.graph.kinds[m[1]] == "" {
			return nil, fmt.Errorf("%w: cannot tell which target go_sdk.nogo names", errWiden)
		}
		if _, ok := out[m[1]]; ok {
			return nil, fmt.Errorf("%w: %s reaches every Go compile", errWiden, m[1])
		}
	}
	return out, nil
}

var nogoLabel = regexp.MustCompile(`go_sdk\.nogo\(\s*nogo\s*=\s*"(//[^"]+)"`)

func (g *bazelGraph) Builds(seeds []string) ([]string, error) {
	m, err := g.rules(seeds)
	if err != nil {
		return nil, err
	}
	return sortedKeys(m), nil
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
