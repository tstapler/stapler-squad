package triage

import (
	"context"
	"sync"
	"testing"

	"github.com/tstapler/stapler-squad/session"
	"github.com/tstapler/stapler-squad/session/headless"
)

const (
	derivedACJSON   = `{"acceptance_criteria":[{"index":0,"text":"go test ./foo passes","status":"pending"}]}`
	emptyDerivation = `{"acceptance_criteria":[]}`
)

// newTestHandlers builds handlers over real storage with no core ports wired;
// backlogsvc's own tests cover the methods wired to them.
func newTestHandlers(t *testing.T, storage *session.Storage) *TriageHandlers {
	t.Helper()
	return New(Deps{Storage: storage, ShutdownCtx: t.Context()})
}

type fakePoolCall struct {
	key        headless.FeatureKey
	userPrompt string
}

// fakeHeadlessPool answers every call with response and records what it was asked.
type fakeHeadlessPool struct {
	mu       sync.Mutex
	response string
	calls    []fakePoolCall
}

func (f *fakeHeadlessPool) CallBlocking(_ context.Context, key headless.FeatureKey, _, userPrompt string, _ headless.CallOptions, sink headless.CostSink) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, fakePoolCall{key: key, userPrompt: userPrompt})
	sink(0, true)
	return f.response, nil
}

func (f *fakeHeadlessPool) firstCall() fakePoolCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.calls) == 0 {
		return fakePoolCall{}
	}
	return f.calls[0]
}

func intPtr(v int) *int { return &v }
