package scenario

import "time"

const demoClaudeMd = `# Shop engineering notes

Sample instructions for the agents working on the fictional shop.

## Before you commit
- Run ` + "`make lint`" + ` and ` + "`go test ./...`" + `.
- Keep each change to one concern.

## Style
- Prefer small interfaces declared where they are used.
- Never log card numbers or tokens.
`

const demoSettings = `{
  "model": "sonnet",
  "permissions": {
    "allow": ["Bash(go test:*)", "Bash(make lint)"],
    "deny": ["Bash(rm -rf:*)"]
  }
}
`

// filesBundle seeds one session record and the ~/.claude files the Config Files tab lists.
func filesBundle(ref time.Time) Bundle {
	return Bundle{
		Sessions: []SessionRecord{{
			ID: "files-docs", Title: "docs-site-cleanup", ConversationID: conversationFor("docs-site-cleanup"), Path: "/demo/shop/docs-site", Branch: "chore/docs-cleanup",
			Status: "paused", Program: "claude", Category: "Frontend", Tags: []string{"Docs"},
			CreatedAt: ago(ref, 70*time.Minute), UpdatedAt: ago(ref, 9*time.Minute), Added: 54, Removed: 12,
		}},
		HomeFiles: []HomeFile{
			{Path: "CLAUDE.md", Body: demoClaudeMd, ModTime: ago(ref, 48*time.Hour)},
			{Path: "settings.json", Body: demoSettings, ModTime: ago(ref, 24*time.Hour)},
		},
	}
}
