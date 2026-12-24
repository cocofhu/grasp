package e2b

import (
	"context"
	"testing"
	"time"

	"sandbox-gateway/internal/driver"
)

func TestDriverStatusOfAllocatedGuestDoesNotWaitForServices(t *testing.T) {
	f := newLifecycleProvider(t)
	d := openLifecycleDriver(t, lifecycleOptions(t, f))
	if _, err := d.Create(t.Context(), lifecycleSpec("busy-guest")); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	f.ready = false
	f.mu.Unlock()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	started := time.Now()
	status, err := d.Status(ctx, "busy-guest")
	if err != nil || status != driver.StatusRunning {
		t.Fatalf("status = %q, %v", status, err)
	}
	h, err := d.Get(ctx, "busy-guest")
	if err != nil || h.Status != driver.StatusRunning {
		t.Fatalf("provider status withheld while the IDE is down: %+v %v", h, err)
	}
	if elapsed := time.Since(started); elapsed > 2*time.Second {
		t.Fatalf("status read waited %s for guest services", elapsed)
	}
}
