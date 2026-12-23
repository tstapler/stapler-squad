package main

import (
	"bytes"
	"compress/gzip"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const sampleTrace = `{"otherData":{"bazel_version":"x"},"traceEvents":[
{"ph":"M","name":"thread_name","pid":1,"tid":0,"args":{"name":"Critical Path"}},
{"cat":"build phase marker","name":"Launch Blaze","ph":"X","ts":-2000000,"dur":2000000},
{"cat":"build phase marker","name":"Initialize command","ph":"i","ts":0},
{"cat":"build phase marker","name":"Evaluate target patterns","ph":"i","ts":1000000},
{"cat":"build phase marker","name":"Load, analyze dependencies and build artifacts","ph":"i","ts":3000000},
{"cat":"action processing","name":"GoCompilePkg a.a","ph":"X","ts":8000000,"dur":4000000},
{"cat":"action processing","name":"GoLink b","ph":"X","ts":9000000,"dur":9000000},
{"cat":"action processing","name":"Genrule c","ph":"X","ts":9500000,"dur":1000000},
{"cat":"critical path component","name":"action 'slow'","ph":"X","ts":8000000,"dur":7000000},
{"cat":"critical path component","name":"action 'fast'","ph":"X","ts":8000000,"dur":1000000},
{"cat":"critical path component","name":"action 'mid'","ph":"X","ts":8000000,"dur":3000000},
{"cat":"remote output download","name":"download outputs","ph":"X","ts":9000000,"dur":2000000},
{"cat":"remote output download","name":"download outputs","ph":"X","ts":9100000,"dur":1000000},
{"cat":"remote action cache check","name":"check cache hit","ph":"X","ts":4000000,"dur":500000},
{"cat":"build phase marker","name":"Complete build","ph":"i","ts":20000000}
]}`

func gz(t *testing.T, s string) io.Reader {
	t.Helper()
	var b bytes.Buffer
	w := gzip.NewWriter(&b)
	if _, err := w.Write([]byte(s)); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return &b
}

func TestParseProfilePhases(t *testing.T) {
	t.Parallel()
	for name, r := range map[string]io.Reader{"gzip": gz(t, sampleTrace), "plain": strings.NewReader(sampleTrace)} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			p, err := ParseProfile(r)
			if err != nil {
				t.Fatal(err)
			}
			want := map[string][2]time.Duration{
				"launch":    {p.Launch, 2 * time.Second},
				"init":      {p.InitToPatterns, 1 * time.Second},
				"patterns":  {p.Patterns, 2 * time.Second},
				"analysis":  {p.Analysis, 5 * time.Second}, // 3s -> first action at 8s
				"execution": {p.Execution, 12 * time.Second},
				"download":  {p.DownloadSum, 3 * time.Second},
				"lookups":   {p.CacheCheckSum, 500 * time.Millisecond},
				"total":     {p.Total, 22 * time.Second},
			}
			for k, v := range want {
				if v[0] != v[1] {
					t.Errorf("%s = %v, want %v", k, v[0], v[1])
				}
			}
			if !p.HasPhases || p.Downloads != 2 || p.CacheChecks != 1 || len(p.Actions) != 3 || len(p.Critical) != 3 {
				t.Errorf("counts: %+v", p)
			}
		})
	}
}

func TestParseProfileMissingPhasesAndErrors(t *testing.T) {
	t.Parallel()
	p, err := ParseProfile(strings.NewReader(`{"traceEvents":[{"cat":"action processing","name":"x","ph":"X","ts":5,"dur":10}]}`))
	if err != nil || p.HasPhases {
		t.Fatalf("no markers must parse without phases: %v %+v", err, p)
	}
	for name, in := range map[string]string{
		"not an object": `[1]`,
		"no events":     `{"otherData":{}}`,
		"truncated":     `{"traceEvents":[{"cat":"x"`,
		"empty":         ``,
	} {
		if _, err := ParseProfile(strings.NewReader(in)); err == nil {
			t.Errorf("%s: want error", name)
		}
	}
}

func TestRender(t *testing.T) {
	t.Parallel()
	p, err := ParseProfile(strings.NewReader(sampleTrace))
	if err != nil {
		t.Fatal(err)
	}
	out := Render(p, &CacheStats{Hits: 3, Spawns: 4}, 2)
	for _, want := range []string{"| Analysis (to first action) | 5.0s |", "| Execution (first action to build end) | 12.0s |", "75.0% (3 of 4 spawns)", "Critical path, top 2", "Slowest 2 actions** (of 3)"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	if strings.Index(out, "action 'slow'") > strings.Index(out, "action 'mid'") || strings.Contains(out, "action 'fast'") {
		t.Errorf("critical path must be the top 2 by duration, descending:\n%s", out)
	}
	if !strings.Contains(out, "GoLink b") || strings.Contains(out, "Genrule c") {
		t.Errorf("slowest actions must be top 2:\n%s", out)
	}
	if !strings.Contains(Render(p, nil, 2), "| Cache hit ratio | no spawn data |") {
		t.Error("nil cache stats must say so")
	}
	if got := Render(&Profile{}, nil, 2); !strings.Contains(got, "not in this profile") {
		t.Errorf("no-phase render: %s", got)
	}
}

func TestParseCacheStats(t *testing.T) {
	t.Parallel()
	bep := `{"id":{"buildMetrics":{}},"buildMetrics":{"actionSummary":{"runnerCount":[{"name":"remote cache hit","count":"6"},{"name":"disk cache hit","count":"2"},{"name":"linux-sandbox","count":"12"},{"name":"internal","count":"100"}]}}}
{"progress":{}}`
	s, err := ParseCacheStats(strings.NewReader(bep))
	if err != nil || s.Hits != 8 || s.Spawns != 20 {
		t.Fatalf("got %+v err=%v", s, err)
	}
	if _, err := ParseCacheStats(strings.NewReader("{bad")); err == nil {
		t.Fatal("bad BEP must error")
	}
}

func TestRunEndToEnd(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	prof := filepath.Join(dir, "p.json")
	if err := os.WriteFile(prof, []byte(sampleTrace), 0o644); err != nil {
		t.Fatal(err)
	}
	var out, errb bytes.Buffer
	if rc := run([]string{"-profile", prof, "-bep", filepath.Join(dir, "missing")}, &out, &errb); rc != 0 || !strings.Contains(out.String(), "### Bazel timing") {
		t.Fatalf("rc=%d out=%s err=%s", rc, out.String(), errb.String())
	}
	if rc := run([]string{"-profile", filepath.Join(dir, "none")}, &out, &errb); rc != 2 {
		t.Fatalf("missing profile rc=%d", rc)
	}
}
