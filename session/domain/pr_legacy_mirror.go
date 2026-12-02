package domain

import "fmt"

// PRsAllTerminal reports whether every linked PR is effectively terminal. An
// empty set is never terminal whatever the legacy number says (a legacy PR with
// no link must not read as safe); callers that accept "no PRs at all" ask
// HasNoPRs instead. The legacy number is part of the signature so call sites
// pass it explicitly, but only the empty-set rule exists today.
func PRsAllTerminal(prs []PRView, _ int) bool {
	prs = DistinctPRs(prs)
	if len(prs) == 0 {
		return false
	}
	for _, v := range prs {
		if !v.Terminal() {
			return false
		}
	}
	return true
}

// LegacyPRMirror is the value the legacy scalar PR columns carry for a session
// that has links: its ActivePR, and whether every linked PR is terminal.
type LegacyPRMirror struct {
	Number   int
	URL      string
	Terminal bool
}

// ProjectLegacyPRMirror derives the legacy scalars from a non-empty link set.
// It reads no configuration, so the result is identical under every flag scope.
func ProjectLegacyPRMirror(prs []PRView, currentBranch string) (LegacyPRMirror, bool) {
	active := ActivePR(prs, currentBranch)
	if active == nil {
		return LegacyPRMirror{}, false
	}
	url := PRWebURL(*active)
	return LegacyPRMirror{Number: active.Ref.Number(), URL: url, Terminal: PRsAllTerminal(prs, 0)}, true
}

// PRWebURL is the stored URL, or the canonical https URL built from the ref
// (the same form github.ParsedGitHubRef.HTMLURL gives a PR; a test in session/prset pins that).
func PRWebURL(v PRView) string {
	if v.URL != "" {
		return v.URL
	}
	return fmt.Sprintf("https://%s/%s/%s/pull/%d", NormalizeHost(v.Ref.Host()), v.Ref.Owner(), v.Ref.Repo(), v.Ref.Number())
}
