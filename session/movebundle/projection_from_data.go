package movebundle

import (
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/movespec"
)

// ProjectionFromInstanceData derives the bundle record from the session record. The
// caller classifies the program (it needs the config-aware programkind package, which
// this pure leaf must not import) and passes the result as kind. Only allow-listed,
// data-only fields are copied; the result is validated before it is returned.
func ProjectionFromInstanceData(d domain.InstanceData, kind movespec.ProgramKind) (movespec.InstanceProjection, error) {
	branch := d.Branch
	if branch == "" {
		branch = d.Worktree.BranchName
	}
	urls := make([]string, 0, len(d.PRs)+1)
	if d.GitHubPRURL != "" {
		urls = append(urls, d.GitHubPRURL)
	}
	for _, pr := range d.PRs {
		if pr.URL != "" && pr.URL != d.GitHubPRURL {
			urls = append(urls, pr.URL)
		}
	}
	p := movespec.InstanceProjection{
		SessionUUID:          movespec.SessionUUID(d.UUID),
		Title:                d.Title,
		Branch:               branch,
		BaseCommitSHA:        d.Worktree.BaseCommitSHA,
		Category:             d.Category,
		Note:                 d.Note,
		Prompt:               d.Prompt,
		Tags:                 append([]string(nil), d.Tags...),
		SessionType:          string(d.SessionType),
		ProgramKind:          kind,
		ClaudeConversationID: d.ClaudeSession.ConversationUUID,
		GitHubOwner:          d.GitHubOwner,
		GitHubRepo:           d.GitHubRepo,
		GitHubHost:           d.GitHubHost,
		PullRequestURLs:      urls,
		IsExpanded:           d.IsExpanded,
		CreatedAt:            d.CreatedAt,
	}
	if err := p.Validate(); err != nil {
		return movespec.InstanceProjection{}, err
	}
	return p, nil
}
