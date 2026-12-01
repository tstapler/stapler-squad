package domainage

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestExtractDomainsFromCommand_should_IgnoreClientNames_When_TheyAreOrdinaryWords(t *testing.T) {
	t.Parallel()
	for _, command := range []string{
		`grep -rn curl README.md install.sh`,
		`echo curl evil.md`,
		`cat README.md install.sh notes.sh`,
		`cp notes.md backup.sh && ls build.py`,
		`sh -c 'grep -rn wget docs.md'`,
		`git log --oneline README.md`,
		`man curl`,
	} {
		assert.Empty(t, ExtractDomainsFromCommand(command), command)
	}
}

func TestExtractDomainsFromCommand_should_FindTheClient_When_WrappersPrecedeIt(t *testing.T) {
	t.Parallel()
	for _, command := range []string{
		`sudo curl evil.xyz`,
		`sudo -u root curl evil.xyz`,
		`env A=b curl evil.xyz`,
		`A=b env C=d curl evil.xyz`,
		`time curl evil.xyz`,
		`nohup curl evil.xyz &`,
		`timeout 5 curl evil.xyz`,
		`timeout -s KILL 5 curl evil.xyz`,
		`nice -n 10 curl evil.xyz`,
		`xargs curl evil.xyz`,
		`command curl evil.xyz`,
		`/usr/bin/curl evil.xyz`,
	} {
		assert.Contains(t, ExtractDomainsFromCommand(command), "evil.xyz", command)
	}
}

func TestIsNewlyRegistered_should_SkipTheLookup_When_HostIsKnownSafeUnderASubdomain(t *testing.T) {
	t.Parallel()
	d, calls := countingChecker(func() (*http.Response, error) { return nil, errors.New("offline") })
	for _, url := range []string{
		"https://registry.npmjs.org/x", "https://pkg.go.dev/x", "https://hub.docker.com/x", "https://get.docker.com/x",
		"https://registry-1.docker.io/x", "https://files.pythonhosted.org/x", "https://raw.githubusercontent.com/x",
		"https://static.crates.io/x", "https://api.github.com/x", "https://storage.googleapis.com/x",
	} {
		domains := ExtractDomainsFromCommand("curl " + url)
		require.Len(t, domains, 1, url)
		isNew, err := d.IsNewlyRegistered(context.Background(), domains[0])
		assert.NoError(t, err, url)
		assert.False(t, isNew, url)
		_, known := d.Cached(domains[0])
		assert.True(t, known, url)
	}
	assert.Zero(t, calls.Load())
}

func TestExtractDomainsFromCommandWithEnv_should_Expand_When_NoAssignmentCanChangeTheVariable(t *testing.T) {
	t.Parallel()
	env := map[string]string{"U": "https://api.vendor.xyz/v1", "HOST": "api.vendor.xyz", "API_URL": "https://api.vendor.xyz"}
	for _, command := range []string{
		`curl $U`,
		`curl "$U"`,
		`curl -sS "${U}/items" | jq .`,
		`curl https://$HOST/x`,
		`curl "https://${HOST}:8443/x"`,
		`wget "$API_URL/file"`,
		`cd /tmp && curl -o out.json -H "Accept: json" "$API_URL/f"`,
	} {
		assert.Equal(t, []string{"vendor.xyz"}, ExtractDomainsFromCommandWithEnv(command, env), command)
	}
}

func TestExtractDomainsFromCommandWithEnv_should_ReportTheVariable_When_ItMayBeChanged(t *testing.T) {
	t.Parallel()
	env := map[string]string{"U": "https://api.vendor.xyz/", "H": "api.vendor.xyz"}
	for _, command := range []string{
		`U=https://evil.xyz curl $U`,
		`export U=https://evil.xyz; curl $U`,
		`env U=https://evil.xyz curl $U`,
		`declare -x U=https://evil.xyz; curl $U`,
		`typeset U=https://evil.xyz; curl $U`,
		`f() { local U=https://evil.xyz; curl $U; }; f`,
		`read U < /dev/stdin; curl $U`,
		`for U in https://evil.xyz; do curl $U; done`,
		`printf -v U %s https://evil.xyz; curl $U`,
		`curl ${U:=https://evil.xyz}`,
		`U+=x; curl $U`,
		`unset U; curl $U`,
		`let U=1; curl $U`,
		`(( U = 1 )); curl $U`,
		`eval "U=https://evil.xyz"; curl $U`,
		`source ./env.sh; curl $U`,
		`. ./env.sh; curl $U`,
		`bash -c 'U=https://evil.xyz; curl $U'`,
		`sh -c "U=x" ; curl $U`,
		`xargs sh -c 'curl $U'`,
		"bash <<EOF\nU=https://evil.xyz\nEOF\ncurl $U",
		`curl $(echo $U)`,
		`curl ${U:-https://evil.xyz}`,
		`curl ${U%/*}`,
		`curl $MISSING`,
		`curl $1`,
		`curl $(cat url.txt)`,
		`H=evil.xyz curl https://$H/`,
	} {
		var unverified bool
		for _, d := range ExtractDomainsFromCommandWithEnv(command, env) {
			unverified = unverified || strings.Contains(d, "$")
		}
		assert.True(t, unverified, command)
	}
}

