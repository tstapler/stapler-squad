package github

import "testing"

func TestParseGitHubRef_ShouldReadThePullRequest_WhenTheLinkHasASuffix(t *testing.T) {
	t.Parallel()
	const base = "https://github.com/owner/repo/pull/5"
	for suffix, want := range map[string]bool{
		"":                  true,
		"/":                 true,
		"/files":            true,
		"#issuecomment-123": true,
		"#discussion_r1":    true,
		"?w=1":              true,
		"/files?w=1#diff":   true,
		"abc":               false,
		".diff":             false,
	} {
		ref, err := ParseGitHubRef(base + suffix)
		got := err == nil && ref.Type == RefTypePR && ref.Owner == "owner" && ref.Repo == "repo" && ref.PRNumber == 5
		if got != want {
			t.Errorf("suffix %q read as pull request 5 = %v, want %v (err %v)", suffix, got, want, err)
		}
	}
}
