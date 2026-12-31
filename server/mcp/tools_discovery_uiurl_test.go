package mcp

import (
	"context"
	"testing"
	"time"

	mcpgo "github.com/mark3labs/mcp-go/mcp"
	mcpserver "github.com/mark3labs/mcp-go/server"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tstapler/stapler-squad/server/mcp/internal/mcptest"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/instance/fields"
)

// discoveredSessions calls all three discovery tools and returns each tool's raw JSON
// session objects, so absent keys are distinguishable from empty strings.
func discoveredSessions(t *testing.T, d *discoveryHandlers, id string) map[string]map[string]any {
	t.Helper()
	ctx := context.Background()
	call := func(h func(context.Context, mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error), args map[string]any) map[string]any {
		res, err := h(ctx, mcptest.MakeToolReq(args))
		require.NoError(t, err)
		return mcptest.ParseResult(t, res)
	}
	first := func(m map[string]any) map[string]any {
		list, ok := m["sessions"].([]any)
		require.True(t, ok)
		require.Len(t, list, 1)
		return list[0].(map[string]any)
	}
	detail, ok := call(d.getSession, map[string]any{"session_id": id})["session"].(map[string]any)
	require.True(t, ok)
	return map[string]map[string]any{
		"list_sessions":   first(call(d.listSessions, map[string]any{})),
		"search_sessions": first(call(d.searchSessions, map[string]any{"query": id})),
		"get_session":     detail,
	}
}

func TestDiscoveryTools_should_ReturnUIURLByStableID_When_PublicURLConfigured(t *testing.T) {
	t.Parallel()
	archivedAt := time.Now()
	cases := map[string]fields.Data{
		"active":     {Status: domain.Active},
		"hibernated": {Status: domain.Hibernated},
		"archived":   {Status: domain.Stopped, ArchivedAt: &archivedAt},
	}
	for name, data := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			data.Title, data.UUID, data.Path = "fix bug/1", "uuid-"+name, t.TempDir()
			store := &mcptest.StubStore{Instances: []*instance.Instance{instance.NewWithData(data)}}
			d := &discoveryHandlers{store: store, publicURL: "https://squad.example.com/app"}

			for tool, got := range discoveredSessions(t, d, data.Title) {
				assert.Equal(t, "https://squad.example.com/app/?session=uuid-"+name, got["ui_url"], tool)
			}
		})
	}
}

func TestDiscoveryTools_should_OmitUIURL_When_PublicURLUnusable(t *testing.T) {
	t.Parallel()
	for name, publicURL := range map[string]string{"unset": "", "not http": "javascript:alert(1)"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			store := &mcptest.StubStore{Instances: []*instance.Instance{makeInstance("plain", "", t.TempDir(), nil)}}

			for tool, got := range discoveredSessions(t, &discoveryHandlers{store: store, publicURL: publicURL}, "plain") {
				assert.NotContains(t, got, "ui_url", tool)
			}
		})
	}
}

// Not parallel: t.Setenv. Covers the env -> module -> handler wiring.
func TestNewDiscoveryModule_should_ReadPublicURLFromEnv_When_Registered(t *testing.T) {
	for name, tc := range map[string]struct{ env, want string }{
		"set":   {" https://squad.example.com ", "https://squad.example.com/?session=uuid-1"},
		"blank": {"   ", ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv(publicURLEnv, tc.env)
			inst := instance.NewWithData(fields.Data{Title: "wired", UUID: "uuid-1", Path: t.TempDir()})
			s := mcpserver.NewMCPServer("test", "0")
			newDiscoveryModule(&mcptest.StubStore{Instances: []*instance.Instance{inst}}).Register(s)

			res, err := s.GetTool("list_sessions").Handler(context.Background(), mcptest.MakeToolReq(map[string]any{}))
			require.NoError(t, err)

			got := mcptest.ParseResult(t, res)["sessions"].([]any)[0].(map[string]any)
			if tc.want == "" {
				assert.NotContains(t, got, "ui_url")
				return
			}
			assert.Equal(t, tc.want, got["ui_url"])
		})
	}
}
