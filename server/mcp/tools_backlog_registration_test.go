package mcp

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tstapler/stapler-squad/server/mcp/internal/mcptest"
)

func TestRegisterBacklogTools_should_RegisterLinkSessionToItemTool_When_ToolsRegistered(t *testing.T) {
	storage := mcptest.NewTestBacklogStorage(t)
	s := NewCore(&mcptest.StubStore{}, nil, nil, storage, nil, nil, nil, nil, nil)
	tools := s.ListTools()
	linkTool, hasLink := tools["link_session_to_item"]
	_, hasGetLinked := tools["get_linked_item"]
	require.True(t, hasLink, "link_session_to_item must be registered")
	assert.True(t, hasGetLinked, "get_linked_item must be registered")

	desc := linkTool.Tool.Description
	assert.Contains(t, desc, "ITEM_NOT_FOUND", "description must document the ITEM_NOT_FOUND constraint")
	assert.Contains(t, desc, "CONFLICT", "description must document the CONFLICT constraint")
	assert.Contains(t, desc, "FAILED_PRECONDITION", "description must document the FAILED_PRECONDITION constraint")
}
