// Package drivertest exercises the gateway's common driver lifecycle.
package drivertest

import (
	"context"
	"net"
	"strconv"
	"testing"
	"time"

	"sandbox-gateway/internal/driver"
)

// SessionPort is the representative container port published by the fixture.
const SessionPort = 8765

// Fixture supplies a driver and a valid request for its test backend.
type Fixture struct {
	Driver driver.Driver
	Name   string
	Spec   driver.Spec
}

// RunContractTests exercises the same lifecycle against each existing driver.
func RunContractTests(t *testing.T, newProvider func(*testing.T) Fixture) {
	t.Helper()
	fixture := newProvider(t)
	drv, spec := fixture.Driver, fixture.Spec
	ctx := t.Context()
	if got := drv.Name(); got != fixture.Name {
		t.Fatalf("Name() = %q, want %q", got, fixture.Name)
	}
	requireStatus(t, ctx, drv, spec.ID, driver.StatusNotFound)
	requireInventory(t, ctx, drv, spec.ID, 0)

	created, err := drv.Create(ctx, spec)
	if err != nil {
		t.Fatalf("Create(%q): %v", spec.ID, err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := drv.Destroy(ctx, spec.ID); err != nil {
			t.Errorf("cleanup Destroy(%q): %v", spec.ID, err)
		}
	})
	requireActiveHandle(t, created, spec.ID)

	handle, err := drv.Get(ctx, spec.ID)
	if err != nil {
		t.Fatalf("Get(%q) after create: %v", spec.ID, err)
	}
	requireActiveHandle(t, handle, spec.ID)
	requireInventory(t, ctx, drv, spec.ID, 1)
	requireSessionEndpoint(t, ctx, drv, spec.ID)

	if err := drv.Stop(ctx, spec.ID); err != nil {
		t.Fatalf("Stop(%q): %v", spec.ID, err)
	}
	requireStatus(t, ctx, drv, spec.ID, driver.StatusStopped)
	if err := drv.Start(ctx, spec.ID); err != nil {
		t.Fatalf("Start(%q): %v", spec.ID, err)
	}
	handle, err = drv.Get(ctx, spec.ID)
	if err != nil {
		t.Fatalf("Get(%q) after start: %v", spec.ID, err)
	}
	requireActiveHandle(t, handle, spec.ID)
	requireSessionEndpoint(t, ctx, drv, spec.ID)

	for attempt := 1; attempt <= 2; attempt++ {
		if err := drv.Destroy(ctx, spec.ID); err != nil {
			t.Fatalf("Destroy(%q) attempt %d: %v", spec.ID, attempt, err)
		}
		requireStatus(t, ctx, drv, spec.ID, driver.StatusNotFound)
		requireInventory(t, ctx, drv, spec.ID, 0)
	}
}

func requireStatus(t *testing.T, ctx context.Context, drv driver.Driver, id string, want driver.Status) {
	t.Helper()
	status, err := drv.Status(ctx, id)
	if err != nil || status != want {
		t.Fatalf("Status(%q) = (%q, %v), want (%q, nil)", id, status, err, want)
	}
}

func requireActiveHandle(t *testing.T, handle *driver.Handle, id string) {
	t.Helper()
	if handle == nil || handle.ID != id || handle.Name == "" {
		t.Fatalf("handle = %+v, want ID %q and a provider name", handle, id)
	}
	if handle.Status != driver.StatusPending && handle.Status != driver.StatusRunning {
		t.Fatalf("active handle status = %q, want pending or running", handle.Status)
	}
}

func requireInventory(t *testing.T, ctx context.Context, drv driver.Driver, id string, want int) {
	t.Helper()
	handles, err := drv.List(ctx)
	if err != nil {
		t.Fatalf("List(): %v", err)
	}
	count := 0
	for _, handle := range handles {
		if handle != nil && handle.ID == id {
			count++
		}
	}
	if count != want {
		t.Fatalf("List() has %d handles for %q, want %d", count, id, want)
	}
}

func requireSessionEndpoint(t *testing.T, ctx context.Context, drv driver.Driver, id string) {
	t.Helper()
	endpoints, err := drv.Endpoints(ctx, id)
	if err != nil {
		t.Fatalf("Endpoints(%q): %v", id, err)
	}
	endpoint := endpoints[SessionPort]
	host, port, err := net.SplitHostPort(endpoint)
	if err != nil || host == "" {
		t.Fatalf("session endpoint = %q, want host:port", endpoint)
	}
	if value, err := strconv.ParseUint(port, 10, 16); err != nil || value == 0 {
		t.Fatalf("session endpoint = %q, want a valid mapped port", endpoint)
	}
}