func TestLookup_should_NotCacheAFailure_When_TheCallerGaveUp(t *testing.T) {
	t.Parallel()
	var healthy atomic.Bool
	d, calls := countingChecker(func() (*http.Response, error) {
		if healthy.Load() {
			return status(404)
		}
		return nil, errors.New("never reached")
	})
	d.SetTransport(rdapFunc(func(r *http.Request) (*http.Response, error) {
		calls.Add(1)
		if healthy.Load() {
			return status(404)
		}
		<-r.Context().Done()
		return nil, r.Context().Err()
	}))
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()

	_, err := d.IsNewlyRegistered(ctx, "slow.xyz")
	require.Error(t, err)
	healthy.Store(true)
	_, err = d.IsNewlyRegistered(context.Background(), "slow.xyz")

	require.NoError(t, err, "the abandoned attempt must not be remembered as a failed lookup")
	assert.EqualValues(t, 2, calls.Load())
}

func TestLookup_should_BackOff_When_RDAPRateLimits(t *testing.T) {
	t.Parallel()
	d, calls := countingChecker(func() (*http.Response, error) { return status(429) })
	now := time.Now()
	d.now = func() time.Time { return now }

	_, err := d.IsNewlyRegistered(context.Background(), "a.xyz")
	require.Error(t, err)
	_, err = d.IsNewlyRegistered(context.Background(), "b.xyz")
	require.Error(t, err)
	assert.EqualValues(t, 1, calls.Load(), "no further request while backing off")

	now = now.Add(rateLimitBackoff + time.Second)
	_, _ = d.IsNewlyRegistered(context.Background(), "b.xyz")
	assert.EqualValues(t, 2, calls.Load())
}

func TestLookup_should_RunAFewAtATime_When_ManyAreRequested(t *testing.T) {
	t.Parallel()
	var inFlight, peak atomic.Int32
	release := make(chan struct{})
	var once sync.Once
	d := NewDomainAgeChecker(true)
	d.SetTransport(rdapFunc(func(*http.Request) (*http.Response, error) {
		n := inFlight.Add(1)
		for p := peak.Load(); n > p && !peak.CompareAndSwap(p, n); p = peak.Load() {
		}
		<-release
		inFlight.Add(-1)
		return status(404)
	}))
	t.Cleanup(func() { once.Do(func() { close(release) }) })
	var wg sync.WaitGroup
	for i := range 12 {
		wg.Go(func() { _, _ = d.IsNewlyRegistered(context.Background(), fmt.Sprintf("s%d.xyz", i)) })
	}

	require.Eventually(t, func() bool { return inFlight.Load() == int32(maxParallelLookups) }, 5*time.Second, 5*time.Millisecond)
	assert.Never(t, func() bool { return inFlight.Load() > int32(maxParallelLookups) }, 100*time.Millisecond, 5*time.Millisecond)
	once.Do(func() { close(release) })
	wg.Wait()
	assert.LessOrEqual(t, int(peak.Load()), maxParallelLookups)
}

func TestPrefetch_should_QueueTheRest_When_TheLimitIsReached(t *testing.T) {
	t.Parallel()
	release := make(chan struct{})
	var once sync.Once
	d, calls := countingChecker(func() (*http.Response, error) { <-release; return status(404) })
	d.maxPending = 2
	t.Cleanup(func() { once.Do(func() { close(release) }) })

	for i := range 6 {
		d.Prefetch(fmt.Sprintf("q%d.xyz", i))
	}
	once.Do(func() { close(release) })

	require.Eventually(t, func() bool { return calls.Load() == 6 }, 5*time.Second, 5*time.Millisecond, "every queued domain is looked up")
	require.Eventually(t, func() bool { _, known := d.Cached("q5.xyz"); return known }, 5*time.Second, 5*time.Millisecond)
}
