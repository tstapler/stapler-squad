package github

import (
	"testing"

	"github.com/tstapler/stapler-squad/session/domain"
)

func TestParseGitHubRefWithHosts_should_ReturnCanonicalHost_When_PastedOnAlias(t *testing.T) {
	domain.SetHostAliases(map[string]string{"github.example.com": "git.example.com"})
	t.Cleanup(func() { domain.SetHostAliases(nil) })

	ref, err := ParseGitHubRefWithHosts("https://github.example.com/corp/repo/pull/7", []string{"github.example.com"})
	if err != nil || ref.Host != "git.example.com" || ref.PRNumber != 7 || ref.Owner != "corp" {
		t.Fatalf("ref=%+v err=%v", ref, err)
	}
}
