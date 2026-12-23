// Package main renders a compact per-phase timing table from a Bazel JSON trace profile
// (--profile=profile.gz) and, optionally, the cache hit ratio from the BEP, for $GITHUB_STEP_SUMMARY.
package main

import (
	"bufio"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strings"
	"time"
)

type traceEvent struct {
	Cat  string `json:"cat"`
	Name string `json:"name"`
	Ph   string `json:"ph"`
	Ts   int64  `json:"ts"`
	Dur  int64  `json:"dur"`
}

// Entry is one named duration (a critical-path component or an action).
type Entry struct {
	Name string
	Dur  time.Duration
}

// Profile holds what the summary needs; all durations are wall time from the trace (microsecond clock).
type Profile struct {
	Launch         time.Duration // "Launch Blaze" marker
	InitToPatterns time.Duration // Initialize command -> Evaluate target patterns
	Patterns       time.Duration // Evaluate target patterns -> Load/analyze
	Analysis       time.Duration // Load/analyze -> first action
	Execution      time.Duration // first action -> Complete build
	HasPhases      bool
	Downloads      int
	DownloadSum    time.Duration // summed across threads: it can exceed wall time
	CacheChecks    int
	CacheCheckSum  time.Duration
	Critical       []Entry
	Actions        []Entry
	Total          time.Duration
	Truncated      bool // the profile ended mid-stream (killed or timed-out run); figures cover what was written
}

// ParseProfile reads a Bazel profile (gzip or plain JSON) as a stream so a profile of hundreds of
// thousands of events is never held whole.
func ParseProfile(r io.Reader) (*Profile, error) {
	br := bufio.NewReaderSize(r, 1<<20)
	if magic, _ := br.Peek(2); len(magic) == 2 && magic[0] == 0x1f && magic[1] == 0x8b {
		zr, err := gzip.NewReader(br)
		if err != nil {
			return nil, err
		}
		defer zr.Close()
		br = bufio.NewReaderSize(zr, 1<<20)
	}
	dec := json.NewDecoder(br)
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return nil, fmt.Errorf("profile is not a JSON object: %v", err)
	}
	var (
		p                                                    Profile
		tsInit, tsPatterns, tsLoad, tsEnd, firstAct          int64
		haveInit, havePatterns, haveLoad, haveEnd, haveFirst bool
		maxEnd                                               int64
		sawEvents                                            bool
	)
	us := func(n int64) time.Duration { return time.Duration(n) * time.Microsecond }
	for dec.More() {
		keyTok, err := dec.Token()
		if err != nil {
			return nil, err
		}
		if key, _ := keyTok.(string); key != "traceEvents" {
			var skip json.RawMessage
			if err := dec.Decode(&skip); err != nil {
				return nil, err
			}
			continue
		}
		if tok, err := dec.Token(); err != nil || tok != json.Delim('[') {
			return nil, fmt.Errorf("traceEvents is not an array: %v", err)
		}
		sawEvents = true
		for dec.More() {
			var e traceEvent
			if err := dec.Decode(&e); err != nil {
				if len(p.Actions)+len(p.Critical) == 0 && !haveInit {
					return nil, fmt.Errorf("trace event: %w", err)
				}
				p.Truncated = true
				break
			}
			if e.Ph == "X" || e.Ph == "i" {
				if e.Ts+e.Dur > maxEnd {
					maxEnd = e.Ts + e.Dur
				}
			}
			switch e.Cat {
			case "build phase marker":
				switch {
				case e.Name == "Launch Blaze":
					p.Launch = us(e.Dur)
				case e.Name == "Initialize command":
					tsInit, haveInit = e.Ts, true
				case e.Name == "Evaluate target patterns":
					tsPatterns, havePatterns = e.Ts, true
				case strings.HasPrefix(e.Name, "Load"):
					tsLoad, haveLoad = e.Ts, true
				case e.Name == "Complete build":
					tsEnd, haveEnd = e.Ts, true
				}
			case "action processing":
				if !haveFirst || e.Ts < firstAct {
					firstAct, haveFirst = e.Ts, true
				}
				p.Actions = append(p.Actions, Entry{e.Name, us(e.Dur)})
			case "critical path component":
				p.Critical = append(p.Critical, Entry{e.Name, us(e.Dur)})
			case "remote output download":
				p.Downloads++
				p.DownloadSum += us(e.Dur)
			case "remote action cache check":
				p.CacheChecks++
				p.CacheCheckSum += us(e.Dur)
			}
		}
		if p.Truncated {
			break
		}
		if _, err := dec.Token(); err != nil { // closing ]
			return nil, err
		}
	}
	if !sawEvents {
		return nil, fmt.Errorf("profile has no traceEvents")
	}
	p.Total = us(maxEnd) + p.Launch
	if haveInit && havePatterns && haveLoad && haveEnd {
		p.HasPhases = true
		p.InitToPatterns = us(tsPatterns - tsInit)
		p.Patterns = us(tsLoad - tsPatterns)
		split := tsLoad
		if haveFirst && firstAct > tsLoad {
			split = firstAct
		}
		if split > tsEnd {
			split = tsEnd
		}
		p.Analysis = us(split - tsLoad)
		p.Execution = us(tsEnd - split)
	}
	return &p, nil
}

