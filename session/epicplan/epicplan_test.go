package epicplan

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

func goodPlan() []Child {
	return []Child{
		{ID: "c", Subtype: SubtypeContract},
		{ID: "t", Subtype: SubtypeTracerBullet},
		{ID: "s1", Subtype: SubtypeSlice, DependsOn: []string{"c"}},
		{ID: "s2", Subtype: SubtypeSlice, DependsOn: []string{"c", "s1"}},
	}
}

func TestValidatePlan_should_Accept_When_ContractTracerAndSlicesWellFormed(t *testing.T) {
	t.Parallel()
	if err := ValidatePlan(goodPlan()); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestValidatePlan_should_Reject_When_PlanIsMalformed(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		plan []Child
		want error
	}{
		{"empty", nil, ErrNoChildren},
		{"no contract", []Child{{ID: "t", Subtype: SubtypeTracerBullet}, {ID: "s", Subtype: SubtypeSlice}}, ErrMissingContract},
		{"no tracer", []Child{{ID: "c", Subtype: SubtypeContract}, {ID: "s", Subtype: SubtypeSlice, DependsOn: []string{"c"}}}, ErrMissingTracerBullet},
		{"contract blocked by sibling", []Child{
			{ID: "c", Subtype: SubtypeContract, DependsOn: []string{"t"}}, {ID: "t", Subtype: SubtypeTracerBullet},
		}, ErrFirstWaveBlocked},
		{"slice misses contract", []Child{
			{ID: "c", Subtype: SubtypeContract}, {ID: "t", Subtype: SubtypeTracerBullet}, {ID: "s", Subtype: SubtypeSlice},
		}, ErrSliceWithoutContract},
		{"cycle", []Child{
			{ID: "c", Subtype: SubtypeContract}, {ID: "t", Subtype: SubtypeTracerBullet},
			{ID: "a", Subtype: SubtypeSlice, DependsOn: []string{"c", "b"}},
			{ID: "b", Subtype: SubtypeSlice, DependsOn: []string{"c", "a"}},
		}, ErrDependencyCycle},
		{"unknown subtype", []Child{{ID: "x", Subtype: "bogus"}}, ErrUnknownSubtype},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if err := ValidatePlan(tc.plan); !errors.Is(err, tc.want) {
				t.Fatalf("got %v, want %v", err, tc.want)
			}
		})
	}
}

func TestDetectCycle_should_NameMembers_When_CycleExists(t *testing.T) {
	t.Parallel()
	got := DetectCycle([]Child{
		{ID: "a", DependsOn: []string{"b"}}, {ID: "b", DependsOn: []string{"a"}}, {ID: "ok"},
	})
	if strings.Join(got, ",") != "a,b" {
		t.Fatalf("members = %v, want [a b]", got)
	}
	var ce *CycleError
	err := ValidatePlan([]Child{
		{ID: "c", Subtype: SubtypeContract}, {ID: "t", Subtype: SubtypeTracerBullet},
		{ID: "a", Subtype: SubtypeSlice, DependsOn: []string{"c", "b"}}, {ID: "b", Subtype: SubtypeSlice, DependsOn: []string{"c", "a"}},
	})
	if !errors.As(err, &ce) || len(ce.Members) != 2 {
		t.Fatalf("want CycleError with 2 members, got %v", err)
	}
}

func TestDetectCycle_should_IgnoreExternalEdges(t *testing.T) {
	t.Parallel()
	if got := DetectCycle([]Child{{ID: "a", DependsOn: []string{"outside"}}}); got != nil {
		t.Fatalf("got %v, want nil", got)
	}
}

func TestValidatePlan_should_RejectDuplicateIDsAndOversizedPlans(t *testing.T) {
	t.Parallel()
	dup := append(goodPlan(), Child{ID: "t", Subtype: SubtypeSlice})
	if err := ValidatePlan(dup); !errors.Is(err, ErrDuplicateChild) {
		t.Fatalf("duplicate id: got %v, want ErrDuplicateChild", err)
	}
	big := goodPlan()
	for i := len(big); i <= MaxChildren; i++ {
		big = append(big, Child{ID: fmt.Sprintf("extra-%d", i)})
	}
	if err := ValidatePlan(big); !errors.Is(err, ErrTooManyChildren) {
		t.Fatalf("oversized plan: got %v, want ErrTooManyChildren", err)
	}
}

