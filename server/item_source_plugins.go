package server

import (
	"github.com/tstapler/stapler-squad/server/mcp/backlogtools"
	"github.com/tstapler/stapler-squad/session"
	"github.com/tstapler/stapler-squad/session/itemsources"
)

// NewItemSourceRegistry is the composition root's list of built-in tracker
// plugins; itemsources.Default owns the list.
func NewItemSourceRegistry() *session.PluginRegistry {
	return session.NewPluginRegistry(itemsources.Default()...)
}

// trackerRefParser adapts the itemsources parsers to the MCP import tools' port.
type trackerRefParser struct{}

// NewTrackerRefParser returns the production backlogtools.TrackerRefParser.
func NewTrackerRefParser() backlogtools.TrackerRefParser { return trackerRefParser{} }

func (trackerRefParser) ParseLinearRef(ref string) (string, error) {
	return itemsources.ParseLinearIssueRef(ref)
}

func (trackerRefParser) ParseJiraRef(ref string) (backlogtools.JiraIssueRef, error) {
	r, err := itemsources.ParseJiraIssueRef(ref)
	return backlogtools.JiraIssueRef{BaseURL: r.BaseURL, Key: r.Key}, err
}
