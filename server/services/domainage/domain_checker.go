// Package domainage checks how recently the domains in a shell command were registered (RDAP).
package domainage

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"golang.org/x/net/publicsuffix"

	"github.com/tstapler/stapler-squad/log"
)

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
	// The registered (eTLD+1) forms of the hosts above: extraction reduces
	// registry.npmjs.org to npmjs.org, pkg.go.dev to go.dev, and so on.
	// Release and CDN hosts under github.com's own shared suffix; nobody can register
	// a name there, unlike the user-claimable names the shared-suffix rule asks about.
	"objects.githubusercontent.com": true, "release-assets.githubusercontent.com": true,
	"npmjs.org": true, "go.dev": true, "docker.com": true, "docker.io": true,
	"pythonhosted.org": true, "githubusercontent.com": true,
}

const (
	// failureTTL keeps a failed lookup so a burst of calls does not repeat it.
	failureTTL = time.Minute
	// unservedTLDTTL keeps the answer that rdap.org has no service for a TLD.
	unservedTLDTTL = 6 * time.Hour
	// bootstrapTTL is how long the IANA list of served TLDs is kept.
	bootstrapTTL = 24 * time.Hour
	// maxRDAPBody bounds how much of an RDAP answer is read.
	maxRDAPBody = 1 << 20
	// maxPrefetchPause bounds one wait for a rate-limit pause, so a queued slot is not held for long.
	maxPrefetchPause = 2 * time.Second

	defaultMaxEntries = 4096
	defaultMaxPending = 16
	defaultMaxQueued  = 256
	// maxPauseRetries bounds how often one prefetched domain waits out a rate-limit pause.
	maxPauseRetries = 3

	// maxParallelLookups bounds simultaneous RDAP requests from every caller.
	maxParallelLookups = 3
	// rateLimitBackoff is how long lookups pause after RDAP answers 429 without saying.
	rateLimitBackoff = 30 * time.Second
	maxRetryAfter    = 5 * time.Minute

	// expansionChars mark a host that is not known until a shell expands it.
	expansionChars = "$`{}*%"
)

// domainCacheEntry is an in-memory cache entry for a domain registration date.
type domainCacheEntry struct {
	registrationDate time.Time
	failure          error         // the lookup failed; registrationDate is meaningless
	ttl              time.Duration // overrides the usual lifetime when set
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
	queued     map[string]bool // domains waiting for a Prefetch slot
	queue      []string
	maxEntries int
	maxPending int
	maxQueued  int
	now        func() time.Time
	sleep      func(time.Duration)
	slots      chan struct{}      // one token per RDAP request in flight
	backoff    time.Time          // no requests before this, after a 429
	flights    map[string]*flight // lookups in progress, one per domain

	bootstrapMu     sync.Mutex
	servedTLDs      map[string]bool // from the IANA bootstrap list; nil until read
	bootstrapTime   time.Time
	bootstrapFailed time.Time // when the list last failed to load
	bootstrapCall   *bootstrapCall
}

// flight is one lookup in progress; everyone asking for the domain waits on it.
type flight struct {
	done chan struct{}
	date time.Time
	err  error
}

// errPaused is returned while lookups are paused after a rate-limit answer.
var errPaused = errors.New("RDAP is rate limiting lookups")

// NewDomainAgeChecker creates a DomainAgeChecker with sensible defaults.
// Set enabled=false to disable RDAP lookups (no-op mode).
func NewDomainAgeChecker(enabled bool) *DomainAgeChecker {
	return &DomainAgeChecker{
		cache: make(map[string]domainCacheEntry),
		httpClient: &http.Client{
			Timeout: 3 * time.Second,
		},
		cacheTTL:   24 * time.Hour,
		newThresh:  30 * 24 * time.Hour, // 30 days
		enabled:    enabled,
		maxEntries: defaultMaxEntries,
		maxPending: defaultMaxPending,
		maxQueued:  defaultMaxQueued,
		now:        time.Now,
		sleep:      time.Sleep,
		slots:      make(chan struct{}, maxParallelLookups),
		flights:    make(map[string]*flight),
	}
}

