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

// Not parallel: points HOME, and so ~/.ssh/config, and the system file at fixtures.
func TestCrossRepoPR_SSHAliases(t *testing.T) {
	home := t.TempDir()
	prev := systemSSHConfig
	t.Cleanup(func() { systemSSHConfig = prev })
	systemSSHConfig = filepath.Join(home, "no_system_config")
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
		_, got := CrossRepoPR("https://github.com/o/r/pull/1", repoWithOrigin(t, "git@"+host+":o/r.git"))
		assert.Equal(t, cross, got, host)
	}
}

// A config that can't be read in full leaves an alias unmatched, even one named
// after the host. Not parallel: points HOME and the system file at fixtures.
func TestCrossRepoPR_UnreadableSSHConfig(t *testing.T) {
	const match = "Match host other\n  User u\n"
	prev := systemSSHConfig
	t.Cleanup(func() { systemSSHConfig = prev })
	for name, tc := range map[string]struct {
		user, system string
		cross        bool
	}{
		"both readable":                    {user: "Include extra\n"},
		"user has Match":                   {user: match, cross: true},
		"user includes a ~ path":           {user: "Include ~/extra\n", cross: true},
		"host block includes a ~ path":     {user: "Host x\n  Include = \"~/extra\"\n", cross: true},
		"~ only in a comment":              {user: "Include extra#was ~/extra\n"},
		"system has Match":                 {system: match, cross: true},
		"user HostName beats a bad system": {user: "Host github-x\n  HostName github.com\n", system: match},
	} {
		t.Run(name, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			require.NoError(t, os.Mkdir(filepath.Join(home, ".ssh"), 0o700))
			require.NoError(t, os.WriteFile(filepath.Join(home, ".ssh", "config"), []byte(tc.user), 0o600))
			systemSSHConfig = filepath.Join(home, "system_config")
			require.NoError(t, os.WriteFile(systemSSHConfig, []byte(tc.system), 0o600))

			_, got := CrossRepoPR("https://github.com/o/r/pull/1", repoWithOrigin(t, "git@github-x:o/r.git"))
			assert.Equal(t, tc.cross, got)
		})
	}
}

func repoWithOrigin(t *testing.T, url string) string {
	t.Helper()
	dir := t.TempDir()
	repo, err := gogit.PlainInit(dir, false)
	require.NoError(t, err)
	_, err = repo.CreateRemote(&gogitconfig.RemoteConfig{Name: "origin", URLs: []string{url}})
	require.NoError(t, err)
	return dir
}

// An alias named after github.com says nothing about another host.
func TestRemoteURL_HostIs_UnresolvedAliasForAnotherHost(t *testing.T) {
	t.Parallel()
	none := func(string) (string, bool) { return "", true }
	for alias, want := range map[string]bool{"github-work": false, "work": false, "ghe.example.com-work": true} {
		assert.Equal(t, want, splitRemoteURL("git@"+alias+":o/r").hostIs("ghe.example.com", none), alias)
	}
}
