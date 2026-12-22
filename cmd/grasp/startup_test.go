package main

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/config"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
)

func TestShutdownInterruptsRunnerDiscovery(t *testing.T) {
	var cfg config.Config
	cfg.Sandbox.CreateTimeoutSeconds = 300
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- waitSandboxGatewayReady(ctx, &cfg, &gateway.GatewayClient{}) }()
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("startup returned %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("runner wait ignored shutdown")
	}
}
