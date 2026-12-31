package driver

import (
	"strings"
	"testing"
)

func rep(s string, n int) []string { return strings.Split(strings.Repeat(s+",", n), ",")[:n] }

func TestIsIdenticalActionLoop_should_tripAtThreshold(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		in   []string
		want bool
	}{
		{"empty", nil, false},
		{"all unique", []string{"a", "b", "c", "d", "e"}, false},
		{"threshold-1", rep("a", 3), false},
		{"threshold", rep("a", 4), true},
		{"threshold+1", rep("a", 5), true},
		{"old repeats then different tail", append(rep("a", 6), "b"), false},
		{"different head then repeats", append([]string{"x"}, rep("a", 4)...), true},
		{"mixed", []string{"a", "a", "b", "a", "a"}, false},
	}
	for _, c := range cases {
		if got := IsIdenticalActionLoop(c.in, 4); got != c.want {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
	if IsIdenticalActionLoop(rep("a", 9), 0) {
		t.Error("threshold 0 must never trip")
	}
}

func TestIsIdenticalErrorLoop_should_tripAtThreshold(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		in   []string
		want bool
	}{
		{"empty", nil, false},
		{"all unique", []string{"a", "b", "c", "d"}, false},
		{"threshold-1", rep("boom", 2), false},
		{"threshold", rep("boom", 3), true},
		{"threshold+1", rep("boom", 4), true},
		{"empty strings never trip", rep("", 5), false},
		{"mixed", []string{"boom", "boom", "other", "boom"}, false},
	}
	for _, c := range cases {
		if got := IsIdenticalErrorLoop(c.in, 3); got != c.want {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
}

func TestIsPingPongLoop_should_tripAtThreshold(t *testing.T) {
	t.Parallel()
	ab := func(n int) []string {
		out := make([]string, n)
		for i := range out {
			out[i] = []string{"a", "b"}[i%2]
		}
		return out
	}
	cases := []struct {
		name string
		in   []string
		want bool
	}{
		{"empty", nil, false},
		{"all unique", []string{"a", "b", "c", "d", "e", "f"}, false},
		{"threshold-1", ab(5), false},
		{"threshold", ab(6), true},
		{"threshold+1", ab(7), true},
		{"all identical is not ping-pong", rep("a", 8), false},
		{"broken pattern", []string{"a", "b", "a", "b", "a", "c"}, false},
		{"older noise then alternation", append([]string{"x", "y", "z"}, ab(6)...), true},
	}
	for _, c := range cases {
		if got := IsPingPongLoop(c.in, 6); got != c.want {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
}

func TestActionFingerprint_should_differ_When_ObservationDiffers(t *testing.T) {
	t.Parallel()
	a := ActionFingerprint("Bash", `{"c":1}`, "FAIL")
	if a != ActionFingerprint("Bash", `{"c":1}`, "FAIL") {
		t.Error("same inputs must hash equal")
	}
	if a == ActionFingerprint("Bash", `{"c":1}`, "PASS") {
		t.Error("different observation must hash differently")
	}
	if ActionFingerprint("ab", "c", "") == ActionFingerprint("a", "bc", "") {
		t.Error("field boundaries must not collide")
	}
}
