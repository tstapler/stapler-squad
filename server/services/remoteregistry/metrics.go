package remoteregistry

import (
	"fmt"
	"sync"

	"go.opentelemetry.io/otel/attribute"

	"github.com/tstapler/stapler-squad/session/domain/remotespec"
	"github.com/tstapler/stapler-squad/telemetry"
)

// Metric names for remote transports (observability plan). Labels carry kind, the remote's name and
// step or result enums only: never argv, environment or wrapper output.
const (
	MetricProcessStarts = "cmdtransport.process_starts"
	MetricProbe         = "remote.probe"
	MetricProbeCooldown = "remote.probe_cooldown_refusals"
)

// StartResult is the outcome label of one wrapper start.
type StartResult string

const (
	StartOK    StartResult = "ok"
	StartError StartResult = "error"
)

var (
	processStartsCounter = telemetry.CounterNamed(MetricProcessStarts, "Wrapper processes started for command-bearing remotes")
	probeCounter         = telemetry.CounterNamed(MetricProbe, "Connection probe steps by kind, step and result")
	probeCooldownCounter = telemetry.CounterNamed(MetricProbeCooldown, "Test connection requests refused by the per-remote cooldown")
)

// tally keeps an in-process count next to each OpenTelemetry instrument so tests can read counts
// without an exporter.
var tally = struct {
	mu     sync.Mutex
	counts map[string]int64
}{counts: map[string]int64{}}

func tallyKey(name string, labels ...string) string { return fmt.Sprint(name, labels) }

func bump(name string, labels ...string) {
	tally.mu.Lock()
	tally.counts[tallyKey(name, labels...)]++
	tally.mu.Unlock()
}

// MetricCount reads the in-process tally for name and the label values in the order they are
// recorded: process_starts (kind, remote, result), probe (kind, step, result), probe_cooldown (kind, remote).
func MetricCount(name string, labels ...string) int64 {
	tally.mu.Lock()
	defer tally.mu.Unlock()
	return tally.counts[tallyKey(name, labels...)]
}

// RecordProcessStart counts one attempt to start a remote's wrapper.
func RecordProcessStart(kind remotespec.RemoteKind, remote string, result StartResult) {
	bump(MetricProcessStarts, string(kind), remote, string(result))
	telemetry.AddOne(processStartsCounter(),
		attribute.String("kind", string(kind)), attribute.String("remote", remote), attribute.String("result", string(result)))
}

// RecordProbeStep counts one probe step's outcome.
func RecordProbeStep(kind remotespec.RemoteKind, step remotespec.ProbeStepID, result remotespec.ProbeOutcome) {
	bump(MetricProbe, string(kind), string(step), string(result))
	telemetry.AddOne(probeCounter(),
		attribute.String("kind", string(kind)), attribute.String("step", string(step)), attribute.String("result", string(result)))
}

// RecordProbeCooldownRefusal counts a Test connection refused because the remote was probed moments ago.
func RecordProbeCooldownRefusal(kind remotespec.RemoteKind, remote string) {
	bump(MetricProbeCooldown, string(kind), remote)
	telemetry.AddOne(probeCooldownCounter(), attribute.String("kind", string(kind)), attribute.String("remote", remote))
}
