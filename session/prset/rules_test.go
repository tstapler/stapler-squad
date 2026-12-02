package prset

import (
	"testing"
	"time"

	"github.com/tstapler/stapler-squad/github"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/internal/fixturetest"
)

func unverifiedTerminal(v domain.PRView, exhausted bool) domain.PRView {
	v.State = domain.PRStateUnknown
	v.StoredTerminal = true
	if exhausted {
		v.PollFailCount = 5
		v.FirstFailAt = fixturetest.PrTestEpoch
		v.LastPolledAt = fixturetest.PrTestEpoch.Add(31 * time.Minute)
	}
	return v
}

func TestItemPRVerdict_ShouldBeDone_WhenMergedAndClosedUnmerged(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		rows []domain.PRView
		want ItemVerdict
	}{
		{"merged plus closed", []domain.PRView{fixturetest.PrRow(t, 11, domain.PRStateMerged, "a"), fixturetest.PrRow(t, 12, domain.PRStateClosed, "b")}, ItemVerdictDone},
		{"only closed", []domain.PRView{fixturetest.PrRow(t, 12, domain.PRStateClosed, "b")}, ItemVerdictAllClosedUnmerged},
		{"merged plus open", []domain.PRView{fixturetest.PrRow(t, 11, domain.PRStateMerged, "a"), fixturetest.PrRow(t, 13, domain.PRStateOpen, "c")}, ItemVerdictOpen},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := ItemPRVerdict(tt.rows); got != tt.want {
				t.Errorf("ItemPRVerdict = %s, want %s", got, tt.want)
			}
		})
	}
}

func TestItemPRVerdict_ShouldHold_WhenUnknownOrUnverifiedTerminal(t *testing.T) {
	t.Parallel()
	merged := fixturetest.PrRow(t, 11, domain.PRStateMerged, "a")
	tests := []struct {
		name string
		rows []domain.PRView
	}{
		{"merged plus unknown", []domain.PRView{merged, fixturetest.PrRow(t, 13, domain.PRStateUnknown, "c")}},
		{"merged plus unverified terminal", []domain.PRView{merged, unverifiedTerminal(fixturetest.PrRow(t, 12, domain.PRStateUnknown, "b"), false)}},
		{"merged plus exhausted unverified terminal", []domain.PRView{merged, unverifiedTerminal(fixturetest.PrRow(t, 12, domain.PRStateUnknown, "b"), true)}},
		{"only exhausted unverified terminal is not abandoned", []domain.PRView{unverifiedTerminal(fixturetest.PrRow(t, 12, domain.PRStateUnknown, "b"), true)}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := ItemPRVerdict(tt.rows); got != ItemVerdictOpen {
				t.Errorf("ItemPRVerdict = %s, want %s", got, ItemVerdictOpen)
			}
		})
	}
}

func TestItemPRVerdict_ShouldCountOnce_WhenSameStateViaSessionAndItemLink(t *testing.T) {
	t.Parallel()
	viaSession := fixturetest.PrRow(t, 11, domain.PRStateMerged, "a")
	viaSession.SessionUUID = "s1"
	viaItem := viaSession
	viaItem.SessionUUID, viaItem.BacklogItemID = "", "item-1"
	rows := []domain.PRView{viaSession, viaItem}
	if got := domain.DistinctPRs(rows); len(got) != 1 {
		t.Fatalf("distinctPRs kept %d views, want 1", len(got))
	}
	if got := ItemPRVerdict(rows); got != ItemVerdictDone {
		t.Errorf("ItemPRVerdict = %s, want done", got)
	}
}

func TestItemPRVerdict_ShouldBeNoPRs_WhenEmptySet(t *testing.T) {
	t.Parallel()
	if got := ItemPRVerdict(nil); got != ItemVerdictNoPRs {
		t.Errorf("ItemPRVerdict(nil) = %s, want no_prs", got)
	}
}

func TestPRsAllTerminal_ShouldBeFalse_WhenEmptyRowsAndLegacyNumberSet(t *testing.T) {
	t.Parallel()
	if domain.PRsAllTerminal(nil, 21) {
		t.Error("empty rows with legacy number 21 must not read as terminal")
	}
	if domain.PRsAllTerminal(nil, 0) {
		t.Error("an empty set is never terminal through PRsAllTerminal")
	}
	if !HasNoPRs(nil, 0) || HasNoPRs(nil, 21) {
		t.Error("HasNoPRs is the explicit no-PRs path: true only for no rows and no legacy number")
	}
}

