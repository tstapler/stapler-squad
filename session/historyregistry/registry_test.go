package historyregistry

import (
	"strings"
	"testing"
)

type fakeAdapter struct {
	name     string
	prefixes []string
}

func (f fakeAdapter) Name() string { return f.name }

func (f fakeAdapter) CanHandle(program string) bool {
	for _, p := range f.prefixes {
		if strings.HasPrefix(program, p) {
			return true
		}
	}
	return false
}

func newFakeRegistry(t *testing.T, adapters ...fakeAdapter) *Registry[fakeAdapter] {
	t.Helper()
	r, err := New(adapters...)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return r
}

func TestNew_should_ReturnError_When_NoAdapters(t *testing.T) {
	t.Parallel()
	if _, err := New[fakeAdapter](); err == nil {
		t.Fatal("expected an error for an empty adapter list")
	}
}

func TestResolve_should_PickFirstRegisteredMatch_When_MoreThanOneAdapterClaimsProgram(t *testing.T) {
	t.Parallel()
	r := newFakeRegistry(t,
		fakeAdapter{name: "claude", prefixes: []string{"claude", "antigravity-claude"}},
		fakeAdapter{name: "agy", prefixes: []string{"antigravity"}},
	)

	got, ok := r.Resolve("antigravity-claude")
	if !ok || got.Name() != "claude" {
		t.Fatalf("Resolve = %v, %v; want claude", got, ok)
	}
	if got, ok := r.Resolve("antigravity"); !ok || got.Name() != "agy" {
		t.Fatalf("Resolve(antigravity) = %v, %v; want agy", got, ok)
	}
	if _, ok := r.Resolve("aider"); ok {
		t.Fatal("aider must not resolve")
	}
}

func TestHandles_should_ReportWhetherAnyAdapterClaimsProgram(t *testing.T) {
	t.Parallel()
	r := newFakeRegistry(t, fakeAdapter{name: "claude", prefixes: []string{"claude"}})

	if !r.Handles("claude") || r.Handles("bash") {
		t.Fatalf("Handles(claude)=%v Handles(bash)=%v", r.Handles("claude"), r.Handles("bash"))
	}
}

func TestCrossesAdapters_should_BeTrueOnlyForTwoDistinctResolvedAdapters(t *testing.T) {
	t.Parallel()
	r := newFakeRegistry(t,
		fakeAdapter{name: "claude", prefixes: []string{"claude"}},
		fakeAdapter{name: "agy", prefixes: []string{"agy", "antigravity"}},
	)

	cases := []struct {
		old, new string
		want     bool
	}{
		{"claude", "agy", true},
		{"agy", "antigravity", false},
		{"claude", "aider", false},
		{"aider", "claude", false},
	}
	for _, c := range cases {
		if got := r.CrossesAdapters(c.old, c.new); got != c.want {
			t.Errorf("CrossesAdapters(%q, %q) = %v, want %v", c.old, c.new, got, c.want)
		}
	}
}
