package proccontract

import (
	"os"
	"testing"

	"go.opentelemetry.io/otel"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"

	"github.com/tstapler/stapler-squad/session/internal/sessiontest"
)

// metricReader backs the one MeterProvider of this test binary; the gauge registered at package
// init forwards to it through OTel's delegating global meter.
var metricReader = sdkmetric.NewManualReader()

func init() {
	otel.SetMeterProvider(sdkmetric.NewMeterProvider(sdkmetric.WithReader(metricReader)))
}

// TestMain clears ambient state env so nothing here reads the host's own session state.
func TestMain(m *testing.M) {
	os.Exit(sessiontest.Main(m))
}