// SetTransport replaces the RDAP client's transport; tests use it to fake RDAP.
func (d *DomainAgeChecker) SetTransport(rt http.RoundTripper) {
	d.httpClient.Transport = rt
}

// IsNewlyRegistered returns true if the domain was registered within the threshold
// and the check is enabled. An error means the age could not be determined; callers
// must not read it as "established". That includes a domain RDAP has no usable record
// of (404, which rdap.org also answers for TLDs it does not serve, or no parseable
// registration date): it is unverified, and the failure is remembered only briefly.
func (d *DomainAgeChecker) IsNewlyRegistered(ctx context.Context, domain string) (bool, error) {
	if d.exempt(domain) {
		return false, nil
	}
	if !validHostname(domain) {
		return false, fmt.Errorf("%q is not a hostname that can be looked up", domain)
	}
	if underSharedSuffix(domain) {
		return false, fmt.Errorf("%q is a name under a shared suffix, which has no registration of its own to age", domain)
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
	if underSharedSuffix(domain) {
		return false, false
	}
	d.mu.RLock()
	defer d.mu.RUnlock()
	entry, ok := d.cache[domain]
	if !ok || d.expired(entry) || entry.failure != nil {
		return false, false
	}
	return d.isRecent(entry.registrationDate), true
}

// Prefetch looks domain up in the background so a later Cached call can answer. At
// most one lookup per domain, and at most maxPending lookups overall, run at a time,
// each bounded by the HTTP client's timeout.
func (d *DomainAgeChecker) Prefetch(domain string) {
	if d.exempt(domain) || !validHostname(domain) || underSharedSuffix(domain) {
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if entry, ok := d.cache[domain]; ok && !d.expired(entry) {
		return
	}
	if d.pending[domain] || d.queued[domain] {
		return
	}
	if len(d.pending) >= d.maxPending {
		d.enqueueLocked(domain)
		return
	}
	d.startPrefetchLocked(domain)
}

// enqueueLocked queues domain; when the queue is full the oldest entry makes room, since
// the newest request is the one a command is waiting on.
func (d *DomainAgeChecker) enqueueLocked(domain string) {
	if d.queued == nil {
		d.queued = make(map[string]bool)
	}
	if len(d.queue) >= d.maxQueued && len(d.queue) > 0 {
		delete(d.queued, d.queue[0])
		d.queue = d.queue[1:]
	}
	if d.maxQueued > 0 {
		d.queued[domain] = true
		d.queue = append(d.queue, domain)
	}
}

// startPrefetchLocked runs domain, then the queued domains in turn, in one goroutine.
// A rate-limit pause delays a domain; it is looked up again when the pause ends.
func (d *DomainAgeChecker) startPrefetchLocked(domain string) {
	if d.pending == nil {
		d.pending = make(map[string]bool)
	}
	d.pending[domain] = true
	go func() {
		for retries := 0; domain != ""; {
			_, err := d.IsNewlyRegistered(context.Background(), domain)
			if wait := d.backoffRemaining(); err != nil && wait > 0 && retries < maxPauseRetries && d.pausedBy(err) {
				retries++
				d.sleep(min(wait, maxPrefetchPause))
				continue
			}
			if err != nil {
				log.Debug("[DomainAgeChecker] prefetch failed", "domain", domain, "err", err)
			}
			retries = 0
			d.mu.Lock()
			delete(d.pending, domain)
			domain = d.nextQueuedLocked()
			if domain != "" {
				d.pending[domain] = true
			}
			d.mu.Unlock()
		}
	}()
}

// pausedBy reports whether err is a rate-limit answer or the pause that follows one.
func (d *DomainAgeChecker) pausedBy(err error) bool {
	var limited *rateLimitedError
	return errors.Is(err, errPaused) || errors.As(err, &limited)
}

func (d *DomainAgeChecker) nextQueuedLocked() string {
	for len(d.queue) > 0 {
		next := d.queue[0]
		d.queue = d.queue[1:]
		delete(d.queued, next)
		if entry, ok := d.cache[next]; !ok || d.expired(entry) {
			return next
		}
	}
	return ""
}

// exempt reports whether domain needs no age check at all: the known-safe hosts,
// single-label names, and names under the private suffixes (.local, .internal, .lan,
// .home, .corp and the like). Those are not delegated in public DNS, so they have no
// registration date to age; they stay exempt for that reason, not as a judgement that
// they are safe. A host that depends on shell expansion is never exempt, whatever
// suffix it appears to end in.
func (d *DomainAgeChecker) exempt(domain string) bool {
	if !d.enabled {
		return true
	}
	if strings.ContainsAny(domain, expansionChars) {
		return false
	}
	if knownSafeHosts[domain] || !strings.Contains(domain, ".") {
		return true // single-label names are local
	}
	return slices.ContainsFunc(privateSuffixes, func(s string) bool { return strings.HasSuffix(domain, s) })
}

// underSharedSuffix reports whether domain is a name under a suffix from the public suffix
// list's private section (github.io, ngrok.io, herokuapp.com): whoever claims the name
// there owns it, RDAP has no record of it, and the registered parent's age says nothing
// about it, so its age cannot be established.
func underSharedSuffix(domain string) bool {
	suffix, icann := publicsuffix.PublicSuffix(domain)
	return !icann && strings.Contains(suffix, ".") && domain != suffix
}

// validHostname accepts letters (including IDN), digits, "-", "_" and ".".
func validHostname(domain string) bool {
	return domain != "" && !strings.ContainsFunc(domain, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && !strings.ContainsRune("-_.", r)
	})
}

func (d *DomainAgeChecker) isRecent(registered time.Time) bool {
	return !registered.IsZero() && d.now().Sub(registered) < d.newThresh
}

func (d *DomainAgeChecker) expired(entry domainCacheEntry) bool {
	ttl := d.cacheTTL
	if entry.failure != nil {
		ttl = failureTTL
	}
	if entry.ttl > 0 {
		ttl = entry.ttl
	}
	return d.now().Sub(entry.cachedAt) >= ttl
}

// NewDomainThreshold returns how old a domain must be to be considered "established".
func (d *DomainAgeChecker) NewDomainThreshold() time.Duration {
	return d.newThresh
}

// lookupRegistrationDate returns the registration date for a domain, using the cache.
// Callers asking for a domain already being looked up wait for that lookup instead of
// sending another request; if its caller gave up they take over.
func (d *DomainAgeChecker) lookupRegistrationDate(ctx context.Context, domain string) (time.Time, error) {
	for {
		d.mu.Lock()
		if entry, ok := d.cache[domain]; ok && !d.expired(entry) {
			d.mu.Unlock()
			return entry.registrationDate, entry.failure
		}
		if running, ok := d.flights[domain]; ok {
			d.mu.Unlock()
			select {
			case <-running.done:
			case <-ctx.Done():
				return time.Time{}, ctx.Err()
			}
			if gaveUp(running.err) && ctx.Err() == nil {
				continue
			}
			return running.date, running.err
		}
		own := &flight{done: make(chan struct{}), err: errLookupUnfinished}
		d.flights[domain] = own
		d.mu.Unlock()
		d.runFlight(ctx, domain, own)
		return own.date, own.err
	}
}

// errLookupUnfinished is what waiters see if a lookup ended without an answer, as a panic would.
var errLookupUnfinished = errors.New("the lookup did not finish")

// runFlight does the lookup; a deferred cleanup always releases the waiters.
func (d *DomainAgeChecker) runFlight(ctx context.Context, domain string, own *flight) {
	defer func() {
		d.mu.Lock()
		delete(d.flights, domain)
		d.mu.Unlock()
		close(own.done)
	}()
	own.date, own.err = d.fetchAndStore(ctx, domain)
}

func gaveUp(err error) bool {
	return errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)
}

