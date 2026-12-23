package main

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func ev(label, status string) string {
	return `{"id":{"testSummary":{"label":"` + label + `"}},"testSummary":{"overallStatus":"` + status + `"}}`
}

func TestFailedTests(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		bep  string
		want []string
	}{
		{"none", ev("//a:t", "PASSED"), nil},
		{"failed and timeout", ev("//b:t", "TIMEOUT") + "\n" + ev("//a:t", "FAILED") + "\n" + ev("//c:t", "PASSED"), []string{"//a:t", "//b:t"}},
		{"flaky is not failing", ev("//a:t", "FLAKY"), nil},
		{"build failure counts", ev("//a:t", "FAILED_TO_BUILD"), []string{"//a:t"}},
		{"a later PASSED does not hide a failure", ev("//a:t", "FAILED") + "\n" + ev("//a:t", "PASSED"), []string{"//a:t"}},
		{"halted and incomplete are not failures", ev("//a:t", "INCOMPLETE") + "\n" + ev("//b:t", "TOOL_HALTED_BEFORE_TESTING") + "\n" + ev("//c:t", "REMOTE_FAILURE"), nil},
		{"other events and blanks ignored", `{"id":{"progress":{}}}` + "\n\n" + ev("//a:t", "FAILED"), []string{"//a:t"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			got, err := FailedTests(strings.NewReader(c.bep))
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, c.want) {
				t.Fatalf("got %v want %v", got, c.want)
			}
		})
	}
	if _, err := FailedTests(strings.NewReader("{not json")); err == nil {
		t.Fatal("truncated BEP must be an error")
	}
}

func TestParseSelected(t *testing.T) {
	t.Parallel()
	got := ParseSelected(strings.NewReader("//a:t\njob:scanner\n\n  //b:t  \nwarning: x\n@r//c:t\n"))
	if want := []string{"//a:t", "//b:t", "@r//c:t"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v want %v", got, want)
	}
}

func TestCompare(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name             string
		failed, selected []string
		missed, covered  []string
	}{
		{"covered", []string{"//a:t"}, []string{"//a:t", "//b:t"}, nil, []string{"//a:t"}},
		{"missed", []string{"//a:t"}, []string{"//b:t"}, []string{"//a:t"}, nil},
		{"mixed", []string{"//a:t", "//b:t"}, []string{"//b:t"}, []string{"//a:t"}, []string{"//b:t"}},
		{"mode all covers everything", []string{"//a:t"}, []string{"//..."}, nil, []string{"//a:t"}},
		{"empty selection (mode none) misses", []string{"//a:t"}, nil, []string{"//a:t"}, nil},
		{"prefix is not a match", []string{"//a:t_extra"}, []string{"//a:t"}, []string{"//a:t_extra"}, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			v := Compare(c.failed, c.selected)
			if !reflect.DeepEqual(v.Missed, c.missed) || !reflect.DeepEqual(v.Covered, c.covered) {
				t.Fatalf("got %+v want missed=%v covered=%v", v, c.missed, c.covered)
			}
		})
	}
}

func TestReport(t *testing.T) {
	t.Parallel()
	sum, ann := Report(Verdict{Missed: []string{"//a:t", "//b:t"}, Covered: []string{"//c:t"}}, "x..y")
	if !strings.Contains(ann, "::warning title=Selector miss::selector miss: //a:t, //b:t") {
		t.Fatalf("annotation: %q", ann)
	}
	if !strings.Contains(sum, "covered: 1") || !strings.Contains(sum, "x..y") {
		t.Fatalf("summary: %q", sum)
	}
	sum, ann = Report(Verdict{Covered: []string{"//c:t"}}, "x..y")
	if ann != "" || strings.Contains(sum, "selector miss") {
		t.Fatalf("covered-only report must not warn: %q %q", sum, ann)
	}
}

func TestRunEndToEnd(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	bep := filepath.Join(dir, "bep.json")
	sel := filepath.Join(dir, "sel.txt")
	sumf := filepath.Join(dir, "summary.md")
	if err := os.WriteFile(bep, []byte(ev("//a:t", "FAILED")+"\n"+ev("//b:t", "FAILED")), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(sel, []byte("//b:t\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var out, errb bytes.Buffer
	if rc := run([]string{"-bep", bep, "-selected", sel, "-range", "p..q", "-summary", sumf}, &out, &errb); rc != 0 {
		t.Fatalf("rc=%d stderr=%s", rc, errb.String())
	}
	if !strings.Contains(out.String(), "selector miss: //a:t") || strings.Contains(out.String(), "selector miss: //a:t, //b:t") {
		t.Fatalf("stdout: %s", out.String())
	}
	if b, _ := os.ReadFile(sumf); !strings.Contains(string(b), "covered: 1") {
		t.Fatalf("summary file: %s", b)
	}
	if rc := run([]string{"-bep", bep}, &out, &errb); rc != 2 {
		t.Fatalf("missing -selected must be rc 2, got %d", rc)
	}
}
