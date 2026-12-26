// Command gatescope maps a diff to the CI gates that can change their result. Anything it does not
// recognize runs everything.
//
//	gatescope families -base <sha> -head <sha>   # go=, web=
//	gatescope packages -base <sha> -head <sha>   # lint_pkgs=, complexity_pkgs= (needs generated code)
//	gatescope shards -mode <m> -seconds <n>      # shards=[1,..]
//
// An empty -base (a push) selects everything. Output is key=value lines for $GITHUB_OUTPUT.
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"sort"
	"strings"
)

const everything = "./..."

const (
	maxShards = 4
	// shardSeconds is the planned spec time (on 3 workers) one e2e runner is given.
	shardSeconds = 240
)

// shards is the e2e shard count for a selection; mode all, or no estimate, takes every shard.
func shards(mode string, estimatedSeconds int) []int {
	n := maxShards
	if mode != "all" && estimatedSeconds > 0 {
		n = min(maxShards, (estimatedSeconds+shardSeconds-1)/shardSeconds)
	}
	out := make([]int, n)
	for i := range out {
		out[i] = i + 1
	}
	return out
}

// families reports which gate families a diff touches.
func families(files []string) (goGates, webGates bool) {
	for _, f := range files {
		switch {
		// The web gates walk the built UI against the server's auth exemption and static handler,
		// which compile against log and config/workspacepath.
		case strings.HasSuffix(f, ".go") && (strings.HasPrefix(f, "web-app/") ||
			strings.HasPrefix(f, "server/middleware/") || strings.HasPrefix(f, "server/web/") ||
			strings.HasPrefix(f, "log/") || strings.HasPrefix(f, "config/workspacepath/")):
			return true, true
		case strings.HasPrefix(f, "web-app/"):
			webGates = true
		case strings.HasSuffix(f, ".go") || f == "go.mod" || f == "go.sum":
			goGates = true
		default:
			return true, true
		}
	}
	return goGates, webGates
}

// globalForLint reports files whose effect on lint findings is not limited to their own package.
func globalForLint(f string) bool {
	switch f {
	case "go.mod", "go.sum", ".golangci.yml", ".golangci.yaml", "Makefile", "buf.yaml", "buf.gen.yaml",
		"tools/bzl/ent/ent_flags.txt": // changes the generated ent code
		return true
	}
	return strings.HasPrefix(f, "proto/") || strings.HasPrefix(f, ".github/") || strings.HasPrefix(f, "session/ent/schema/")
}

// noLintEffect reports files golangci-lint never reads.
func noLintEffect(f string) bool {
	for _, p := range []string{"docs/", "project_plans/", "web-app/", "website/", "tests/e2e/"} {
		if strings.HasPrefix(f, p) && !strings.HasSuffix(f, ".go") {
			return true
		}
	}
	switch path.Ext(f) {
	case ".md", ".txt", ".bzl", ".bazel", ".sh", ".py", ".ts", ".tsx":
		return true
	}
	return false
}

type pkg struct {
	ImportPath   string
	Imports      []string
	TestImports  []string
	XTestImports []string
}

// selectPackages returns the lint package arguments: full is every changed package plus its transitive
// importers (a finding depends only on a package and its dependencies), changed is the packages with
// changed files (the new-code gate only reports changed lines, whatever else the diff touches). Either is
// empty when no Go package is affected.
func selectPackages(files []string, module string, pkgs []pkg) (full, changed []string) {
	known := map[string]bool{}
	importers := map[string][]string{}
	for _, p := range pkgs {
		known[p.ImportPath] = true
		for _, group := range [][]string{p.Imports, p.TestImports, p.XTestImports} {
			for _, dep := range group {
				importers[dep] = append(importers[dep], p.ImportPath)
			}
		}
	}
	seeds := map[string]bool{}
	global := false
	for _, f := range files {
		global = global || globalForLint(f)
		switch {
		case strings.HasSuffix(f, ".go"):
			// A deleted package has no entry of its own but still has importers.
			seeds[path.Join(module, path.Dir(f))] = true
		case globalForLint(f), noLintEffect(f):
		case known[path.Join(module, path.Dir(f))]:
			seeds[path.Join(module, path.Dir(f))] = true // possibly embedded
		case strings.Contains(f, "/testdata/"):
		default:
			global = true
		}
	}
	reach := map[string]bool{}
	queue := make([]string, 0, len(seeds))
	for s := range seeds {
		queue = append(queue, s)
	}
	for len(queue) > 0 {
		p := queue[0]
		queue = queue[1:]
		if reach[p] {
			continue
		}
		reach[p] = true
		queue = append(queue, importers[p]...)
	}
	full = dirArgs(reach, known, module)
	if global {
		full = []string{everything}
	}
	return full, dirArgs(seeds, known, module)
}