// fetchAndStore asks RDAP and remembers the answer, unless the caller gave up.
func (d *DomainAgeChecker) fetchAndStore(ctx context.Context, domain string) (time.Time, error) {
	if wait := d.backoffRemaining(); wait > 0 {
		return time.Time{}, fmt.Errorf("%w; not asking again for %s", errPaused, wait.Round(time.Second))
	}
	regDate, err := d.fetchInSlot(ctx, domain)
	var limited *rateLimitedError
	switch {
	case err == nil:
		d.store(domain, domainCacheEntry{registrationDate: regDate})
		return regDate, nil
	case ctx.Err() != nil:
		return time.Time{}, err // the caller gave up; remembering it would block the next try
	case errors.As(err, &limited):
		d.pauseFor(limited.retryAfter)
		return time.Time{}, err
	case errors.Is(err, errNoRDAPRecord) && !d.tldServed(ctx, domain):
		err = fmt.Errorf("%w: rdap.org has no service for the TLD of %s", errUnservedTLD, domain)
		d.store(domain, domainCacheEntry{failure: err, ttl: unservedTLDTTL})
		return time.Time{}, err
	default:
		log.Warn("[DomainAgeChecker] RDAP lookup failed", "domain", domain, "err", err)
		d.store(domain, domainCacheEntry{failure: err})
		return time.Time{}, err
	}
}

