package conversationops

import (
	"context"
	"testing"
	"time"
)

type recoveryProbe struct {
	started chan struct{}
	stopped chan struct{}
}

func (p recoveryProbe) RunProjectRecovery(ctx context.Context, restore func()) {
	restore()
	close(p.started)
	<-ctx.Done()
	close(p.stopped)
}

func TestRecoveryProcessOwnsRecoveryLifetime(t *testing.T) {
	probe := recoveryProbe{started: make(chan struct{}), stopped: make(chan struct{})}
	restored := false
	process := NewRecoveryProcess(probe, func() { restored = true })
	parent, cancelParent := context.WithCancel(t.Context())
	defer cancelParent()
	process.Start(parent)
	select {
	case <-probe.started:
		if !restored {
			t.Fatal("missing queue callback")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("recovery did not start")
	}
	drain, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := process.Close(drain); err != nil {
		t.Fatal(err)
	}
	select {
	case <-probe.stopped:
	default:
		t.Fatal("close returned before recovery stopped")
	}
}
