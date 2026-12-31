// Command nogotwins fails when the tools/lint analyzer directories, the ANALYZERS list in
// tools/bzl/nogo/BUILD.bazel (which builds their nogo twins) and cmd/linter's imports disagree,
// so a new analyzer cannot run under make lint-custom but silently skip nogo, or the reverse.
//
// It also fails when a nogo_config.json exclude pattern skips a Go file that make lint-custom-pr
// does not lint, which would leave that file unchecked on pull requests.
//
// Usage: go run ./tools/bzl/nogotwins [-root <repo root>]
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

var (
	listBlock = regexp.MustCompile(`(?s)\nANALYZERS = \[(.*?)\n\]`)
	quoted    = regexp.MustCompile(`"([a-z0-9]+)"`)
	imported  = regexp.MustCompile(`"github\.com/tstapler/stapler-squad/tools/lint/([a-z0-9]+)"`)
	prRecipe  = regexp.MustCompile(`(?m)^lint-custom-pr:.*\n(?:\t.*\n)*?\t@?\$\(LINTER_BIN\) (.*)$`)
)

func main() {
	root := flag.String("root", ".", "repository root")
	flag.Parse()
	problems, err := check(*root)
	if err != nil {
		fmt.Fprintln(os.Stderr, "nogotwins:", err)
		os.Exit(2)
	}
	for _, p := range problems {
		fmt.Fprintln(os.Stderr, "nogotwins:", p)
	}
	if len(problems) > 0 {
		os.Exit(1)
	}
	fmt.Println("nogotwins: tools/lint, tools/bzl/nogo ANALYZERS and cmd/linter agree; nogo excludes only what lint-custom-pr lints")
}

func check(root string) ([]string, error) {
	dirs, err := filepath.Glob(filepath.Join(root, "tools/lint/*/analyzer.go"))
	if err != nil {
		return nil, err
	}
	var onDisk []string
	for _, d := range dirs {
		onDisk = append(onDisk, filepath.Base(filepath.Dir(d)))
	}
	build, err := os.ReadFile(filepath.Join(root, "tools/bzl/nogo/BUILD.bazel"))
	if err != nil {
		return nil, err
	}
	block := listBlock.FindSubmatch(build)
	if block == nil {
		return nil, fmt.Errorf("no ANALYZERS list in tools/bzl/nogo/BUILD.bazel")
	}
	inBuild := names(quoted, block[1])
	main, err := os.ReadFile(filepath.Join(root, "tools/lint/cmd/linter/main.go"))
	if err != nil {
		return nil, err
	}
	inLinter := names(imported, main)

	var problems []string
	problems = append(problems, diff("tools/lint/*/analyzer.go", onDisk, "tools/bzl/nogo ANALYZERS", inBuild)...)
	problems = append(problems, diff("tools/lint/*/analyzer.go", onDisk, "cmd/linter imports", inLinter)...)
	unlinted, err := checkExcludes(root)
	if err != nil {
		return nil, err
	}
	return append(problems, unlinted...), nil
}

// checkExcludes matches exclude patterns as rules_go does: unanchored (MatchString) against the
// source's path relative to the exec root, which for first-party files is the repo-relative path.
func checkExcludes(root string) ([]string, error) {
	src, err := os.ReadFile(filepath.Join(root, "tools/bzl/nogo/nogo_config.json"))
	if err != nil {
		return nil, err
	}
	var config map[string]struct {
		ExcludeFiles map[string]string `json:"exclude_files"`
	}
	if err := json.Unmarshal(src, &config); err != nil {
		return nil, fmt.Errorf("nogo_config.json: %w", err)
	}
	var excludes []*regexp.Regexp
	for _, c := range config {
		for pattern := range c.ExcludeFiles {
			re, err := regexp.Compile(pattern)
			if err != nil {
				return nil, fmt.Errorf("nogo_config.json: %w", err)
			}
			excludes = append(excludes, re)
		}
	}
	linted, err := prLintedDirs(root)
	if err != nil {
		return nil, err
	}
	var problems []string
	err = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			// testdata is built by neither linter; dot directories hold other checkouts and caches.
			if n := d.Name(); p != root && (strings.HasPrefix(n, ".") || n == "node_modules" || n == "testdata") {
				return filepath.SkipDir
			}
			return nil
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if !strings.HasSuffix(rel, ".go") || slices.ContainsFunc(linted, func(dir string) bool { return strings.HasPrefix(rel, dir) }) {
			return nil
		}
		for _, re := range excludes {
			if re.MatchString(rel) {
				problems = append(problems, fmt.Sprintf("%s is excluded from nogo by %q but make lint-custom-pr does not lint it", rel, re))
				break
			}
		}
		return nil
	})
	return problems, err
}

// prLintedDirs returns the directory prefixes lint-custom-pr lints natively, plus tools/lint, a
// separate module that no custom-lint path covers.
func prLintedDirs(root string) ([]string, error) {
	makefile, err := os.ReadFile(filepath.Join(root, "Makefile"))
	if err != nil {
		return nil, err
	}
	recipe := prRecipe.FindSubmatch(makefile)
	if recipe == nil {
		return nil, fmt.Errorf("no $(LINTER_BIN) line in the Makefile's lint-custom-pr recipe")
	}
	dirs := []string{"tools/lint/"}
	for _, arg := range strings.Fields(string(recipe[1])) {
		dirs = append(dirs, strings.TrimSuffix(strings.TrimPrefix(arg, "./"), "..."))
	}
	return dirs, nil
}

func names(re *regexp.Regexp, src []byte) []string {
	var out []string
	for _, m := range re.FindAllSubmatch(src, -1) {
		out = append(out, string(m[1]))
	}
	slices.Sort(out)
	return slices.Compact(out)
}

func diff(aName string, a []string, bName string, b []string) []string {
	var out []string
	for _, n := range a {
		if !slices.Contains(b, n) {
			out = append(out, fmt.Sprintf("analyzer %q is in %s but missing from %s", n, aName, bName))
		}
	}
	for _, n := range b {
		if !slices.Contains(a, n) {
			out = append(out, fmt.Sprintf("analyzer %q is in %s but missing from %s", n, bName, aName))
		}
	}
	return out
}
