package github

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestRedactedSnippet_should_MaskCredentials(t *testing.T) {
	t.Parallel()
	for _, in := range []string{
		"bad Bearer ghp_x here", "ghp_abc123", "gho_a", "ghu_a", "ghs_a", "ghr_a",
		"github_pat_11AAA_bbb", "Authorization: token ghp_zzz", "Basic dXNlcjpwYXNzd29yZA==", "https://x-access-token:abc123@h/o/r.git",
	} {
		got := redactedSnippet([]byte(in), 300)
		if strings.Contains(got, "ghp_") || strings.Contains(got, "gho_") || strings.Contains(got, "ghu_") ||
			strings.Contains(got, "ghs_") || strings.Contains(got, "ghr_") || strings.Contains(got, "github_pat_") ||
			!strings.Contains(got, "[REDACTED]") || strings.Contains(got, "abc123") || strings.Contains(got, "dXNlcjpw") {
			t.Errorf("redactedSnippet(%q) = %q", in, got)
		}
	}
}

func TestRedactedSnippet_should_CapBytesWithoutSplittingRune(t *testing.T) {
	t.Parallel()
	got := redactedSnippet([]byte(strings.Repeat("é", 400)), 301)
	if len(got) > 301 || !utf8.ValidString(got) {
		t.Fatalf("len=%d valid=%v", len(got), utf8.ValidString(got))
	}
	if got := redactedSnippet([]byte(strings.Repeat("a", 500)), 300); len(got) != 300 {
		t.Fatalf("len=%d", len(got))
	}
}
