package hostclaim

import (
	"container/list"
	"sync"
	"time"
)

// NonceCacheConfig sizes a NonceCache.
type NonceCacheConfig struct {
	GlobalCap    int           // total live nonces; the globally oldest is evicted past it
	PerHostQuota int           // live nonces per host; a host over it evicts only its own oldest
	TTL          time.Duration // 2x the request skew window
	// OnEvict is called once per eviction with the host whose entry went (the metric hook
	// for peer_nonce_cache_evictions_total).
	OnEvict func(HostID)
}

// NonceCache remembers (host, nonce) pairs for TTL so a captured request cannot be replayed.
// Peek is read-only and Commit records; the caller commits only after the trust gate, so an
// enrolled but unapproved key can neither read nor flush entries.
type NonceCache struct {
	mu     sync.Mutex
	cfg    NonceCacheConfig
	all    *list.List // *nonceEntry, oldest first
	byKey  map[nonceKey]*list.Element
	perHst map[string]*list.List
}

type nonceKey struct{ host, nonce string }

type nonceEntry struct {
	key  nonceKey
	host HostID
	at   time.Time
}

// NewNonceCache returns an empty cache. Non-positive limits fall back to conservative defaults.
func NewNonceCache(cfg NonceCacheConfig) *NonceCache {
	if cfg.GlobalCap <= 0 {
		cfg.GlobalCap = 10_000
	}
	if cfg.PerHostQuota <= 0 {
		cfg.PerHostQuota = 1_000
	}
	if cfg.TTL <= 0 {
		cfg.TTL = 2 * peerRequestMaxSkew
	}
	return &NonceCache{cfg: cfg, all: list.New(), byKey: map[nonceKey]*list.Element{}, perHst: map[string]*list.List{}}
}

// Len reports the number of live entries (after the last purge).
func (c *NonceCache) Len() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.all.Len()
}

// Peek reports whether (host, nonce) was committed within the TTL. It never writes.
func (c *NonceCache) Peek(host HostID, nonce string, now time.Time) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	el, ok := c.byKey[nonceKey{host.String(), nonce}]
	if !ok {
		return false
	}
	return now.Sub(el.Value.(*nonceEntry).at) <= c.cfg.TTL
}

// Commit records (host, nonce) and returns true, or returns false when it is already live.
func (c *NonceCache) Commit(host HostID, nonce string, now time.Time) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.purgeLocked(now)
	key := nonceKey{host.String(), nonce}
	if _, ok := c.byKey[key]; ok {
		return false
	}
	hl := c.perHst[key.host]
	if hl == nil {
		hl = list.New()
		c.perHst[key.host] = hl
	}
	if hl.Len() >= c.cfg.PerHostQuota {
		c.evictLocked(hl.Front().Value.(*nonceEntry))
	} else if c.all.Len() >= c.cfg.GlobalCap {
		c.evictLocked(c.all.Front().Value.(*nonceEntry))
	}
	e := &nonceEntry{key: key, host: host, at: now}
	c.byKey[key] = c.all.PushBack(e)
	c.perHst[key.host].PushBack(e)
	return true
}

func (c *NonceCache) purgeLocked(now time.Time) {
	for el := c.all.Front(); el != nil; el = c.all.Front() {
		e := el.Value.(*nonceEntry)
		if now.Sub(e.at) <= c.cfg.TTL {
			return
		}
		c.removeLocked(e)
	}
}

func (c *NonceCache) evictLocked(e *nonceEntry) {
	c.removeLocked(e)
	if c.cfg.OnEvict != nil {
		c.cfg.OnEvict(e.host)
	}
}

func (c *NonceCache) removeLocked(e *nonceEntry) {
	if el, ok := c.byKey[e.key]; ok {
		c.all.Remove(el)
		delete(c.byKey, e.key)
	}
	if hl := c.perHst[e.key.host]; hl != nil {
		for el := hl.Front(); el != nil; el = el.Next() {
			if el.Value.(*nonceEntry) == e {
				hl.Remove(el)
				break
			}
		}
		if hl.Len() == 0 {
			delete(c.perHst, e.key.host)
		}
	}
}
