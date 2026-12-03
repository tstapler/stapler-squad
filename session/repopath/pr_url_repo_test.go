package repopath

import (
	"os"
	"path/filepath"
	"testing"

	gogit "github.com/go-git/go-git/v5"
	gogitconfig "github.com/go-git/go-git/v5/config"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Not parallel: points HOME, and so ~/.ssh/config, at a fixture.
func TestCrossRepoPR_SSHAliases(t *testing.T) {
	home := t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(home, ".ssh"), 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(home, ".ssh", "config"), []byte(
		"Host work\n  HostName github.com\n"+
			"Host my.alias\n  HostName ssh.github.com\n"+
			"Host elsewhere github-other\n  HostName gitlab.com\n"), 0o600))
	t.Setenv("HOME", home)

	for host, cross := range map[string]bool{
		"work":                false,
		"my.alias":            false,
		"elsewhere":           true,
		"github-other":        true,
		"github-unconfigured": false,
		"github.com-work":     false,
		"unknown":             true,
		"unknown.dotted":      true,
	} {
		dir := t.TempDir()
		repo, err := gogit.PlainInit(dir, false)
		require.NoError(t, err)
		_, err = repo.CreateRemote(&gogitconfig.RemoteConfig{Name: "origin", URLs: []string{"git@" + host + ":o/r.git"}})
		require.NoError(t, err)

		_, got := CrossRepoPR("https://github.com/o/r/pull/1", dir)
		assert.Equal(t, cross, got, host)
	}
}

// An alias named after github.com says nothing about another host.
func TestRemoteURL_HostIs_UnresolvedAliasForAnotherHost(t *testing.T) {
	t.Parallel()
	none := func(string) string { return "" }
	for alias, want := range map[string]bool{"github-work": false, "work": false, "ghe.example.com-work": true} {
		assert.Equal(t, want, splitRemoteURL("git@"+alias+":o/r").hostIs("ghe.example.com", none), alias)
	}
}
