package hostclaim

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var cacheNow = time.Date(2026, 12, 10, 10, 0, 0, 0, time.UTC)

func mustHost(t *testing.T, s string) HostID {
	t.Helper()
	id, err := ParseHostID(s)
	require.NoError(t, err)
	return id
}

func TestNonceCache_should_RejectReplay_When_NonceCommittedInsideTTL(t *testing.T) {
	t.Parallel()
	c := NewNonceCache(NonceCacheConfig{GlobalCap: 10, PerHostQuota: 5, TTL: time.Minute})
	h := mustHost(t, srcHostID)
	assert.False(t, c.Peek(h, "n1", cacheNow))

	require.True(t, c.Commit(h, "n1", cacheNow))

	assert.True(t, c.Peek(h, "n1", cacheNow.Add(5*time.Second)), "replay inside the TTL is seen")
	assert.False(t, c.Commit(h, "n1", cacheNow.Add(5*time.Second)), "a second commit of the same nonce is refused")
}

func TestNonceCache_should_ForgetNonce_When_TTLElapsed(t *testing.T) {
	t.Parallel()
	c := NewNonceCache(NonceCacheConfig{GlobalCap: 10, PerHostQuota: 5, TTL: time.Minute})
	h := mustHost(t, srcHostID)
	require.True(t, c.Commit(h, "n1", cacheNow))

	assert.False(t, c.Peek(h, "n1", cacheNow.Add(time.Minute+time.Second)))
}

func TestNonceCache_should_NotCommit_When_OnlyPeeked(t *testing.T) {
	t.Parallel()
	c := NewNonceCache(NonceCacheConfig{GlobalCap: 10, PerHostQuota: 5, TTL: time.Minute})
	h := mustHost(t, srcHostID)

	for i := 0; i < 20; i++ {
		c.Peek(h, fmt.Sprintf("n%d", i), cacheNow)
	}

	assert.Zero(t, c.Len(), "Peek is read-only")
}

func TestNonceCache_should_ScopeNoncesByHost_When_SameNonceFromTwoHosts(t *testing.T) {
	t.Parallel()
	c := NewNonceCache(NonceCacheConfig{GlobalCap: 10, PerHostQuota: 5, TTL: time.Minute})
	a, b := mustHost(t, srcHostID), mustHost(t, tgtHostID)
	require.True(t, c.Commit(a, "n1", cacheNow))

	assert.False(t, c.Peek(b, "n1", cacheNow))
	assert.True(t, c.Commit(b, "n1", cacheNow))
}

func TestNonceCache_should_NotEvictOtherHostsNonces_When_UntrustedKeyFloods(t *testing.T) {
	t.Parallel()
	var evictedFor []string
	c := NewNonceCache(NonceCacheConfig{GlobalCap: 1000, PerHostQuota: 100, TTL: time.Minute,
		OnEvict: func(h HostID) { evictedFor = append(evictedFor, h.String()) }})
	trusted, flooder := mustHost(t, srcHostID), mustHost(t, tgtHostID)
	require.True(t, c.Commit(trusted, "kept", cacheNow))

	// The flooder is an approved host that exceeds its own quota.
	for i := 0; i < 10_000; i++ {
		c.Commit(flooder, fmt.Sprintf("flood-%d", i), cacheNow)
	}

	assert.True(t, c.Peek(trusted, "kept", cacheNow), "a quota overrun evicts only the sender's own oldest entries")
	assert.False(t, c.Peek(flooder, "flood-0", cacheNow), "the flooder's oldest entry was evicted")
	assert.True(t, c.Peek(flooder, "flood-9999", cacheNow))
	require.NotEmpty(t, evictedFor)
	for _, h := range evictedFor {
		assert.Equal(t, flooder.String(), h)
	}
}

func TestNonceCache_should_EvictOldest_When_GlobalCapReached(t *testing.T) {
	t.Parallel()
	evictions := 0
	c := NewNonceCache(NonceCacheConfig{GlobalCap: 3, PerHostQuota: 3, TTL: time.Minute, OnEvict: func(HostID) { evictions++ }})
	a, b := mustHost(t, srcHostID), mustHost(t, tgtHostID)
	require.True(t, c.Commit(a, "a1", cacheNow))
	require.True(t, c.Commit(b, "b1", cacheNow.Add(time.Second)))
	require.True(t, c.Commit(b, "b2", cacheNow.Add(2*time.Second)))

	require.True(t, c.Commit(b, "b3", cacheNow.Add(3*time.Second)))

	assert.Equal(t, 3, c.Len())
	assert.Equal(t, 1, evictions)
	assert.False(t, c.Peek(a, "a1", cacheNow.Add(3*time.Second)), "the globally oldest entry went")
}
