package repopath

import (
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/kevinburke/ssh_config"
	"github.com/tstapler/stapler-squad/github"
	"github.com/tstapler/stapler-squad/session/domain"
)

// GitHub's own owner and repository name charset.
var repoNameRe = regexp.MustCompile(`^[A-Za-z0-9_.-]+$`)

// PRURLRepo returns the repo a pull request URL points at. ok is false for
// anything that is not a PR URL on github.com or a configured enterprise host.
func PRURLRepo(prURL string) (github.RepoRef, bool) {
	parsed, err := ParseGitHubURLWithHosts(prURL, EnterpriseHostsForRemoteParsing())
	if err != nil || parsed.Type != GitHubRefTypePR ||
		!repoNameRe.MatchString(parsed.Owner) || !repoNameRe.MatchString(parsed.Repo) {
		return github.RepoRef{}, false
	}
	host := parsed.Host
	if domain.IsGitHubCom(host) {
		host = "" // RepoRef spells github.com as ""
	}
	ref, err := github.NewRepoRefWithHost(parsed.Owner, parsed.Repo, host)
	return ref, err == nil
}

// ResolvePRRepo is the repo to query for a tracked PR: the one its URL names,
// else repoPath's origin remote. A workspace and its PR can be different repos.
func ResolvePRRepo(prURL, repoPath string) (github.RepoRef, error) {
	if ref, ok := PRURLRepo(prURL); ok {
		return ref, nil
	}
	return github.GetOwnerRepoFromRemote(repoPath, EnterpriseHostsForRemoteParsing())
}

// OriginIs reports whether repoPath's origin remote can be shown to be ref. A
// repo with no readable origin reports false.
func OriginIs(repoPath string, ref github.RepoRef) bool {
	local, err := github.GetOwnerRepoFromRemote(repoPath, EnterpriseHostsForRemoteParsing())
	switch {
	case err != nil:
		return false
	case local.IsValid():
		return local.PRKey(0) == ref.PRKey(0)
	}
	return originNamesRepo(repoPath, ref)
}

// originNamesRepo matches an origin the remote parser rejects (SSH host alias,
// embedded credentials, ssh.github.com) on both host and owner/repo.
func originNamesRepo(repoPath string, ref github.RepoRef) bool {
	raw, err := readOriginRemoteURL(repoPath)
	if err != nil {
		return false
	}
	remote := splitRemoteURL(raw)
	path := strings.TrimSuffix(strings.Trim(remote.path, "/"), ".git")
	return strings.EqualFold(path, ref.String()) && remote.hostIs(ref.Host(), userSSHHostName)
}

// remoteURL is the part of a git remote that identifies a repo.
type remoteURL struct {
	host, path string
	overSSH    bool
}

// splitRemoteURL splits a URL or scp-style "[user@]host:path" remote.
func splitRemoteURL(raw string) remoteURL {
	if strings.Contains(raw, "://") {
		u, err := url.Parse(raw)
		if err != nil {
			return remoteURL{}
		}
		return remoteURL{host: u.Hostname(), path: u.Path, overSSH: strings.Contains(u.Scheme, "ssh")}
	}
	before, after, found := strings.Cut(raw, ":")
	if !found || strings.Contains(before, "/") {
		return remoteURL{}
	}
	return remoteURL{host: before[strings.LastIndex(before, "@")+1:], path: after, overSSH: true}
}

// hostIs reports whether the remote's host stands for prHost. Over SSH it may be
// an alias: sshHostName's answer decides, and an alias with none counts only
// when it is named after prHost.
func (r remoteURL) hostIs(prHost string, sshHostName func(alias string) string) bool {
	if r.host == "" {
		return false
	}
	host, want := domain.NormalizeHost(r.host), domain.NormalizeHost(prHost)
	if isHost(host, want) {
		return true
	}
	if !r.overSSH {
		return false
	}
	if real := sshHostName(r.host); real != "" {
		return isHost(domain.NormalizeHost(real), want)
	}
	return aliasNamedAfter(host, want)
}

func isHost(host, want string) bool { return host == want || host == "ssh."+want }

// aliasNamedAfter reports "<want>-<suffix>", and for github.com any dotless
// "github..." name.
func aliasNamedAfter(alias, want string) bool {
	if suffix, ok := strings.CutPrefix(alias, want+"-"); ok {
		return !strings.Contains(suffix, ".")
	}
	return want == domain.GitHubComHost && strings.HasPrefix(alias, "github") && !strings.Contains(alias, ".")
}

// userSSHHostName is the HostName ssh_config gives alias, from the user's file
// then the system's; "" when neither does or can be parsed.
func userSSHHostName(alias string) string {
	paths := []string{"/etc/ssh/ssh_config"}
	if home, err := os.UserHomeDir(); err == nil {
		paths = append([]string{filepath.Join(home, ".ssh", "config")}, paths...)
	}
	for _, path := range paths {
		if name := sshConfigHostName(path, alias); name != "" {
			return name
		}
	}
	return ""
}

func sshConfigHostName(path, alias string) string {
	f, err := os.Open(path) //nolint:gosec // the two standard ssh_config locations
	if err != nil {
		return ""
	}
	defer func() { _ = f.Close() }()
	cfg, err := ssh_config.Decode(f)
	if err != nil {
		return ""
	}
	name, err := cfg.Get(alias, "HostName")
	if err != nil {
		return ""
	}
	return strings.ReplaceAll(name, "%h", alias)
}

// CrossRepoPR returns the PR's repo when it cannot be shown to be repoPath's
// origin. An unparseable PR URL reports false.
func CrossRepoPR(prURL, repoPath string) (github.RepoRef, bool) {
	pr, ok := PRURLRepo(prURL)
	if !ok || OriginIs(repoPath, pr) {
		return github.RepoRef{}, false
	}
	return pr, true
}
