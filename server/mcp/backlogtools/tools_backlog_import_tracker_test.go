package backlogtools

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/server/mcp/internal/mcptest"
	"github.com/tstapler/stapler-squad/session"
	"github.com/tstapler/stapler-squad/session/itemsources"
)

func importedItemID(t *testing.T, text string) string {
	t.Helper()
	var id string
	_, err := fmt.Sscanf(text, "Imported backlog item %s", &id)
	require.NoError(t, err)
	return strings.TrimSuffix(id, ":")
}

func TestImportLinearIssue_should_CreateItemFromIssue(t *testing.T) {
	storage := mcptest.NewTestBacklogStorage(t)
	var gotID string
	h := &BacklogHandlers{storage: storage, refParser: testRefParser{}, fetchLinearIssue: func(_ context.Context, id string) (session.ExternalItem, error) {
		gotID = id
		return session.ExternalItem{ExternalID: "ENG-123", Title: "Fix login", Description: "body", Labels: []string{"bug"}, Priority: 5, URL: "https://linear.app/acme/issue/ENG-123/fix-login"}, nil
	}}
	res, err := h.importLinearIssue(context.Background(), mcptest.MakeToolReq(map[string]interface{}{"issue_url": "https://linear.app/acme/issue/ENG-123/fix-login"}))
	require.NoError(t, err)
	assert.Equal(t, "ENG-123", gotID)

	item, err := storage.GetBacklogItem(context.Background(), importedItemID(t, mcptest.ToolText(t, res)))
	require.NoError(t, err)
	assert.Equal(t, "Fix login", item.Title)
	assert.Equal(t, "ENG-123", item.ExternalID)
	assert.Equal(t, "https://linear.app/acme/issue/ENG-123/fix-login", item.ExternalURL)
	assert.Equal(t, 5, item.Priority)
	assert.Contains(t, item.Notes, "Linear")
}

func TestImportLinearIssue_should_RejectBadInput_And_SurfaceFetchErrors(t *testing.T) {
	h := &BacklogHandlers{storage: mcptest.NewTestBacklogStorage(t), refParser: testRefParser{}, fetchLinearIssue: func(context.Context, string) (session.ExternalItem, error) {
		return session.ExternalItem{}, errors.New("linear: authentication failed (401)")
	}}
	for _, args := range []map[string]interface{}{{}, {"issue_url": "https://example.com/x"}} {
		res, err := h.importLinearIssue(context.Background(), mcptest.MakeToolReq(args))
		require.NoError(t, err)
		assert.False(t, mcptest.ParseResult(t, res)["success"].(bool), "%v", args)
	}
	res, err := h.importLinearIssue(context.Background(), mcptest.MakeToolReq(map[string]interface{}{"issue_url": "ENG-1"}))
	require.NoError(t, err)
	assert.False(t, mcptest.ParseResult(t, res)["success"].(bool))
	assert.Contains(t, mcptest.ToolText(t, res), "authentication failed")
}

func TestImportJiraIssue_should_CreateItemFromURL_And_BareKeyWithBaseURL(t *testing.T) {
	storage := mcptest.NewTestBacklogStorage(t)
	var gotBase, gotKey string
	h := &BacklogHandlers{storage: storage, refParser: testRefParser{}, fetchJiraIssue: func(_ context.Context, r JiraIssueRef) (session.ExternalItem, error) {
		gotBase, gotKey = r.BaseURL, r.Key
		return session.ExternalItem{ExternalID: r.Key, Title: "Crash", Description: "stack", Priority: 4, URL: r.BaseURL + "/browse/" + r.Key}, nil
	}}

	res, err := h.importJiraIssue(context.Background(), mcptest.MakeToolReq(map[string]interface{}{"issue_url": "https://acme.atlassian.net/browse/ENG-9"}))
	require.NoError(t, err)
	assert.Equal(t, "https://acme.atlassian.net", gotBase)
	assert.Equal(t, "ENG-9", gotKey)
	item, err := storage.GetBacklogItem(context.Background(), importedItemID(t, mcptest.ToolText(t, res)))
	require.NoError(t, err)
	assert.Equal(t, "https://acme.atlassian.net/browse/ENG-9", item.ExternalURL)

	res, err = h.importJiraIssue(context.Background(), mcptest.MakeToolReq(map[string]interface{}{"issue_url": "ENG-10", "base_url": "https://other.atlassian.net"}))
	require.NoError(t, err)
	assert.Contains(t, mcptest.ToolText(t, res), "Imported backlog item")
	assert.Equal(t, "https://other.atlassian.net", gotBase)

	res, err = h.importJiraIssue(context.Background(), mcptest.MakeToolReq(map[string]interface{}{"issue_url": "ENG-11"}))
	require.NoError(t, err)
	assert.False(t, mcptest.ParseResult(t, res)["success"].(bool), "bare key without base_url must be rejected")
}

// testRefParser is the production parser pair, wired through the port.
type testRefParser struct{}

func (testRefParser) ParseLinearRef(ref string) (string, error) {
	return itemsources.ParseLinearIssueRef(ref)
}

func (testRefParser) ParseJiraRef(ref string) (JiraIssueRef, error) {
	r, err := itemsources.ParseJiraIssueRef(ref)
	return JiraIssueRef{BaseURL: r.BaseURL, Key: r.Key}, err
}

// fakeRefParser proves the handlers use the injected port, not a package parser.
type fakeRefParser struct{}

func (fakeRefParser) ParseLinearRef(string) (string, error) { return "FAKE-1", nil }
func (fakeRefParser) ParseJiraRef(string) (JiraIssueRef, error) {
	return JiraIssueRef{BaseURL: "https://fake.example", Key: "FAKE-2"}, nil
}

func TestImportTrackerIssue_should_UseInjectedRefParser(t *testing.T) {
	t.Parallel()
	var gotID string
	h := &BacklogHandlers{storage: mcptest.NewTestBacklogStorage(t), refParser: fakeRefParser{},
		fetchLinearIssue: func(_ context.Context, id string) (session.ExternalItem, error) {
			gotID = id
			return session.ExternalItem{ExternalID: id, Title: "t"}, nil
		}}
	_, err := h.importLinearIssue(context.Background(), mcptest.MakeToolReq(map[string]interface{}{"issue_url": "anything"}))
	require.NoError(t, err)
	assert.Equal(t, "FAKE-1", gotID)

	res, err := (&BacklogHandlers{}).importJiraIssue(context.Background(), mcptest.MakeToolReq(map[string]interface{}{"issue_url": "ENG-1"}))
	require.NoError(t, err)
	assert.Contains(t, mcptest.ToolText(t, res), "not wired")
}

var (
	_ IssueFetcher = (*itemsources.LinearPlugin)(nil)
	_ IssueFetcher = (*itemsources.JiraPlugin)(nil)
)

func TestFetchTrackerIssue_should_ErrorWhenRegistryMissingPluginOrNotFetcher(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	_, err := (&BacklogHandlers{}).fetchTrackerIssue(ctx, "linear", session.PluginConfig{}, "X-1")
	require.ErrorContains(t, err, "not wired")

	h := &BacklogHandlers{plugins: session.NewPluginRegistry()}
	_, err = h.fetchTrackerIssue(ctx, "linear", session.PluginConfig{}, "X-1")
	require.ErrorContains(t, err, "no linear plugin registered")

	h = &BacklogHandlers{plugins: session.NewPluginRegistry(itemsources.NewGitHubIssuesPlugin())}
	_, err = h.fetchTrackerIssue(ctx, "github_issues", session.PluginConfig{}, "1")
	require.ErrorContains(t, err, "cannot fetch a single issue")
}
