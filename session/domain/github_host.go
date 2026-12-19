package domain

import (
	"strings"
	"sync"
)

// GitHubComHost is the GitHub.com hostname used when no host is specified.
const GitHubComHost = "github.com"

// NormalizeHost returns the canonical form of a GitHub host: lowercased, no
// scheme, no trailing slash, and "" mapped to github.com. Hostnames are
// case-insensitive (DNS), and GHE hosts are free-text admin/user input, so
// lowercasing here keeps registration and URL-match comparisons consistent
// regardless of how a host was typed.
func NormalizeHost(host string) string {
	host = strings.ToLower(strings.TrimSpace(host))
	if host == "" {
		return GitHubComHost
	}
	host = strings.TrimPrefix(host, "https://")
	host = strings.TrimPrefix(host, "http://")
	host = strings.TrimSuffix(host, "/")
	hostAliasesMu.RLock()
	canonical, ok := hostAliases[host]
	hostAliasesMu.RUnlock()
	if ok {
		return canonical
	}
	return host
}

var (
	hostAliasesMu sync.RWMutex
	hostAliases   = map[string]string{}
)

// SetHostAliases replaces the alias table: one GitHub Enterprise instance often
// answers on several hostnames (a git. and a github. name), and accounts,
// tokens and PR links must all resolve to the single canonical one.
func SetHostAliases(aliases map[string]string) {
	m := make(map[string]string, len(aliases))
	for alias, canonical := range aliases {
		a := strings.ToLower(strings.TrimSpace(alias))
		c := strings.ToLower(strings.TrimSpace(canonical))
		if a != "" && c != "" && a != c {
			m[a] = c
		}
	}
	hostAliasesMu.Lock()
	hostAliases = m
	hostAliasesMu.Unlock()
}

// HostAliasNames returns the configured alias hostnames (not their canonical targets).
func HostAliasNames() []string {
	hostAliasesMu.RLock()
	defer hostAliasesMu.RUnlock()
	names := make([]string, 0, len(hostAliases))
	for a := range hostAliases {
		names = append(names, a)
	}
	return names
}

// IsGitHubCom reports whether host (after normalization) is github.com.
func IsGitHubCom(host string) bool {
	return NormalizeHost(host) == GitHubComHost
}
