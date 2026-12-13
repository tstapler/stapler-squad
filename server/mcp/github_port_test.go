package mcp

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	githubpkg "github.com/tstapler/stapler-squad/github"
	"github.com/tstapler/stapler-squad/server/mcp/internal/mcptest"
	"github.com/tstapler/stapler-squad/server/mcp/mcpkit"
)

func TestGitHubFromOptions_should_CarryCallersPort(t *testing.T) {
	t.Parallel()
	assert.Nil(t, GitHubFromOptions())
	fake := &mcptest.FakeGitHub{}
	assert.Same(t, fake, GitHubFromOptions(WithGitHub(fake)))
}

func TestNewCore_should_UseInjectedGitHub_ForImportGitHubIssue(t *testing.T) {
	t.Parallel()
	fake := &mcptest.FakeGitHub{Issue: &githubpkg.IssueResult{Number: 316, Title: "bug from fake", Body: "body", URL: "https://github.com/o/r/issues/316"}}
	s := NewCore(&mcptest.StubStore{}, nil, nil, mcptest.NewTestBacklogStorage(t), nil, nil, nil, nil, nil, WithGitHub(fake))

	res, err := s.GetTool("import_github_issue").Handler(context.Background(), mcptest.MakeToolReq(map[string]interface{}{"issue_url": "https://github.com/o/r/issues/316"}))

	require.NoError(t, err)
	assert.Contains(t, mcptest.ToolResultText(t, res), "bug from fake")
	assert.Equal(t, []string{"GetIssue:github.com:316"}, fake.Recorded())
}

func TestNewCore_should_ReportUnavailable_When_GitHubAbsent(t *testing.T) {
	t.Parallel()
	_, call := newCoreWithStorage(t, &mcptest.StubStore{})

	got := call("import_github_issue", map[string]interface{}{"issue_url": "https://github.com/o/r/issues/316"})

	assert.Equal(t, false, got["success"])
	assert.Equal(t, mcpkit.ErrUnavailable, mcptest.ResultErrField(got, "code"))
	assert.Contains(t, mcptest.ResultErrField(got, "message"), "GitHub access is not wired")
}
