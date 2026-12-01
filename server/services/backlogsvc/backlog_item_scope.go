package backlogsvc

import (
	"strings"

	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/session/domain/backlogdto"
	"github.com/tstapler/stapler-squad/session/git"
	"github.com/tstapler/stapler-squad/session/instance"
)

// Scope-estimate sources, surfaced in the split notification and log line.
const (
	scopeSourceGitDiff   = "git_diff"
	scopeSourceTextProxy = "text_proxy"
)

// textProxyCharsPerLine converts description+AC text length to a changed-line guess.
const textProxyCharsPerLine = 80

// maxSplitSiblings bounds how many siblings one oversized item can become.
const maxSplitSiblings = 10

// scopeEstimate is an item's estimated size. Files is 0 for the text proxy, which
// has no file signal.
type scopeEstimate struct {
	Lines  int
	Files  int
	Source string
}

type fileStatsFunc func(repoPath, baseSHA, headSHA string) ([]git.FileStat, error)

// estimateItemScope prefers the real diff of the item's most recent completed work
// session (the commit range recentWorkSessionFileLists also reads) and falls back to
// the text proxy when there is none or go-git fails.
func estimateItemScope(item *backlogdto.BacklogItemData, sessions []backlogdto.ItemSessionSummary, stats fileStatsFunc) scopeEstimate {
	for i := len(sessions) - 1; i >= 0; i-- {
		is := sessions[i]
		if is.Role != instance.SessionRoleWork || is.EndedAt == nil || is.BaseCommitSha == "" || is.LastCommitSha == "" {
			continue
		}
		fileStats, err := stats(item.RepoPath, is.BaseCommitSha, is.LastCommitSha)
		if err != nil {
			log.Warn("[estimateItemScope] git diff failed; falling back to text proxy", "item", item.ID, "session", is.ID, "error", err)
			break
		}
		if len(fileStats) == 0 {
			break
		}
		est := scopeEstimate{Files: len(fileStats), Source: scopeSourceGitDiff}
		for _, fs := range fileStats {
			est.Lines += fs.Additions + fs.Deletions
		}
		return est
	}
	est := textProxyScope(item)
	log.Warn("[estimateItemScope] no git diff available; using text length proxy", "item", item.ID, "lines", est.Lines)
	return est
}

func textProxyScope(item *backlogdto.BacklogItemData) scopeEstimate {
	var b strings.Builder
	b.WriteString(item.Description)
	acs, _ := item.AcceptanceCriteria.Parse()
	for _, ac := range acs {
		b.WriteString(ac.Text)
	}
	chars := b.Len()
	return scopeEstimate{
		Lines:  (chars + textProxyCharsPerLine - 1) / textProxyCharsPerLine,
		Source: scopeSourceTextProxy,
	}
}

// siblingCount returns how many items est should be split into: 1 means within
// budget (at-threshold is within budget), otherwise ceil(scope/budget) for the more
// over-budget dimension, capped at maxSplitSiblings.
func siblingCount(est scopeEstimate, maxLines, maxFiles int) int {
	n := max(ceilDiv(est.Lines, maxLines), ceilDiv(est.Files, maxFiles))
	return min(max(n, 1), maxSplitSiblings)
}

func ceilDiv(a, b int) int {
	if b <= 0 {
		return 0
	}
	return (a + b - 1) / b
}
