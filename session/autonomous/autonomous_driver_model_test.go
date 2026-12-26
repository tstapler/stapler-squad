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
			driver := &AutonomousDriver{
				inst:                   inst,
				controller:             cc,
				headlessPool:           pool,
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
		})
	}
}
