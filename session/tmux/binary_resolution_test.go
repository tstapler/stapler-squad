package tmux

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/stretchr/testify/assert"
)

func TestIsTmuxExecutableName(t *testing.T) {
	t.Parallel()
	cases := map[string]bool{
		"tmux":                        true,
		"tmux-bfeccb0d8d7a":           true,
		"tmux-":                       false,
		"tmux-sessionizer":            false,
		"tmux-mem-cpu-load":           false,
		"tmux-bfeccb0d8d7a.sh":        false,
		"tmux-bfeccb0d8d7a (deleted)": false,
		"tmuxd":                       false,
		"tymuxd":                      false,
		"bash":                        false,
		"":                            false,
	}
	for name, want := range cases {
		if got := isTmuxExecutableName(name); got != want {
			t.Errorf("isTmuxExecutableName(%q) = %v, want %v", name, got, want)
		}
	}
}

// The extracted embedded binary's name must stay recognised, or the client
// silently falls back to a mismatched tmux.
func TestIsTmuxExecutableName_AcceptsExtractBinaryOutput(t *testing.T) {
	t.Parallel()
	path, err := extractBinary(t.TempDir(), []byte("fake tmux"))
	if err != nil {
		t.Fatal(err)
	}
	if !isTmuxExecutableName(filepath.Base(path)) {
		t.Errorf("isTmuxExecutableName rejects extractBinary's own %q", filepath.Base(path))
	}
}

func TestTmuxSocketFilePath_EmptySocket_UsesDefaultName(t *testing.T) {
	t.Setenv("TMUX_TMPDIR", "")
	path, err := tmuxSocketFilePath("")
	if err != nil {
		t.Fatalf("tmuxSocketFilePath(\"\") error = %v", err)
	}
	want := filepath.Join("/tmp", "tmux-"+strconv.Itoa(os.Getuid()), "default")
	if path != want {
		t.Errorf("tmuxSocketFilePath(\"\") = %q, want %q", path, want)
	}
}

func TestTmuxSocketFilePath_NamedSocket(t *testing.T) {
	t.Setenv("TMUX_TMPDIR", "")
	path, err := tmuxSocketFilePath("my-socket")
	if err != nil {
		t.Fatalf("tmuxSocketFilePath(\"my-socket\") error = %v", err)
	}
	want := filepath.Join("/tmp", "tmux-"+strconv.Itoa(os.Getuid()), "my-socket")
	if path != want {
		t.Errorf("tmuxSocketFilePath(\"my-socket\") = %q, want %q", path, want)
	}
}

// TestTmuxSocketFilePath_HonorsTMUXTMPDIR guards the override tmux itself
// supports -- must not be hardcoded away in favor of the "/tmp" default.
func TestTmuxSocketFilePath_HonorsTMUXTMPDIR(t *testing.T) {
	t.Setenv("TMUX_TMPDIR", "/custom/tmpdir")
	path, err := tmuxSocketFilePath("")
	if err != nil {
		t.Fatalf("tmuxSocketFilePath(\"\") error = %v", err)
	}
	want := filepath.Join("/custom/tmpdir", "tmux-"+strconv.Itoa(os.Getuid()), "default")
	if path != want {
		t.Errorf("tmuxSocketFilePath(\"\") = %q, want %q", path, want)
	}
}

// TestResolveClientForSocket_TMUXBinEnvAlwaysWins guards the explicit
// operator override -- must short-circuit before any OS-level lookup.
func TestResolveClientForSocket_TMUXBinEnvAlwaysWins(t *testing.T) {
	t.Setenv("TMUX_BIN", "/custom/tmux/binary")
	if got := ResolveClientForSocket("anything"); got != "/custom/tmux/binary" {
		t.Errorf("ResolveClientForSocket() = %q, want the TMUX_BIN override", got)
	}
}

// TestResolveClientForSocket_TestMode_SkipsOSLookup is the regression test
// for the reason ResolveClientForSocket checks config.IsTestMode() at all:
// without it, every uncached socket triggers a real process-table scan
// (OS-native syscalls or /proc reads depending on platform) from ordinary
// unit tests that build a tmux command, making the whole suite slower and
// non-deterministic. Under test mode it must return Binary() immediately.
func TestResolveClientForSocket_TestMode_SkipsOSLookup(t *testing.T) {
	t.Setenv("TMUX_BIN", "")
	// config.IsTestMode() detects the test binary itself (see its doc
	// comment) -- already true for this test process, no setup needed.
	got := ResolveClientForSocket("some-socket-name-nothing-listens-on")
	if got != Binary() {
		t.Errorf("ResolveClientForSocket() under test mode = %q, want Binary() = %q", got, Binary())
	}
}

func TestVetTmuxOverride_should_RejectOnlyAnOlderTmux_When_APinIsKnown(t *testing.T) {
	t.Parallel()
	versions := map[string]string{
		"/pinned": "tmux 3.8", "/stale": "tmux 3.4", "/same": "tmux 3.8", "/rc": "tmux 3.8-rc",
		"/newer": "tmux 3.10", "/major": "tmux 4.0", "/next": "tmux next-3.7",
		"/master": "tmux master", "/broken": "",
		"/pinned-a": "tmux 3.6a", "/plain": "tmux 3.6", "/b": "tmux 3.6b",
	}
	version := func(bin string) string { return versions[bin] }

	cases := []struct {
		name, override, pinned string
		want                   string
	}{
		{"stale is ignored", "/stale", "/pinned", ""},
		{"older next- build is ignored", "/next", "/pinned", ""},
		{"missing letter suffix is older", "/plain", "/pinned-a", ""},
		{"same version", "/same", "/pinned", "/same"},
		{"release candidate of the pin", "/rc", "/pinned", "/rc"},
		{"newer minor compares numerically", "/newer", "/pinned", "/newer"},
		{"newer major", "/major", "/pinned", "/major"},
		{"later letter", "/b", "/pinned-a", "/b"},
		{"unparseable version is trusted", "/master", "/pinned", "/master"},
		{"version probe failed", "/broken", "/pinned", "/broken"},
		{"no pin", "/stale", "", "/stale"},
		{"unset", "", "/pinned", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, vetTmuxOverride(tc.override, tc.pinned, version))
		})
	}
}

// Not parallel: sets TMUX_BIN and the package's pin.
func TestBinary_should_IgnoreAnOlderTMUXBIN_When_TheBuildPinsATmux(t *testing.T) {
	dir := t.TempDir()
	fake := func(name, version string) string {
		path := filepath.Join(dir, name)
		require.NoError(t, os.WriteFile(path, []byte("#!/bin/sh\necho 'tmux "+version+"'\n"), 0o755))
		return path
	}
	pinned, stale := fake("tmux-pinned", "3.8"), fake("tmux-stale", "3.4")
	prev := pinnedTmuxPath
	pinnedTmuxPath = func() string { return pinned }
	t.Cleanup(func() { pinnedTmuxPath = prev })
	t.Setenv("TMUX_BIN", stale)

	assert.Empty(t, tmuxBinOverride())
	assert.NotEqual(t, stale, Binary())
	assert.NotEqual(t, stale, ResolveClientForSocket("irrelevant"))
}
