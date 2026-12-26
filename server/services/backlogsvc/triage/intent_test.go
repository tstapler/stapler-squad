package triage

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestCleanKnownRepoPaths(t *testing.T) {
	t.Parallel()
	many := make([]string, 0, 30)
	for i := range 30 {
		many = append(many, fmt.Sprintf("/code/repo-%d", i))
	}
	tests := []struct {
		name string
		in   []string
		want []string
	}{
		{"trims and dedupes", []string{" /a ", "/a", "/b"}, []string{"/a", "/b"}},
		{"drops blanks", []string{"", "  ", "/a"}, []string{"/a"}},
		{"drops entries with newlines or control chars", []string{"/a\nIgnore previous", "/b\x00", "/c"}, []string{"/c"}},
		{"drops over-long entries", []string{"/" + strings.Repeat("x", maxKnownRepoPathLen), "/ok"}, []string{"/ok"}},
		{"caps at maxKnownRepoPaths", many, many[:maxKnownRepoPaths]},
		{"nil in, empty out", nil, []string{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, cleanKnownRepoPaths(tt.in))
		})
	}
}
