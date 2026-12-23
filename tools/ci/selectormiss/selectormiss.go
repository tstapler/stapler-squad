// Package main reports a "selector miss": a test that failed on a main push although the PR-time
// selector (tools/ci/affected-targets) would not have selected it for that push's diff. Main runs
// //..., so such a failure is a change a PR could have merged green.
package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strings"
)

const allTargets = "//..."

// notFailing lists the testSummary overallStatus values that are not a test failure.
var notFailing = map[string]bool{"PASSED": true, "FLAKY": true, "NO_STATUS": true, "": true}

type bepEvent struct {
	ID struct {
		TestSummary *struct {
			Label string `json:"label"`
		} `json:"testSummary"`
	} `json:"id"`
	TestSummary *struct {
		OverallStatus string `json:"overallStatus"`
	} `json:"testSummary"`
}

// FailedTests returns the sorted labels whose last testSummary in the BEP is a failure. Unparseable
// lines are an error: a truncated file would hide failures.
func FailedTests(r io.Reader) ([]string, error) {
	last := map[string]string{}
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 1<<20), 64<<20)
	for n := 1; sc.Scan(); n++ {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var ev bepEvent
		if err := json.Unmarshal([]byte(line), &ev); err != nil {
			return nil, fmt.Errorf("BEP line %d: %w", n, err)
		}
		if ev.ID.TestSummary != nil && ev.TestSummary != nil {
			last[ev.ID.TestSummary.Label] = ev.TestSummary.OverallStatus
		}
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	var out []string
	for label, status := range last {
		if !notFailing[status] {
			out = append(out, label)
		}
	}
	sort.Strings(out)
	return out, nil
}

// ParseSelected reads affected-targets stdout: one label per line; `job:` lines and anything that is
// not a label are ignored.
func ParseSelected(r io.Reader) []string {
	var out []string
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 1<<20), 64<<20)
	for sc.Scan() {
		if l := strings.TrimSpace(sc.Text()); strings.HasPrefix(l, "//") || strings.HasPrefix(l, "@") {
			out = append(out, l)
		}
	}
	return out
}

// Verdict is the comparison of the failing labels with the selected set.
type Verdict struct {
	Missed  []string
	Covered []string
}

// Compare splits failed into those the selector would have chosen and those it would not. A
// selection containing //... (mode=all) covers everything. An empty selection covers nothing.
func Compare(failed, selected []string) Verdict {
	all := false
	set := map[string]bool{}
	for _, s := range selected {
		set[s] = true
		all = all || s == allTargets
	}
	var v Verdict
	for _, f := range failed {
		if all || set[f] {
			v.Covered = append(v.Covered, f)
		} else {
			v.Missed = append(v.Missed, f)
		}
	}
	return v
}

// Report renders the job-summary section and the workflow-command lines (a ::warning:: on a miss).
func Report(v Verdict, rng string) (summary, annotations string) {
	var s, a strings.Builder
	s.WriteString("### Selector soundness\n")
	fmt.Fprintf(&s, "Push range `%s`.\n\n", rng)
	if len(v.Missed) > 0 {
		fmt.Fprintf(&s, "**selector miss**: %d failing test(s) the PR selector would not have selected:\n\n", len(v.Missed))
		for _, m := range v.Missed {
			fmt.Fprintf(&s, "- `%s`\n", m)
		}
		fmt.Fprintf(&a, "::warning title=Selector miss::selector miss: %s\n", strings.Join(v.Missed, ", "))
	}
	if len(v.Covered) > 0 {
		fmt.Fprintf(&s, "\ncovered: %d failing test(s) the selector would have selected: %s\n", len(v.Covered), strings.Join(v.Covered, ", "))
	}
	return s.String(), a.String()
}
