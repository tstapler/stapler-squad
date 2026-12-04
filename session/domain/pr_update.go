package domain

import "time"

// PRStatusUpdate bundles the fields PRStatusPoller writes to a session on each
// successful fetch. Introduced when itemized checks/review feedback/mergeable were
// added — the prior 7-positional-parameter signature was already at the limit this
// repo's primitive-obsession checklist flags.
type PRStatusUpdate struct {
	State           string
	Priority        string
	CheckConclusion string
	Mergeable       string
	ApprovedCount   int
	ChangesReqCount int
	IsDraft         bool
	Terminal        bool
	Checks          []GitHubCheckItem
	Reviews         []GitHubReviewItem
}

// PRUpdateResult reports what a PR status update changed.
type PRUpdateResult struct {
	PriorityChanged        bool
	CheckConclusionChanged bool
}

// ApplyTo overwrites v's status with the observation; an unparseable State leaves
// the state unchanged.
func (u PRStatusUpdate) ApplyTo(v *PRView) {
	if st, err := ParsePRState(u.State); err == nil {
		v.State = st
	}
	v.StoredTerminal, v.IsDraft = u.Terminal, u.IsDraft
	v.CheckConclusion, v.ApprovedCount, v.ChangesRequestedCount = u.CheckConclusion, u.ApprovedCount, u.ChangesReqCount
	v.LastCheckedAt = time.Now()
}

// ApplyToActive carries a legacy per-session observation onto the active PR's view,
// so the snapshot's active-PR projection keeps it (with every scope off the legacy
// loop is the only thing that updates a session's PRs). It writes into prs.
func (u PRStatusUpdate) ApplyToActive(prs []PRView, currentBranch string) {
	if active := ActivePR(prs, currentBranch); active != nil {
		if idx := IndexOfPR(prs, active.Ref); idx >= 0 {
			u.ApplyTo(&prs[idx])
		}
	}
}

// IndexOfPR is the position of ref in prs, or -1.
func IndexOfPR(prs []PRView, ref PRRef) int {
	for i, v := range prs {
		if v.Ref == ref {
			return i
		}
	}
	return -1
}

// FindPR returns ref's view from prs.
func FindPR(prs []PRView, ref PRRef) (PRView, bool) {
	if idx := IndexOfPR(prs, ref); idx >= 0 {
		return prs[idx], true
	}
	return PRView{}, false
}
