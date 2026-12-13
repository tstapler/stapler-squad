package repopath

import (
	"errors"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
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
// when it is named after prHost. An alias it can't answer for never matches.
func (r remoteURL) hostIs(prHost string, sshHostName func(alias string) (string, bool)) bool {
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
	real, known := sshHostName(r.host)
	switch {
	case !known:
		return false
	case real != "":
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

// systemSSHConfig is a variable so tests can point it at a fixture.
var systemSSHConfig = "/etc/ssh/ssh_config"

// userSSHHostName is the HostName ssh_config gives alias, from the user's file
// then the system's; "" when neither does. ok is false when a file consulted
// exists but can't be read in full.
func userSSHHostName(alias string) (name string, ok bool) {
	paths := []string{systemSSHConfig}
	if home, err := os.UserHomeDir(); err == nil {
		paths = append([]string{filepath.Join(home, ".ssh", "config")}, paths...)
	}
	for _, path := range paths {
		if name, ok = sshConfigHostName(path, alias); !ok || name != "" {
			return name, ok
		}
	}
	return "", true
}

func sshConfigHostName(path, alias string) (string, bool) {
	f, err := os.Open(path) //nolint:gosec // the two standard ssh_config locations
	if err != nil {
		return "", errors.Is(err, fs.ErrNotExist)
	}
	defer func() { _ = f.Close() }()
	cfg, err := ssh_config.Decode(f)
	if err != nil || includesHomePath(cfg) {
		return "", false
	}
	name, err := cfg.Get(alias, "HostName")
	if err != nil {
		return "", false
	}
	return strings.ReplaceAll(name, "%h", alias), true
}

// includesHomePath reports an Include of a "~" path, which ssh_config does not
// expand. Only cfg's own lines are seen, not those of the files it includes.
func includesHomePath(cfg *ssh_config.Config) bool {
	return slices.ContainsFunc(cfg.Hosts, func(host *ssh_config.Host) bool {
		return slices.ContainsFunc(host.Nodes, isHomeInclude)
	})
}

func isHomeInclude(node ssh_config.Node) bool {
	inc, ok := node.(*ssh_config.Include)
	if !ok {
		return false
	}
	directive, _, _ := strings.Cut(inc.String(), " #")
	return slices.ContainsFunc(strings.Fields(directive), func(field string) bool {
		return strings.HasPrefix(strings.Trim(field, `"`), "~")
	})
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
