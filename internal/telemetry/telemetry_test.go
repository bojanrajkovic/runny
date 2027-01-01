package telemetry

import (
	"context"
	"log/slog"
	"testing"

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