// fetchInSlot asks RDAP while holding one of the lookup slots, and releases it before any
// other work (such as reading the bootstrap list) is done on the answer.
func (d *DomainAgeChecker) fetchInSlot(ctx context.Context, domain string) (time.Time, error) {
	select {
	case d.slots <- struct{}{}:
		defer func() { <-d.slots }()
	case <-ctx.Done():
		return time.Time{}, ctx.Err() // gave up waiting for a turn: not a failure of the domain
	}
	return fetchRDAPRegistrationDate(ctx, d.httpClient, domain)
}

func (d *DomainAgeChecker) backoffRemaining() time.Duration {
	d.mu.RLock()
	defer d.mu.RUnlock()
	return d.backoff.Sub(d.now())
}

func (d *DomainAgeChecker) pauseFor(wait time.Duration) {
	if wait <= 0 {
		wait = rateLimitBackoff
	}
	d.mu.Lock()
	d.backoff = d.now().Add(min(wait, maxRetryAfter))
	d.mu.Unlock()
}

// rateLimitedError is RDAP answering 429; retryAfter is zero when it did not say.
type rateLimitedError struct {
	domain     string
	retryAfter time.Duration
}

func (e *rateLimitedError) Error() string {
	return fmt.Sprintf("RDAP returned HTTP %d for %s", http.StatusTooManyRequests, e.domain)
}

// store records entry, evicting expired and then the oldest entries past maxEntries.
func (d *DomainAgeChecker) store(domain string, entry domainCacheEntry) {
	entry.cachedAt = d.now()
	d.mu.Lock()
	defer d.mu.Unlock()
	if _, replacing := d.cache[domain]; !replacing {
		d.makeRoomLocked()
	}
	d.cache[domain] = entry
}

func (d *DomainAgeChecker) makeRoomLocked() {
	for key, old := range d.cache {
		if len(d.cache) < d.maxEntries {
			return
		}
		if d.expired(old) {
			delete(d.cache, key)
		}
	}
	for len(d.cache) > 0 && len(d.cache) >= d.maxEntries {
		delete(d.cache, d.oldestLocked())
	}
}