func TestOverlappingBoundaries_should_MatchEqualAndAncestorPaths(t *testing.T) {
	t.Parallel()
	cases := []struct {
		a, b []string
		want string
	}{
		{[]string{"server/a.go"}, []string{"server/a.go"}, "server/a.go"},
		{[]string{"server"}, []string{"server/a.go"}, "server"},
		{[]string{"server/a.go"}, []string{"./server"}, "server/a.go"},
		{[]string{"server2/a.go"}, []string{"server"}, ""},
		{[]string{"web/x"}, []string{"server"}, ""},
		{nil, []string{"server"}, ""},
		{[]string{"../etc"}, []string{"../etc"}, ""},
	}
	for i, tc := range cases {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			t.Parallel()
			if got := strings.Join(OverlappingBoundaries(tc.a, tc.b), ","); got != tc.want {
				t.Fatalf("got %q want %q", got, tc.want)
			}
		})
	}
}

func TestCapOrDefault_should_ClampToRange(t *testing.T) {
	t.Parallel()
	for in, want := range map[int]int{0: 3, -1: 3, 1: 1, 5: 5, 99: MaxConcurrencyCap} {
		if got := CapOrDefault(in); got != want {
			t.Errorf("CapOrDefault(%d) = %d, want %d", in, got, want)
		}
	}
}

func TestShouldSplit_should_FollowThreshold(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name              string
		rework, threshold int
		want              bool
	}{
		{"below default", 1, 0, false},
		{"at default", 2, 0, true},
		{"at explicit", 3, 3, true},
		{"below explicit", 2, 3, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := ShouldSplit(tc.rework, tc.threshold); got != tc.want {
				t.Fatalf("ShouldSplit(%d, %d) = %v, want %v", tc.rework, tc.threshold, got, tc.want)
			}
		})
	}
}

func TestBudgetExceeded_should_TreatNonPositiveBudgetAsUnlimited(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name         string
		used, budget int64
		want         bool
	}{
		{"unlimited", 100, 0, false},
		{"at budget", 100, 100, false},
		{"over budget", 101, 100, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := BudgetExceeded(tc.used, tc.budget); got != tc.want {
				t.Fatalf("BudgetExceeded(%d, %d) = %v, want %v", tc.used, tc.budget, got, tc.want)
			}
		})
	}
}

func TestAppendLog_should_CapAtFiftyKeepingFirstAndNewest(t *testing.T) {
	t.Parallel()
	raw := ""
	var err error
	for v := 1; v <= MaxPlanLogEntries+10; v++ {
		raw, err = AppendLog(raw, LogEntry{Version: v, Reason: "r", Timestamp: time.Unix(int64(v), 0).UTC()})
		if err != nil {
			t.Fatal(err)
		}
	}
	entries := ParseLog(raw)
	if len(entries) != MaxPlanLogEntries {
		t.Fatalf("len = %d, want %d", len(entries), MaxPlanLogEntries)
	}
	if entries[0].Version != 1 || entries[len(entries)-1].Version != MaxPlanLogEntries+10 {
		t.Fatalf("first=%d last=%d", entries[0].Version, entries[len(entries)-1].Version)
	}
	for i := 1; i < len(entries); i++ {
		if entries[i].Version <= entries[i-1].Version {
			t.Fatal("log must stay ordered")
		}
	}
}

func TestAppendLog_should_RecoverFromCorruptLogAndFillDefaults(t *testing.T) {
	t.Parallel()
	raw, err := AppendLog("{not json", LogEntry{Version: 2, Reason: strings.Repeat("x", 900)})
	if err != nil {
		t.Fatal(err)
	}
	entries := ParseLog(raw)
	if len(entries) != 1 || entries[0].Timestamp.IsZero() || len(entries[0].Reason) != maxLogReasonLen {
		t.Fatalf("unexpected entries: %+v", entries)
	}
	if !strings.Contains(raw, `"changed_children":[]`) {
		t.Fatalf("changed_children must serialize as [], got %s", raw)
	}
}

func TestNormalizeBoundary_should_RejectUnsafeEntries(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		"":                       "",
		"   ":                    "",
		".":                      "",
		"..":                     "",
		"../etc":                 "",
		"a\\b/c.go":              "a/b/c.go",
		"./a//b/":                "a/b",
		"/abs/path":              "abs/path",
		"a\x00b":                 "",
		"a\nb":                   "",
		strings.Repeat("x", 301): "",
		"a/../../b":              "",
	} {
		if got := NormalizeBoundary(in); got != want {
			t.Errorf("NormalizeBoundary(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestSanitizeText_should_StripControlsAndCutOnRuneBoundary(t *testing.T) {
	t.Parallel()
	if got := SanitizeText("a\nb\x00c\u2028d", 50); got != "a b c d" {
		t.Errorf("got %q", got)
	}
	if got := SanitizeText("héllo wörld", 4); got != "héll" {
		t.Errorf("rune cut: got %q", got)
	}
}
