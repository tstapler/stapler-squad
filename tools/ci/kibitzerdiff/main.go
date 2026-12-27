// Command kibitzerdiff runs kibitzer's per-file checkers on the files a diff touches and reports the
// findings that land on changed lines. It is advisory: findings never change the exit code.
//
//	kibitzerdiff -base <sha> -head <sha>   # run from the checkout of <head>
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// maxAnnotations is GitHub's per-step cap on warning annotations that are actually shown.
const maxAnnotations = 10

var (
	finding = regexp.MustCompile(`^(.+?):(\d+): (.*)$`)
	hunk    = regexp.MustCompile(`^@@ -\S+ \+(\d+)(?:,(\d+))? @@`)
)

// checkersFor names the per-file checkers for a path; nil means kibitzer has nothing to say about it.
func checkersFor(file string) []string {
	common := []string{"duplicate-code", "duplicate-code-cross-file"}
	switch path.Ext(file) {
	case ".go":
		c := append(common, "go-error-context", "go-blank-imports", "go-file-size", "file-complexity",
			"primitive-obsession", "syntax-rules", "comment-quality-go")
		if strings.HasSuffix(file, "_test.go") {
			c = append(c, "go-table-driven-test-candidate")
		}
		return c
	case ".ts":
		return append(common, "syntax-rules-typescript", "comment-quality-typescript", "typescript-file-size")
	case ".tsx":
		return append(common, "syntax-rules-tsx", "comment-quality-tsx", "tsx-file-size")
	case ".sh":
		return append(common, "comment-quality-bash", "bash-file-size")
	}
	return nil
}

// generated reports paths no one edits by hand.
func generated(file string) bool {
	return strings.HasPrefix(file, "gen/") || strings.Contains(file, "/gen/") || strings.HasPrefix(file, "third_party/") ||
		(strings.HasPrefix(file, "session/ent/") && !strings.HasPrefix(file, "session/ent/schema/"))
}

type lineRange struct{ first, last int }

// changedRanges reads the new-side line ranges from `git diff -U0` output.
func changedRanges(diff string) []lineRange {
	var out []lineRange
	for _, line := range strings.Split(diff, "\n") {
		m := hunk.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		first, _ := strconv.Atoi(m[1]) // the regexp admits digits only
		count := 1
		if m[2] != "" {
			count, _ = strconv.Atoi(m[2])
		}
		if count > 0 {
			out = append(out, lineRange{first, first + count - 1})
		}
	}
	return out
}

type report struct {
	checker, file, message string
	line                   int
}

// onChangedLines keeps the findings of one checker's output that point at a changed line.
func onChangedLines(checker, file, output string, ranges []lineRange) []report {
	var out []report
	for _, text := range strings.Split(output, "\n") {
		m := finding.FindStringSubmatch(text)
		if m == nil {
			continue
		}
		line, _ := strconv.Atoi(m[2]) // the regexp admits digits only
		for _, r := range ranges {
			if line >= r.first && line <= r.last {
				out = append(out, report{checker: checker, file: file, line: line, message: m[3]})
				break
			}
		}
	}
	return out
}

func git(args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	cmd.Stderr = os.Stderr
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("git %s: %w", strings.Join(args, " "), err)
	}
	return string(out), nil
}

// check runs one checker; kibitzer exits 1 when it has findings, so only other failures are errors.
func check(binary, checker, file string) (string, error) {
	out, err := exec.Command(binary, "check", "native", checker, file).Output()
	var exit *exec.ExitError
	if err != nil && (!errors.As(err, &exit) || exit.ExitCode() != 1) {
		return "", fmt.Errorf("kibitzer %s %s: %w", checker, file, err)
	}
	return string(out), nil
}

func write(w io.Writer, reports []report, files, failures int) {
	byChecker := map[string]int{}
	for _, r := range reports {
		byChecker[r.checker]++
	}
	names := make([]string, 0, len(byChecker))
	for n := range byChecker {
		names = append(names, n)
	}
	sort.Strings(names)
	fmt.Fprintf(w, "### kibitzer (advisory)\n\n%d findings on changed lines in %d files; %d checker errors.\n\n", len(reports), files, failures)
	for _, n := range names {
		fmt.Fprintf(w, "- %s: %d\n", n, byChecker[n])
	}
	fmt.Fprintln(w)
	for _, r := range reports {
		fmt.Fprintf(w, "    %s:%d [%s] %s\n", r.file, r.line, r.checker, r.message)
	}
}

// collect runs every applicable checker over the files added or changed between base and head.
func collect(binary, span string) (reports []report, files, failures int, err error) {
	names, err := git("diff", "--name-only", "--diff-filter=AMR", span)
	if err != nil {
		return nil, 0, 0, err
	}
	for _, file := range strings.Fields(names) {
		checkers := checkersFor(file)
		if checkers == nil || generated(file) {
			continue
		}
		diff, err := git("diff", "-U0", span, "--", file)
		if err != nil {
			return nil, 0, 0, err
		}
		ranges := changedRanges(diff)
		files++
		for _, c := range checkers {
			out, err := check(binary, c, file)
			if err != nil {
				fmt.Fprintln(os.Stderr, err)
				failures++
				continue
			}
			reports = append(reports, onChangedLines(c, file, out, ranges)...)
		}
	}
	return reports, files, failures, nil
}

func run(binary, span, summary string) error {
	reports, files, failures, err := collect(binary, span)
	if err != nil {
		return err
	}
	for _, r := range reports[:min(len(reports), maxAnnotations)] {
		fmt.Printf("::warning file=%s,line=%d,title=kibitzer %s::%s\n", r.file, r.line, r.checker, r.message)
	}
	write(os.Stdout, reports, files, failures)
	if summary == "" {
		return nil
	}
	f, err := os.OpenFile(summary, os.O_APPEND|os.O_WRONLY|os.O_CREATE, 0o600)
	if err != nil {
		return fmt.Errorf("opening the step summary: %w", err)
	}
	defer f.Close()
	write(f, reports, files, failures)
	return nil
}

func main() {
	base := flag.String("base", "", "base commit")
	head := flag.String("head", "HEAD", "head commit (must be checked out)")
	binary := flag.String("kibitzer", "kibitzer", "kibitzer binary")
	flag.Parse()
	if *base == "" {
		fmt.Println("kibitzerdiff: no base commit (not a pull request); nothing to check")
		return
	}
	if err := run(*binary, *base+"..."+*head, os.Getenv("GITHUB_STEP_SUMMARY")); err != nil {
		fmt.Fprintln(os.Stderr, "kibitzerdiff:", err)
		os.Exit(1)
	}
}
