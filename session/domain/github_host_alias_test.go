package domain

import "testing"

// Mutates the package-level alias table, so it must not run in parallel.
func TestNormalizeHost_should_ResolveAlias_When_AliasConfigured(t *testing.T) {
	SetHostAliases(map[string]string{"Alias.Example.com": "git.example.com"})
	t.Cleanup(func() { SetHostAliases(nil) })

	if got := NormalizeHost("https://alias.example.com/"); got != "git.example.com" {
		t.Fatalf("alias not resolved: %q", got)
	}
	if got := NormalizeHost("git.example.com"); got != "git.example.com" {
		t.Fatalf("canonical host changed: %q", got)
	}
	if names := HostAliasNames(); len(names) != 1 || names[0] != "alias.example.com" {
		t.Fatalf("alias names = %v", names)
	}
}
