package claudeproc

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestParseClaudeSessionID(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct{ output, want string }{
		"single object":       {`{"result":"ok","session_id":"abc"}`, "abc"},
		"stream, nested":      {"{\"type\":\"x\"}\n{\"data\":{\"session_id\":\"def\"}}", "def"},
		"inside an array":     {`{"items":[{"session_id":"ghi"}]}`, "ghi"},
		"non-string is unset": {`{"session_id":7}`, ""},
		"not JSON":            {"session_id: abc", ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, ParseClaudeSessionID(tc.output))
		})
	}
}
