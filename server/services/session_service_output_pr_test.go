package services

import (
	"context"
	"testing"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/github"
	"github.com/tstapler/stapler-squad/server/services/internal/svctest"
	"github.com/tstapler/stapler-squad/session/backlog"
	"github.com/tstapler/stapler-squad/session/headless"
	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/instance/fields"
)

// A PR URL read from one-shot output is saved on the session only for the
// session's own repo, or for another repo when verified as the session's.
func TestRunOneShot_should_RecordOutputPR_Only_When_ItCanBeTiedToTheSession(t *testing.T) {
	t.Parallel()
	const own, other = "https://github.com/acme/app/pull/5", "https://github.com/elsewhere/app/pull/5"
	for name, tc := range map[string]struct {
		url      string
		listener bool
		want     string
	}{
		"session repo":                  {url: own, want: own},
		"other repo, no listener":       {url: other},
		"other repo, branch not ours":   {url: other, listener: true},
		"session repo, with a listener": {url: own, listener: true, want: own},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			fix := setupForkTestFixture(t)
			dir := t.TempDir()
			svctest.RunGit(t, dir, "init", "-q")
			svctest.RunGit(t, dir, "remote", "add", "origin", "https://github.com/acme/app.git")
			inst := instance.NewWithData(fields.Data{Title: "output-pr", UUID: uuid.NewString(), Path: dir, Branch: "feat/x"})
			svctest.AddInstanceToPoller(fix.poller, inst)
			runner := headless.NewFakeRunner(`{"type":"result","session_id":"s","result":"unused"}`)
			fix.svc.SetHeadlessPool(headless.NewPoolWithRunner(headless.PoolConfig{}, runner))
			fix.svc.SetHeadlessClient(prWiringClient("done\n" + tc.url))
			if tc.listener {
				listener := backlog.NewBacklogLifecycleListener(fix.storage)
				listener.SetPRByNumberFinder(func(context.Context, string, string, int) (*github.PRInfo, error) {
					return &github.PRInfo{HeadRef: "not-ours"}, nil
				})
				fix.svc.SetBacklogLifecycleListener(listener)
			}

			resp, err := fix.svc.RunOneShot(context.Background(), connect.NewRequest(&sessionv1.RunOneShotRequest{SessionId: inst.UUID, Prompt: "ship"}))
			require.NoError(t, err)

			assert.Equal(t, tc.url, resp.Msg.PrUrl)
			assert.Equal(t, tc.want, inst.Snapshot().GitHub.GitHubPRURL)
		})
	}
}

type optsClient struct{ opts headless.CallOptions }

func (c *optsClient) CallBlocking(_ context.Context, _ headless.FeatureKey, _, _ string, opts headless.CallOptions, _ headless.CostSink) (string, error) {
	c.opts = opts
	return "done", nil
}

func TestRunOneShot_should_UseAFreshSession_When_Calling(t *testing.T) {
	t.Parallel()
	fix := setupForkTestFixture(t)
	inst := instance.NewWithData(fields.Data{Title: "one-shot", UUID: uuid.NewString(), Path: t.TempDir()})
	svctest.AddInstanceToPoller(fix.poller, inst)
	fix.svc.SetHeadlessPool(headless.NewPoolWithRunner(headless.PoolConfig{}, headless.NewFakeRunner()))
	client := &optsClient{}
	fix.svc.SetHeadlessClient(client)

	_, err := fix.svc.RunOneShot(context.Background(), connect.NewRequest(&sessionv1.RunOneShotRequest{SessionId: inst.UUID, Prompt: "ship"}))

	require.NoError(t, err)
	assert.True(t, client.opts.FreshSession)
}
