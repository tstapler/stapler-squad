package approvals

import (
	"context"
	"errors"
	"net/http"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/pkg/classifier"
	"github.com/tstapler/stapler-squad/server/services/domainage"
)

// A command can set the variable it then reads, so a host written with a variable is
// never resolved from the session's own environment.
func TestHookClassifier_Classify_should_Ask_When_HostIsAVariableTheCommandSets(t *testing.T) {
	t.Parallel()
	for _, command := range []string{
		`USER=evil.xyz; curl https://$USER/`,
		`export HOST=evil.xyz && curl "https://${HOST}/x"`,
		`env H=evil.xyz curl https://$H`,
		`H=evil.xyz curl https://$H`,
		`curl https://$NOT_SET.local`,
		`curl https://${NOT_SET}.internal/`,
	} {
		service := NewHookClassifier(&hookPolicyStub{result: classifier.ClassificationResult{Decision: classifier.AutoAllow}}, nil)
		service.SetDomainChecker(newDomainChecker(400*24*time.Hour), interactiveFinder())
		request := hookRequest("Bash")
		request.Payload.ToolInput = map[string]interface{}{"command": command}
		request.Context.Env = map[string]string{SessionUUIDEnv: testSessionUUID, "USER": "github.com", "HOST": "github.com", "H": "github.com"}

		reply, err := service.Classify(context.Background(), request)

		require.NoError(t, err)
		require.NotNil(t, reply.Output, command)
		assert.Equal(t, "ask", reply.Output.HookSpecificOutput.PermissionDecision, command)
	}
}

func TestResolveSessionID_should_NotMatchASiblingDirectory_When_PathsShareAPrefix(t *testing.T) {
	t.Parallel()
	h, storage := newHandlerWithStorage(t)
	addPausedInstanceWithUUID(t, storage, "short", "aaaabbbb-1111-2222-3333-ffffffffffff", "/projects/app")

	assert.Equal(t, "aaaabbbb-1111-2222-3333-ffffffffffff", h.resolveSessionID("", "/projects/app"))
	assert.Equal(t, "aaaabbbb-1111-2222-3333-ffffffffffff", h.resolveSessionID("", "/projects/app/sub/dir"))
	assert.Equal(t, "", h.resolveSessionID("", "/projects/app-other"))
	assert.Equal(t, "", h.resolveSessionID("", "/projects/application/x"))
}

func manyDomainsCommand(n int) string {
	command := "curl"
	for i := range n {
		command += " https://site" + string(rune('a'+i)) + ".xyz/"
	}
	return command
}

func TestCheckDomains_should_LookDomainsUpTogether_When_CommandNamesSeveral(t *testing.T) {
	t.Parallel()
	const n = 3 // the checker runs at most three lookups at once
	var arrived atomic.Int32
	var wg sync.WaitGroup
	wg.Add(n)
	checker := domainage.NewDomainAgeChecker(true)
	checker.SetTransport(rdapFunc(func(r *http.Request) (*http.Response, error) {
		arrived.Add(1)
		wg.Done()
		done := make(chan struct{})
		go func() { wg.Wait(); close(done) }()
		select {
		case <-done:
			return nil, errors.New("offline")
		case <-r.Context().Done():
			return nil, r.Context().Err()
		}
	}))

	found := checkDomains(context.Background(), checker, manyDomainsCommand(n), true)

	assert.EqualValues(t, n, arrived.Load(), "every lookup was in flight at once")
	assert.NotEmpty(t, found.unverified)
}

func TestCheckDomains_should_GiveUp_When_LookupsOutlastTheBudget(t *testing.T) {
	t.Parallel()
	checker := domainage.NewDomainAgeChecker(true)
	checker.SetTransport(rdapFunc(func(r *http.Request) (*http.Response, error) {
		<-r.Context().Done()
		return nil, r.Context().Err()
	}))
	start := time.Now()
	found := checkDomainsTogether(context.Background(), checker, domainage.ExtractDomainsFromCommand(manyDomainsCommand(2)), 100*time.Millisecond)

	assert.Less(t, time.Since(start), 5*time.Second)
	assert.NotEmpty(t, found.unverified)
}

func TestCheckDomains_should_TreatTheRest_As_Unverified_When_CommandNamesTooMany(t *testing.T) {
	t.Parallel()
	var calls atomic.Int32
	checker := domainage.NewDomainAgeChecker(true)
	checker.SetTransport(rdapFunc(func(*http.Request) (*http.Response, error) {
		calls.Add(1)
		return nil, errors.New("offline")
	}))

	found := checkDomains(context.Background(), checker, manyDomainsCommand(maxCheckedDomains+6), true)

	assert.LessOrEqual(t, int(calls.Load()), maxCheckedDomains)
	assert.NotEmpty(t, found.unverified)
}
