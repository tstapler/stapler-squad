// Package domainage checks how recently the domains in a shell command were registered (RDAP).
package domainage

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/publicsuffix"

	"github.com/tstapler/stapler-squad/log"
)

// urlPattern captures the authority of http/https URLs in shell commands, stopping at
// the characters that end a URL in shell syntax.
var urlPattern = regexp.MustCompile("https?://([^\\s/'\"\\\\?#()<>|;&`,]+)")

// privateSuffixes are not delegated in public DNS, so they have no registration date.
var privateSuffixes = []string{".local", ".localhost", ".localdomain", ".internal", ".lan", ".home.arpa", ".home", ".corp", ".test", ".invalid", ".example"}

// knownSafeHosts are well-known long-established hosts that we skip RDAP lookups for.
// These are always considered safe from a domain-age perspective.
var knownSafeHosts = map[string]bool{
	"github.com": true, "raw.githubusercontent.com": true,
	"npmjs.com": true, "registry.npmjs.org": true,
	"pypi.org": true, "files.pythonhosted.org": true,
	"golang.org": true, "pkg.go.dev": true,
	"crates.io": true, "static.crates.io": true,
	"hub.docker.com": true, "registry-1.docker.io": true,
	"amazonaws.com": true, "cloudfront.net": true, "s3.amazonaws.com": true,
	"googleapis.com": true, "storage.googleapis.com": true,
	"microsoft.com": true, "azure.com": true,
	"google.com": true, "stackoverflow.com": true,
	"example.com": true, "localhost": true, "127.0.0.1": true,
}

// domainCacheEntry is an in-memory cache entry for a domain registration date.
type domainCacheEntry struct {
	registrationDate time.Time
	notFound         bool // RDAP returned 404 / no data
	cachedAt         time.Time
}

// DomainAgeChecker extracts domains from Bash commands and checks their registration
// age using RDAP (Registration Data Access Protocol). Results are cached for 24h.
//
// A domain is considered "new" if its registration date is within the configured threshold
// (default 30 days). New domains from network-oriented commands are escalated for review.
type DomainAgeChecker struct {
	mu         sync.RWMutex
	cache      map[string]domainCacheEntry
	httpClient *http.Client
	cacheTTL   time.Duration
	newThresh  time.Duration // how old counts as "new"
	enabled    bool
	pending    map[string]bool // domains with a Prefetch in flight
}

// NewDomainAgeChecker creates a DomainAgeChecker with sensible defaults.
// Set enabled=false to disable RDAP lookups (no-op mode).
func NewDomainAgeChecker(enabled bool) *DomainAgeChecker {
	return &DomainAgeChecker{
		cache: make(map[string]domainCacheEntry),
		httpClient: &http.Client{
			Timeout: 3 * time.Second,
		},
		cacheTTL:  24 * time.Hour,
		newThresh: 30 * 24 * time.Hour, // 30 days
		enabled:   enabled,
	}
}

// SetTransport replaces the RDAP client's transport; tests use it to fake RDAP.
func (d *DomainAgeChecker) SetTransport(rt http.RoundTripper) {
	d.httpClient.Transport = rt
}

// ExtractDomainsFromCommand parses network-relevant Bash commands and returns the
// eTLD+1 (registered domain) for each URL found, deduplicated.
func ExtractDomainsFromCommand(cmd string) []string {
	matches := urlPattern.FindAllStringSubmatch(cmd, -1)
	seen := make(map[string]bool)
	var domains []string

	for _, m := range matches {
		host := m[1]
		host = host[strings.LastIndex(host, "@")+1:] // userinfo is not the host
		// Strip port number.
		if h, _, err := net.SplitHostPort(host); err == nil {
			host = h
		}
		host = strings.TrimRight(host, ".:")
		// Skip IP addresses — no WHOIS needed.
		if host == "" || net.ParseIP(strings.Trim(host, "[]")) != nil {
			continue
		}
		// Reduce to eTLD+1 (registered domain).
		registered, err := publicsuffix.EffectiveTLDPlusOne(host)
		if err != nil || registered == "" {
			registered = host
		}
		registered = strings.ToLower(registered)

		if !seen[registered] {
			seen[registered] = true
			domains = append(domains, registered)
		}
	}
	return domains
}

// IsNewlyRegistered returns true if the domain was registered within the threshold
// and the check is enabled. An error means the age could not be determined; callers
// must not read it as "established". A domain with no RDAP record is not an error.
func (d *DomainAgeChecker) IsNewlyRegistered(ctx context.Context, domain string) (bool, error) {
	if d.exempt(domain) {
		return false, nil
	}
	if strings.ContainsAny(domain, "$`{}*") {
		return false, fmt.Errorf("domain %q depends on shell expansion", domain)
	}

	regDate, err := d.lookupRegistrationDate(ctx, domain)
	if err != nil {
		return false, fmt.Errorf("look up registration date of %q: %w", domain, err)
	}
	return d.isRecent(regDate), nil
}