func (d *DomainAgeChecker) oldestLocked() string {
	oldest, first := "", true
	var oldestAt time.Time
	for key, entry := range d.cache {
		if first || entry.cachedAt.Before(oldestAt) {
			oldest, oldestAt, first = key, entry.cachedAt, false
		}
	}
	return oldest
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

// errUnservedTLD is an answer for a TLD that has no RDAP service, so its names cannot be aged.
var errUnservedTLD = errors.New("TLD is not served by RDAP")

// ianaBootstrapURL lists the TLDs that have an RDAP service.
const ianaBootstrapURL = "https://data.iana.org/rdap/dns.json"

// tldServed reports whether domain's TLD has an RDAP service. When the list cannot be
// read it says true, so the answer is retried after the short window rather than kept.
// bootstrapCall is a read of the bootstrap list in progress; concurrent lookups wait for it.
type bootstrapCall struct{ done chan struct{} }

func (d *DomainAgeChecker) tldServed(ctx context.Context, domain string) bool {
	tld := domain[strings.LastIndex(domain, ".")+1:]
	d.bootstrapMu.Lock()
	switch {
	case d.servedTLDs != nil && d.now().Sub(d.bootstrapTime) < bootstrapTTL:
		defer d.bootstrapMu.Unlock()
		return d.servedTLDs[tld]
	case !d.bootstrapFailed.IsZero() && d.now().Sub(d.bootstrapFailed) < failureTTL:
		d.bootstrapMu.Unlock()
		return true
	}
	if call := d.bootstrapCall; call != nil {
		d.bootstrapMu.Unlock()
		select {
		case <-call.done:
			return d.tldServed(ctx, domain)
		case <-ctx.Done():
			return true
		}
	}
	call := &bootstrapCall{done: make(chan struct{})}
	d.bootstrapCall = call
	d.bootstrapMu.Unlock()

	served, err := fetchServedTLDs(ctx, d.httpClient)
	d.bootstrapMu.Lock()
	defer d.bootstrapMu.Unlock()
	d.bootstrapCall = nil
	defer close(call.done)
	if err != nil {
		log.Debug("[DomainAgeChecker] RDAP bootstrap list unavailable", "err", err)
		if ctx.Err() == nil {
			d.bootstrapFailed = d.now()
		}
		return true
	}
	d.servedTLDs, d.bootstrapTime = served, d.now()
	return served[tld]
}

func fetchServedTLDs(ctx context.Context, client *http.Client) (map[string]bool, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, ianaBootstrapURL, nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("RDAP bootstrap list: HTTP %d", resp.StatusCode)
	}
	var list struct {
		Services [][][]string `json:"services"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxRDAPBody*8)).Decode(&list); err != nil {
		return nil, err
	}
	served := map[string]bool{}
	for _, service := range list.Services {
		if len(service) > 0 {
			for _, tld := range service[0] {
				served[strings.ToLower(tld)] = true
			}
		}
	}
	return served, nil
}

// errNoRDAPRecord is a 404 from RDAP.
var errNoRDAPRecord = errors.New("RDAP has no registration record")

// rdapDateLayouts are the forms a registration date comes in, date-only included.
var rdapDateLayouts = []string{time.RFC3339, "2006-01-02T15:04:05Z0700", "2006-01-02T15:04:05", "2006-01-02"}

func parseRDAPDate(text string) (time.Time, error) {
	var err error
	for _, layout := range rdapDateLayouts {
		var t time.Time
		if t, err = time.Parse(layout, text); err == nil {
			return t, nil
		}
	}
	return time.Time{}, err
}

// fetchRDAPRegistrationDate queries rdap.org for the registration date of domain. Any
// answer that does not give a usable date is an error, never "not new".
func fetchRDAPRegistrationDate(ctx context.Context, client *http.Client, domain string) (time.Time, error) {
	endpoint := "https://rdap.org/domain/" + url.PathEscape(domain)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return time.Time{}, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "claude-squad-domain-checker/1.0")

	resp, err := client.Do(req)
	if err != nil {
		return time.Time{}, err
	}
	defer resp.Body.Close()

	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusNotFound:
		return time.Time{}, fmt.Errorf("%w for %s", errNoRDAPRecord, domain)
	case http.StatusTooManyRequests:
		seconds, _ := strconv.Atoi(resp.Header.Get("Retry-After"))
		return time.Time{}, &rateLimitedError{domain: domain, retryAfter: time.Duration(seconds) * time.Second}
	default:
		return time.Time{}, fmt.Errorf("RDAP returned HTTP %d for %s", resp.StatusCode, domain)
	}

	var rdap rdapResponse
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxRDAPBody)).Decode(&rdap); err != nil {
		return time.Time{}, fmt.Errorf("parse RDAP response: %w", err)
	}
	if rdap.ErrorCode != 0 {
		return time.Time{}, fmt.Errorf("RDAP answered error %d for %s", rdap.ErrorCode, domain)
	}
	for _, ev := range rdap.Events {
		if !strings.EqualFold(ev.Action, "registration") {
			continue
		}
		t, err := parseRDAPDate(ev.Date)
		if err != nil {
			return time.Time{}, fmt.Errorf("RDAP registration date %q for %s: %w", ev.Date, domain, err)
		}
		return t, nil
	}
	return time.Time{}, fmt.Errorf("RDAP has no registration event for %s", domain)
}
