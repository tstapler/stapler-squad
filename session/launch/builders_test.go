package launch

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestClaudeBuilder_Matches(t *testing.T) {
	t.Parallel()
	cases := []struct {
		program string
		want    bool
	}{
		{"claude", true},
		{"/usr/local/bin/claude", true},
		{"env -u PROXY claude", true},
		{"aider", false},
		{"claude-squad", false},
		{"", false},
	}
	b := &claudeBuilder{}
	for _, tc := range cases {
		t.Run(tc.program, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, b.Matches(tc.program))
		})
	}
}

// Each program must reach its own builder; a swapped or dropped registry entry changes this.
func TestMatchBuilder_PicksTheProgramsOwnBuilder(t *testing.T) {
	t.Parallel()
	for program, want := range map[string]commandBuilder{
		"claude": &claudeBuilder{}, "pi": &piBuilder{}, "opencode": &opencodeBuilder{},
		"agy": &agyBuilder{}, "gemini": &geminiBuilder{},
	} {
		assert.IsType(t, want, matchBuilder(program), program)
	}
	assert.Nil(t, matchBuilder("aider"))
}
