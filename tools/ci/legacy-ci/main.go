// Command legacy-ci toggles the pull-request triggers of workflows retired by the Bazel cutover
// (project_plans/bazel-conversion/implementation/ci-cutover-plan.md, S1). A retired workflow keeps its whole
// pull_request block but targets the nonexistent branch ci-legacy-off, so it creates no checks; "on" points it
// back at main, restoring the old checks exactly.
package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

const offBranch = "ci-legacy-off"

// registry lists the retired workflows, relative to .github/workflows. Later cutover stages append to it.
var registry = []string{"mcp-integration.yml", "fallback-canary.yml", "build.yml"}

var branchesLine = regexp.MustCompile(`^(\s+branches:\s*\[\s*)(main|` + offBranch + `)(\s*\]\s*(#.*)?)$`)

// triggerBranch returns the index of the pull_request trigger's one-line `branches:` entry.
func triggerBranch(lines []string) (int, error) {
	in := false
	for i, l := range lines {
		switch {
		case strings.TrimRight(l, " ") == "  pull_request:":
			in = true
		case in && strings.TrimSpace(l) != "" && !strings.HasPrefix(l, "    ") && !strings.HasPrefix(strings.TrimSpace(l), "#"):
			in = false
		case in && branchesLine.MatchString(l):
			return i, nil
		}
	}
	return 0, fmt.Errorf("no `branches: [main]` or `branches: [%s]` line under pull_request", offBranch)
}

// state reports whether the legacy pull-request trigger is on.
func state(content string) (bool, error) {
	lines := strings.Split(content, "\n")
	i, err := triggerBranch(lines)
	if err != nil {
		return false, err
	}
	return branchesLine.FindStringSubmatch(lines[i])[2] == "main", nil
}

// set rewrites only the trigger's branch token.
func set(content string, on bool) (string, error) {
	lines := strings.Split(content, "\n")
	i, err := triggerBranch(lines)
	if err != nil {
		return "", err
	}
	branch := offBranch
	if on {
		branch = "main"
	}
	lines[i] = branchesLine.ReplaceAllString(lines[i], "${1}"+branch+"${3}")
	return strings.Join(lines, "\n"), nil
}

func run(args []string, dir string, workflows []string, out io.Writer) error {
	if len(args) != 1 || !slices.Contains([]string{"on", "off", "status"}, args[0]) {
		return fmt.Errorf("usage: legacy-ci on|off|status (run from the repository root)")
	}
	if len(workflows) == 0 {
		fmt.Fprintln(out, "no workflows are registered as retired yet")
		return nil
	}
	// Compute every rewrite before writing any, so one bad file cannot leave the set half toggled.
	updated := map[string]string{}
	for _, name := range workflows {
		path := filepath.Join(dir, name)
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if args[0] == "status" {
			on, err := state(string(raw))
			if err != nil {
				return fmt.Errorf("%s: %w", name, err)
			}
			fmt.Fprintf(out, "%s: legacy pull_request trigger %s\n", name, map[bool]string{true: "on", false: "off"}[on])
			continue
		}
		next, err := set(string(raw), args[0] == "on")
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		updated[path] = next
	}
	for path, content := range updated {
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			return err
		}
		fmt.Fprintf(out, "%s: legacy pull_request trigger %s\n", filepath.Base(path), args[0])
	}
	return nil
}

func main() {
	if err := run(os.Args[1:], filepath.Join(".github", "workflows"), registry, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "legacy-ci:", err)
		os.Exit(1)
	}
}
