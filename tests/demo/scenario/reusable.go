package scenario

import "time"

const (
	wikiAgent    = "wiki-agent"
	cleanupAgent = "cleanup-agent"
	wikiDir      = "wiki"
	cleanupDir   = "shop/my-project"
)

const topicSynthesisCommand = "Research the topic below and write linked wiki pages under ~/wiki/topics/."

const topicSynthesisTemplate = `Topic: {{input}}

Use several authoritative sources and cite each one with a link.
Write short, single-subject pages and link them to each other and to related pages.
Update an existing page instead of creating a duplicate.
Finish with a list of the pages you created or changed.`

const worktreeCleanupCommand = `Clean up this repository's git worktrees.

For each worktree except the main checkout:
1. Skip it if it has uncommitted or untracked files, or if a running session is using it.
2. Look up the pull request for its branch with the gh CLI.
3. Remove it with "git worktree remove" (never --force) only if it is clean and
   its pull request is merged or closed.

Do not delete branches. If you are unsure about a worktree, keep it.
Finish by sending me a summary: what you removed, what you kept and why,
and how much disk space you freed.`

// reusableBundle seeds two saved workflows, one run with an input and one on a nightly
// schedule. Both start canned agents.
func reusableBundle(_ time.Time) Bundle {
	return Bundle{
		Agents: []Agent{
			{Name: wikiAgent, Idle: "agent-idle.txt", Result: "wiki-result.txt"},
			{Name: cleanupAgent, Idle: "agent-idle.txt", Result: "cleanup-result.txt"},
		},
		HomeRepos: []HomeRepo{{Dir: wikiDir, Repo: repoWiki}, {Dir: cleanupDir, Repo: repoSearch}},
		Workflows: []Workflow{
			{Slug: "topic-synthesis", Name: "Topic Synthesis", Description: "Research a topic and write it into linked wiki pages",
				Command: topicSynthesisCommand, InputTemplate: topicSynthesisTemplate, Program: wikiAgent, HomeDir: wikiDir},
			{Slug: "nightly-worktree-cleanup", Name: "Nightly Worktree Disk Cleanup", Description: "Removes clean worktrees whose pull request is merged or closed",
				Command: worktreeCleanupCommand, Cron: "0 3 * * *", Program: cleanupAgent, HomeDir: cleanupDir, KeepSessions: 7},
		},
	}
}