func TestPRsAllTerminal_ShouldUseEffectiveTerminal(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		rows []domain.PRView
		want bool
	}{
		{"merged and closed", []domain.PRView{fixturetest.PrRow(t, 1, domain.PRStateMerged, "a"), fixturetest.PrRow(t, 2, domain.PRStateClosed, "b")}, true},
		{"one open", []domain.PRView{fixturetest.PrRow(t, 1, domain.PRStateMerged, "a"), fixturetest.PrRow(t, 2, domain.PRStateOpen, "b")}, false},
		{"unknown blocks", []domain.PRView{fixturetest.PrRow(t, 1, domain.PRStateMerged, "a"), fixturetest.PrRow(t, 2, domain.PRStateUnknown, "b")}, false},
		{"unverified terminal not exhausted blocks", []domain.PRView{unverifiedTerminal(fixturetest.PrRow(t, 1, domain.PRStateUnknown, "a"), false)}, false},
		{"unverified terminal exhausted releases", []domain.PRView{unverifiedTerminal(fixturetest.PrRow(t, 1, domain.PRStateUnknown, "a"), true)}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := domain.PRsAllTerminal(tt.rows, 0); got != tt.want {
				t.Errorf("PRsAllTerminal = %v, want %v", got, tt.want)
			}
		})
	}
}

// domain.PRWebURL must keep matching the canonical form the github package builds, for github.com
// and for an Enterprise host; domain cannot import github, so the pin lives here.
func TestPRWebURL_should_MatchGitHubHTMLURL_ForEveryHost(t *testing.T) {
	t.Parallel()
	for _, host := range []string{"", "github.com", "ghe.example.com"} {
		ref := fixturetest.MustPRRef(t, host, "acme", "app", 42)
		v := domain.PRView{Ref: ref}
		want := github.ParsedGitHubRef{Type: github.RefTypePR, Host: ref.Host(), Owner: "acme", Repo: "app", PRNumber: 42}
		if got := domain.PRWebURL(v); got != want.HTMLURL() {
			t.Errorf("host %q: PRWebURL = %q, want %q", host, got, want.HTMLURL())
		}
	}
	if got := domain.PRWebURL(domain.PRView{URL: "https://stored/x"}); got != "https://stored/x" {
		t.Errorf("a stored URL must win, got %q", got)
	}
}

func TestIsLiveWork_ShouldBeLiveOnlyInsideWindow_WhenUnendedAndActive(t *testing.T) {
	t.Parallel()
	now := fixturetest.PrTestEpoch
	const window = 10 * time.Minute
	tests := []struct {
		name  string
		facts LiveWorkFacts
		want  bool
	}{
		{"active 2 minutes ago", LiveWorkFacts{Unended: true, LastMeaningfulChangeAt: now.Add(-2 * time.Minute), TurnEnded: true}, true},
		{"idle 11 minutes", LiveWorkFacts{Unended: true, LastMeaningfulChangeAt: now.Add(-11 * time.Minute), TurnEnded: true}, false},
		{"exactly at the window edge is not live", LiveWorkFacts{Unended: true, LastMeaningfulChangeAt: now.Add(-window)}, false},
		{"ended session", LiveWorkFacts{Unended: false, Working: true, LastMeaningfulChangeAt: now}, false},
		{"zero time and idle", LiveWorkFacts{Unended: true}, false},
		{"mid-turn is live without a recent change", LiveWorkFacts{Unended: true, Working: true}, true},
		{"working but turn ended and stale", LiveWorkFacts{Unended: true, Working: true, TurnEnded: true, LastMeaningfulChangeAt: now.Add(-time.Hour)}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := IsLiveWork(tt.facts, now, window); got != tt.want {
				t.Errorf("IsLiveWork = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestLiveWorkHoldExpired_ShouldExpireAtMaxHold(t *testing.T) {
	t.Parallel()
	const maxHold = time.Hour
	merged := fixturetest.PrTestEpoch
	tests := []struct {
		name string
		now  time.Time
		at   time.Time
		want bool
	}{
		{"just before", merged.Add(maxHold - time.Second), merged, false},
		{"exactly at max hold", merged.Add(maxHold), merged, true},
		{"after", merged.Add(2 * maxHold), merged, true},
		{"zero merge time never expires", merged.Add(24 * time.Hour), time.Time{}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := LiveWorkHoldExpired(tt.now, tt.at, maxHold); got != tt.want {
				t.Errorf("LiveWorkHoldExpired = %v, want %v", got, tt.want)
			}
		})
	}
}
