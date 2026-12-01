package triage

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestDeriveChatItemTitle(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		message string
		want    string
	}{
		{"short single line", "Add dark mode", "Add dark mode"},
		{"multiline keeps only first line", "Add dark mode\nAlso fix the toggle", "Add dark mode"},
		{"truncates beyond max length", strings.Repeat("a", 100), strings.Repeat("a", chatDerivedTitleMaxLen)},
		{"trims surrounding whitespace on first line", "  Add dark mode  \nrest", "Add dark mode"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, deriveChatItemTitle(tt.message))
		})
	}
}
