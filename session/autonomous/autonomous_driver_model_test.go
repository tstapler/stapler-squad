package autonomous

import (
	"context"
	"testing"
	"time"

	"github.com/tstapler/stapler-squad/config"
	"github.com/tstapler/stapler-squad/session/claudectl"
	"github.com/tstapler/stapler-squad/session/headless"
	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/instance/fields"
)

// keyRecorder notes each feature key before delegating to the real pool.
type keyRecorder struct {
	pool HeadlessPoolClient
	keys chan headless.FeatureKey
	opts chan headless.CallOptions
}

func (r keyRecorder) CallBlocking(ctx context.Context, key headless.FeatureKey, sys, user string, opts headless.CallOptions, sink headless.CostSink) (string, error) {
	r.keys <- key
	r.opts <- opts
	return r.pool.CallBlocking(ctx, key, sys, user, opts, sink)
}

// Sessions whose UUIDs share a prefix must not share a conversation, and one
// with no UUID must not resume at all.
func TestAutonomousDriver_run_should_NotShareAConversation_When_SessionsDiffer(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		uuid      string
		wantFresh bool
	}{{"abcdefgh-1111", false}, {"abcdefgh-2222", false}, {"", true}} {
		runner := headless.NewFakeRunner(`{"type":"result","session_id":"s1","result":"DONE: ok","total_cost_usd":0}`)
		inst := instance.NewWithData(fields.Data{Title: "test-isolation", UUID: tc.uuid})
		cc, _ := claudectl.NewClaudeController(inst)
		inst.SetControllerForTest(cc)
		keys := make(chan headless.FeatureKey, 1)
		opts := make(chan headless.CallOptions, 1)
		driver := &AutonomousDriver{
			inst:                   inst,
			controller:             cc,
			headlessPool:           keyRecorder{pool: headless.NewPoolWithRunner(headless.PoolConfig{}, runner), keys: keys, opts: opts},
			goal:                   "fix login",
			maxTurns:               1,
			idleSettlePollInterval: testIdleSettlePollInterval,
			idleSettleWindow:       testIdleSettleWindow,
		}
		doneCh := make(chan AutonomousDriverOutcome, 1)
		driver.RegisterCompletionCallback(func(_ string, o AutonomousDriverOutcome) { doneCh <- o })

		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		go pumpIdleSignals(ctx, cc)
		if err := driver.Start(ctx); err != nil {
			t.Fatalf("Start() failed: %v", err)
		}
		select {
		case <-doneCh:
		case <-ctx.Done():
			t.Fatal("timed out waiting for the driver")
		}
		if key, want := <-keys, headless.FeatureKeyAutonomousFix+headless.FeatureKey(":"+tc.uuid); key != want {
			t.Errorf("want key %q, got %q", want, key)
		}
		if got := (<-opts).FreshSession; got != tc.wantFresh {
			t.Errorf("uuid %q: FreshSession = %v, want %v", tc.uuid, got, tc.wantFresh)
		}
	}
}

// The driver's feature key carries a per-session suffix; the autonomous_fix
// model pin and user override must still reach the claude argv.
func TestAutonomousDriver_run_should_useAutonomousFixModel_When_FeatureKeyIsSuffixed(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name      string
		overrides map[string]string
		wantModel string
	}{
		{"built-in pin", nil, "sonnet"},
		{"user override", map[string]string{"autonomous_fix": "opus"}, "opus"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			cfg := &config.Config{BackgroundModels: config.BackgroundModelsConfig{Features: tc.overrides}}
			runner := headless.NewFakeRunner(`{"type":"result","session_id":"s1","result":"DONE: ok","total_cost_usd":0}`)
			pool := headless.NewPoolWithRunner(headless.PoolConfig{
				DefaultModel: config.HeadlessPoolDefaultModel,
				FeatureModel: func(k headless.FeatureKey) string { return cfg.BackgroundFeatureModel(string(k)) },
			}, runner)

			inst := instance.NewWithData(fields.Data{Title: "test-model", UUID: "abcdefgh-9999"})
			cc, _ := claudectl.NewClaudeController(inst)
			inst.SetControllerForTest(cc)
			keys := make(chan headless.FeatureKey, 1)
			opts := make(chan headless.CallOptions, 1)
			driver := &AutonomousDriver{
				inst:                   inst,
				controller:             cc,
				headlessPool:           keyRecorder{pool: pool, keys: keys, opts: opts},
				goal:                   "fix login",
				maxTurns:               1,
				idleSettlePollInterval: testIdleSettlePollInterval,
				idleSettleWindow:       testIdleSettleWindow,
			}
			doneCh := make(chan AutonomousDriverOutcome, 1)
			driver.RegisterCompletionCallback(func(_ string, o AutonomousDriverOutcome) { doneCh <- o })

			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			go pumpIdleSignals(ctx, cc)
			if err := driver.Start(ctx); err != nil {
				t.Fatalf("Start() failed: %v", err)
			}
			select {
			case <-doneCh:
			case <-ctx.Done():
				t.Fatal("timed out waiting for the driver")
			}
			if !runner.ArgsContainSequence(0, "--model", tc.wantModel) {
				t.Errorf("want --model %s, argv: %v", tc.wantModel, runner.ArgsForCall(0))
			}
			key := <-keys
			if want := headless.FeatureKeyAutonomousFix + ":abcdefgh-9999"; key != want {
				t.Errorf("want per-session key %q, got %q", want, key)
			}
			if (<-opts).FreshSession {
				t.Error("a session with a UUID resumes its own conversation across turns")
			}
			selector := headless.NewSelector(func() headless.BackendSettings {
				return headless.BackendSettings{PerFeature: map[string]string{
					string(headless.FeatureKeyAutonomousFix): headless.BackendConsolette,
				}}
			})
			if got := selector.Requested(key); got != headless.BackendConsolette {
				t.Errorf("want the autonomous_fix backend override, got %q", got)
			}
		})
	}
}
