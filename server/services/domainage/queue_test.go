package domainage

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLookup_should_ShareOneRequest_When_TheSameDomainIsAskedForTogether(t *testing.T) {
	t.Parallel()
	release := make(chan struct{})
	var once sync.Once
	d, calls := countingChecker(func() (*http.Response, error) { <-release; return established() })
	t.Cleanup(func() { once.Do(func() { close(release) }) })

	var wg sync.WaitGroup
	wg.Go(func() { _, _ = d.IsNewlyRegistered(context.Background(), "same.xyz") })
	require.Eventually(t, func() bool { return calls.Load() == 1 }, 5*time.Second, 5*time.Millisecond)
	d.Prefetch("same.xyz")
	wg.Go(func() { _, _ = d.IsNewlyRegistered(context.Background(), "same.xyz") })
	once.Do(func() { close(release) })
	wg.Wait()

	assert.EqualValues(t, 1, calls.Load())
}

func TestPrefetch_should_RetryQueuedDomains_When_APauseEnds(t *testing.T) {
	t.Parallel()
	var limited atomic.Bool
	limited.Store(true)
	d, calls := countingChecker(func() (*http.Response, error) {
		if limited.CompareAndSwap(true, false) {
			return &http.Response{StatusCode: 429, Header: http.Header{"Retry-After": {"2"}}, Body: http.NoBody}, nil
		}
		return established()
	})
	var mu sync.Mutex
	now := time.Now()
	d.now = func() time.Time { mu.Lock(); defer mu.Unlock(); return now }
	d.sleep = func(wait time.Duration) { mu.Lock(); now = now.Add(wait); mu.Unlock() }
	d.maxPending = 1

	d.Prefetch("a.xyz")
	d.Prefetch("b.xyz")

	require.Eventually(t, func() bool {
		_, knownA := d.Cached("a.xyz")
		_, knownB := d.Cached("b.xyz")
		return knownA && knownB
	}, 5*time.Second, 5*time.Millisecond, "a pause delays queued domains; it does not drop them")
	assert.EqualValues(t, 3, calls.Load())
}

func TestPrefetch_should_DropTheOldest_When_TheQueueIsFull(t *testing.T) {
	t.Parallel()
	release := make(chan struct{})
	var once sync.Once
	var mu sync.Mutex
	var asked []string
	d := NewDomainAgeChecker(true)
	d.SetTransport(rdapFunc(func(r *http.Request) (*http.Response, error) {
		mu.Lock()
		asked = append(asked, r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:])
		mu.Unlock()
		<-release
		return established()
	}))
	d.maxPending, d.maxQueued = 1, 2
	t.Cleanup(func() { once.Do(func() { close(release) }) })

	d.Prefetch("a.xyz")
	require.Eventually(t, func() bool { mu.Lock(); defer mu.Unlock(); return len(asked) == 1 }, 5*time.Second, 5*time.Millisecond)
	for _, domain := range []string{"b.xyz", "c.xyz", "d.xyz"} {
		d.Prefetch(domain)
	}
	once.Do(func() { close(release) })

	require.Eventually(t, func() bool { _, known := d.Cached("d.xyz"); return known }, 5*time.Second, 5*time.Millisecond)
	mu.Lock()
	defer mu.Unlock()
	assert.ElementsMatch(t, []string{"a.xyz", "c.xyz", "d.xyz"}, asked, "the newest requests win; b was dropped")
}