func dirArgs(set, known map[string]bool, module string) []string {
	var out []string
	for p := range set {
		if !known[p] {
			continue
		}
		if p == module {
			out = append(out, ".")
			continue
		}
		out = append(out, "./"+strings.TrimPrefix(p, module+"/"))
	}
	sort.Strings(out)
	return out
}

func output(name string, args ...string) ([]byte, error) {
	cmd := exec.Command(name, args...)
	cmd.Stderr = os.Stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("%s %s: %w", name, strings.Join(args, " "), err)
	}
	return out, nil
}

// changedFiles returns nil for "unknown", which callers treat as everything.
func changedFiles(base, head string) []string {
	if base == "" {
		return nil
	}
	out, err := output("git", "diff", "--no-renames", "--name-only", base+"..."+head)
	if err != nil {
		fmt.Fprintln(os.Stderr, "gatescope: cannot diff, selecting everything:", err)
		return nil
	}
	return strings.Fields(string(out))
}

func listPackages() (module string, pkgs []pkg, err error) {
	mod, err := output("go", "list", "-m")
	if err != nil {
		return "", nil, err
	}
	out, err := output("go", "list", "-e", "-json=ImportPath,Imports,TestImports,XTestImports", "./...")
	if err != nil {
		return "", nil, err
	}
	dec := json.NewDecoder(bytes.NewReader(out))
	for {
		var p pkg
		if err := dec.Decode(&p); errors.Is(err, io.EOF) {
			break
		} else if err != nil {
			return "", nil, fmt.Errorf("decoding go list output: %w", err)
		}
		pkgs = append(pkgs, p)
	}
	return strings.TrimSpace(string(mod)), pkgs, nil
}

func run(mode, base, head string) error {
	files := changedFiles(base, head)
	switch mode {
	case "families":
		goGates, webGates := true, true
		if len(files) > 0 {
			goGates, webGates = families(files)
		}
		fmt.Printf("go=%t\nweb=%t\n", goGates, webGates)
	case "packages":
		full, changed := []string{everything}, []string{everything}
		if len(files) > 0 {
			module, pkgs, err := listPackages()
			if err != nil {
				fmt.Fprintln(os.Stderr, "gatescope: cannot list packages, selecting everything:", err)
			} else {
				full, changed = selectPackages(files, module, pkgs)
			}
		}
		fmt.Printf("lint_pkgs=%s\ncomplexity_pkgs=%s\n", strings.Join(full, " "), strings.Join(changed, " "))
	default:
		return fmt.Errorf("unknown mode %q (want families or packages)", mode)
	}
	return nil
}

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: gatescope families|packages -base <sha> -head <sha>")
		os.Exit(2)
	}
	fs := flag.NewFlagSet("gatescope", flag.ExitOnError)
	mode := fs.String("mode", "all", "e2e selection mode (shards)")
	seconds := fs.Int("seconds", 0, "planned e2e seconds (shards)")
	base := fs.String("base", "", "base commit; empty selects everything")
	head := fs.String("head", "HEAD", "head commit")
	_ = fs.Parse(os.Args[2:]) // ExitOnError
	if os.Args[1] == "shards" {
		out, err := json.Marshal(shards(*mode, *seconds))
		if err != nil {
			fmt.Fprintln(os.Stderr, "gatescope:", err)
			os.Exit(1)
		}
		fmt.Printf("shards=%s\n", out)
		return
	}
	if err := run(os.Args[1], *base, *head); err != nil {
		fmt.Fprintln(os.Stderr, "gatescope:", err)
		os.Exit(1)
	}
}
