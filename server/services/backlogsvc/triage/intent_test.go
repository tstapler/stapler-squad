package triage

import (
	"fmt"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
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

func TestParseBacklogItemIntent_should_UseAFreshSession_When_Calling(t *testing.T) {
	t.Parallel()
	pool := &fakeHeadlessPool{response: "{}"}
	h := &TriageHandlers{headlessPool: pool}

	_, err := h.ParseBacklogItemIntent(t.Context(), connect.NewRequest(&sessionv1.ParseBacklogItemIntentRequest{Message: "add a button"}))

	require.NoError(t, err)
	assert.True(t, pool.firstCall().opts.FreshSession)
}
