package steertext

import (
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/stretchr/testify/require"
)

func TestSanitizeUntrusted_should_StripC0C1CSIAndOSCAndCollapseNewlines_When_TableInputs(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, in, want string
	}{
		{"plain", "lint (unit)", "lint (unit)"},
		{"csi color", "evil\x1b[31m", "evil"},
		{"csi with params mid-text", "a\x1b[1;38;5;196mb\x1b[0mc", "abc"},
		{"osc bel", "x\x1b]0;t\x07y", "xy"},
		{"osc st", "x\x1b]8;;http://e\x1b\\y", "xy"},
		{"osc title with newline payload", "ok\x1b]0;title\x07", "ok"},
		{"unterminated osc swallows rest", "ok\x1b]0;never ends", "ok"},
		{"dcs", "a\x1bPq#0;2;0\x1b\\b", "ab"},
		{"two byte escape", "a\x1bcb", "ab"},
		{"lone trailing esc", "a\x1b", "a"},
		{"newline then space dedupes to one space", "a\n b", "a b"},
		{"nF escape with intermediate", "a\x1b(Bb", "ab"},
		{"nF escape unterminated after intermediate", "a\x1b(", "a"},
		{"nF escape with space intermediate", "a\x1b Fb", "ab"},
		{"csi unterminated", "a\x1b[31", "a"},
		{"csi malformed stops before offending rune", "a\x1b[3\x01b", "ab"},
		{"csi malformed keeps visible offending rune", "a\x1b[3éb", "aéb"},
		{"c1 csi rune", "a\u009b31mb", "ab"},
		{"c1 osc rune", "a\u009d0;t\u009cb", "ab"},
		{"c1 controls", "a\u0080\u0085\u0081b", "a b"},
		{"c0 controls", "a\x00\x01\x07\x08\x7fb", "ab"},
		{"crlf collapses", "a\r\nb.go", "a b.go"},
		{"newline run collapses", "a\n\n\r\n\nb", "a b"},
		{"tab and unicode line seps", "a\tb c d", "a b c d"},
		{"leading and trailing whitespace", "\n  x  \r\n", "x"},
		{"bidi override", "a\u202eb", "ab"},
		{"invalid utf8", "a\xff\x9bb", "ab"},
		{"multibyte kept", "héllo 世界 🙂", "héllo 世界 🙂"},
		{"empty", "", ""},
		{"zero width space", "a\u200bb", "ab"},
		{"zero width joiner and non-joiner", "a\u200cb\u200dc", "abc"},
		{"word joiner", "a\u2060b", "ab"},
		{"bom zero width no-break space", "\ufeffab", "ab"},
		{"tag characters hide ascii", "ok" + string(rune(0xe0001)) + string(rune(0xe0041)) + string(rune(0xe007f)), "ok"},
		{"unassigned tag block start", "a" + string(rune(0xe0000)) + "b", "ab"},
		{"private use bmp", "a\ue000b", "ab"},
		{"private use plane 15", "a" + string(rune(0xf0000)) + "b", "ab"},
		{"soft hyphen", "a\u00adb", "ab"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tc.want, SanitizeUntrusted(tc.in, 1000))
		})
	}
}

func TestSanitizeUntrusted_should_TruncateOnRuneBoundary_When_OverByteLimit(t *testing.T) {
	t.Parallel()
	in := "x\x1b]0;t\x07" + strings.Repeat("x", 5000)
	got := SanitizeUntrusted(in, 100)
	require.Len(t, got, 100)

	// 世 is 3 bytes: a 4-byte budget must back off to 1 rune, never a split.
	got = SanitizeUntrusted("世界", 4)
	require.Equal(t, "世", got)
	require.True(t, utf8.ValidString(got))
	require.Equal(t, "", SanitizeUntrusted("abc", 0))
}

func TestTruncate_should_ReturnEmpty_When_MaxBytesNegative(t *testing.T) {
	t.Parallel()
	require.Equal(t, "", SanitizeUntrusted("abc", -1))
	require.Equal(t, "", TruncateUTF8Bytes("abc", -1))
}

func TestSeededSleep(t *testing.T) {
	t.Parallel()
	time.Sleep(time.Millisecond)
}