// Cached answers from memory only; known is false when a lookup would be needed.
func (d *DomainAgeChecker) Cached(domain string) (isNew, known bool) {
	if d.exempt(domain) {
		return false, true
	}
	d.mu.RLock()
	defer d.mu.RUnlock()
	entry, ok := d.cache[domain]
	if !ok || time.Since(entry.cachedAt) >= d.cacheTTL {
		return false, false
	}
	return !entry.notFound && d.isRecent(entry.registrationDate), true
}

// Prefetch looks domain up in the background so a later Cached call can answer. At
// most one lookup per domain runs at a time, bounded by the HTTP client's timeout.
func (d *DomainAgeChecker) Prefetch(domain string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.pending[domain] {
		return
	}
	if d.pending == nil {
		d.pending = make(map[string]bool)
	}
	d.pending[domain] = true
	go func() {
		defer func() {
			d.mu.Lock()
			delete(d.pending, domain)
			d.mu.Unlock()
		}()
		if _, err := d.IsNewlyRegistered(context.Background(), domain); err != nil {
			log.Debug("[DomainAgeChecker] prefetch failed", "domain", domain, "err", err)
		}
	}()
}

// exempt reports whether domain needs no age check at all.
func (d *DomainAgeChecker) exempt(domain string) bool {
	if !d.enabled || knownSafeHosts[domain] {
		return true
	}
	if !strings.ContainsAny(domain, ".$`{}*") {
		return true // single-label names are local
	}
	return slices.ContainsFunc(privateSuffixes, func(s string) bool { return strings.HasSuffix(domain, s) })
}

func (d *DomainAgeChecker) isRecent(registered time.Time) bool {
	return !registered.IsZero() && time.Since(registered) < d.newThresh
}

// NewDomainThreshold returns how old a domain must be to be considered "established".
func (d *DomainAgeChecker) NewDomainThreshold() time.Duration {
	return d.newThresh
}

// lookupRegistrationDate returns the registration date for a domain, using the cache.
func (d *DomainAgeChecker) lookupRegistrationDate(ctx context.Context, domain string) (time.Time, error) {
	// Check cache first.
	d.mu.RLock()
	entry, ok := d.cache[domain]
	d.mu.RUnlock()

	if ok && time.Since(entry.cachedAt) < d.cacheTTL {
		if entry.notFound {
			return time.Time{}, nil
		}
		return entry.registrationDate, nil
	}

	// Perform RDAP lookup.
	regDate, notFound, err := fetchRDAPRegistrationDate(ctx, d.httpClient, domain)
	if err != nil {
		log.Warn("[DomainAgeChecker] RDAP lookup failed", "domain", domain, "err", err)
		return time.Time{}, err
	}

	// Cache the result.
	d.mu.Lock()
	d.cache[domain] = domainCacheEntry{
		registrationDate: regDate,
		notFound:         notFound,
		cachedAt:         time.Now(),
	}
	d.mu.Unlock()

	return regDate, nil
}

// rdapResponse is the minimal structure we need from an RDAP domain response.
type rdapResponse struct {
	Events []struct {
		Action string `json:"eventAction"`
		Date   string `json:"eventDate"`
	} `json:"events"`
	// ErrorCode is present when the RDAP server returns an error response.
	ErrorCode int `json:"errorCode"`
}

// fetchRDAPRegistrationDate queries rdap.org for the registration date of domain.
// Returns (zeroTime, true, nil) if the domain has no RDAP record.
// Returns (zeroTime, false, err) on network or parse errors.
func fetchRDAPRegistrationDate(ctx context.Context, client *http.Client, domain string) (time.Time, bool, error) {
	url := fmt.Sprintf("https://rdap.org/domain/%s", domain)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return time.Time{}, false, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "claude-squad-domain-checker/1.0")

	resp, err := client.Do(req)
	if err != nil {
		return time.Time{}, false, err
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		return time.Time{}, true, nil
	}
	if resp.StatusCode != http.StatusOK {
		return time.Time{}, false, fmt.Errorf("RDAP returned HTTP %d for %s", resp.StatusCode, domain)
	}

	var rdap rdapResponse
	if err := json.NewDecoder(resp.Body).Decode(&rdap); err != nil {
		return time.Time{}, false, fmt.Errorf("parse RDAP response: %w", err)
	}

	// Find the "registration" event.
	for _, ev := range rdap.Events {
		if strings.EqualFold(ev.Action, "registration") {
			t, err := time.Parse(time.RFC3339, ev.Date)
			if err != nil {
				// Try alternative format used by some registrars.
				t, err = time.Parse("2006-01-02T15:04:05Z0700", ev.Date)
			}
			if err == nil {
				return t, false, nil
			}
		}
	}

	// Registration event not found (unusual but possible for some TLDs).
	return time.Time{}, true, nil
}
