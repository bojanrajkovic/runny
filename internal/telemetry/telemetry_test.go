package telemetry

import (
	"context"
	"log/slog"
	"testing"
	"time"

	"github.com/bojanrajkovic/runny/internal/home"
)

func TestSetupOffByDefault(t *testing.T) {
	shutdown, err := Setup(context.Background(), home.OTLPConfig{}, "dev", "instance", "test-backend", slog.Default())
	if err != nil {
		t.Fatalf("Setup: %v", err)
	}
	if err := shutdown(context.Background()); err != nil {
		t.Fatalf("noop shutdown: %v", err)
	}
}

// Setup must build the resource, the exporters, and the providers when the
// config has an endpoint. This is the only test that runs that path.
func TestSetupWithEndpoint(t *testing.T) {
	cfg := home.OTLPConfig{Endpoint: "http://127.0.0.1:1", MetricsInterval: home.Duration(time.Second)}
	shutdown, err := Setup(t.Context(), cfg, "dev", "instance", "test-backend", slog.Default())
	if err != nil {
		t.Fatalf("Setup: %v", err)
	}

	// Nothing listens on the endpoint, so shutdown's last export fails. The
	// test checks only Setup's result, and the short deadline keeps it fast.
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	_ = shutdown(ctx)
}