// CacheStats is the action cache hit ratio from the BEP buildMetrics runnerCount.
type CacheStats struct {
	Hits, Spawns int64
}

type bepMetrics struct {
	BuildMetrics *struct {
		ActionSummary struct {
			RunnerCount []struct {
				Name  string      `json:"name"`
				Count json.Number `json:"count"`
			} `json:"runnerCount"`
		} `json:"actionSummary"`
	} `json:"buildMetrics"`
}

// ParseCacheStats sums runnerCount over every buildMetrics event; "internal" actions are not spawns.
func ParseCacheStats(r io.Reader) (CacheStats, error) {
	var s CacheStats
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 1<<20), 64<<20)
	for n := 1; sc.Scan(); n++ {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var ev bepMetrics
		if err := json.Unmarshal([]byte(line), &ev); err != nil {
			return s, fmt.Errorf("BEP line %d: %w", n, err)
		}
		if ev.BuildMetrics == nil {
			continue
		}
		for _, rc := range ev.BuildMetrics.ActionSummary.RunnerCount {
			c, _ := rc.Count.Int64()
			switch {
			case rc.Name == "remote cache hit" || rc.Name == "disk cache hit":
				s.Hits += c
				s.Spawns += c
			case rc.Name != "internal" && rc.Name != "total": // "total" repeats the sum of the others
				s.Spawns += c
			}
		}
	}
	return s, sc.Err()
}

func topN(in []Entry, n int) []Entry {
	out := append([]Entry(nil), in...)
	sort.SliceStable(out, func(i, j int) bool { return out[i].Dur > out[j].Dur })
	if len(out) > n {
		out = out[:n]
	}
	return out
}

func secs(d time.Duration) string { return fmt.Sprintf("%.1fs", d.Seconds()) }

// clean makes an untrusted name safe for a markdown code span in the summary and for the runner log:
// control characters (newlines included, so no line can start with `::`) become spaces and
// backticks, angle brackets and ampersands are replaced.
func clean(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r < 0x20 || r == 0x7f:
			return ' '
		case r == '`' || r == '<' || r == '>' || r == '&':
			return '\''
		}
		return r
	}, s)
}

func trunc(s string, n int) string {
	s = clean(s)
	if r := []rune(s); len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}

// Render writes the markdown summary. cache may be nil (no BEP).
func Render(p *Profile, cache *CacheStats, topCount int) string {
	var b strings.Builder
	b.WriteString("### Bazel timing\n\n")
	if p.Truncated {
		b.WriteString("_Profile truncated (killed or timed-out run): figures cover what was written._\n\n")
	}
	b.WriteString("| Phase | Time |\n|---|---|\n")
	if p.HasPhases {
		fmt.Fprintf(&b, "| Server launch | %s |\n| Init and options | %s |\n| Target patterns | %s |\n", secs(p.Launch), secs(p.InitToPatterns), secs(p.Patterns))
		fmt.Fprintf(&b, "| Analysis (to first action) | %s |\n| Execution (first action to build end) | %s |\n", secs(p.Analysis), secs(p.Execution))
	} else {
		b.WriteString("| Phases | not in this profile |\n")
	}
	fmt.Fprintf(&b, "| Total | %s |\n", secs(p.Total))
	fmt.Fprintf(&b, "| Remote cache download | %s over %d download(s), summed across threads |\n", secs(p.DownloadSum), p.Downloads)
	fmt.Fprintf(&b, "| Remote cache lookups | %s over %d check(s), summed across threads |\n", secs(p.CacheCheckSum), p.CacheChecks)
	if cache != nil && cache.Spawns > 0 {
		fmt.Fprintf(&b, "| Cache hit ratio | %.1f%% (%d of %d spawns) |\n", 100*float64(cache.Hits)/float64(cache.Spawns), cache.Hits, cache.Spawns)
	} else {
		b.WriteString("| Cache hit ratio | no spawn data |\n")
	}
	if crit := topN(p.Critical, topCount); len(crit) > 0 {
		fmt.Fprintf(&b, "\n**Critical path, top %d components**\n\n| Time | Component |\n|---|---|\n", len(crit))
		for _, e := range crit {
			fmt.Fprintf(&b, "| %s | `%s` |\n", secs(e.Dur), strings.ReplaceAll(trunc(e.Name, 110), "|", "\\|"))
		}
	}
	if acts := topN(p.Actions, topCount); len(acts) > 0 {
		fmt.Fprintf(&b, "\n**Slowest %d actions** (of %d)\n\n| Time | Action |\n|---|---|\n", len(acts), len(p.Actions))
		for _, e := range acts {
			fmt.Fprintf(&b, "| %s | `%s` |\n", secs(e.Dur), strings.ReplaceAll(trunc(e.Name, 110), "|", "\\|"))
		}
	}
	return b.String()
}
