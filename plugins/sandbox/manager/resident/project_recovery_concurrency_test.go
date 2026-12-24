package resident

import (
	"context"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	conversationops "github.com/cocofhu/grasp/plugins/agent-loop/execution"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
)

type slowStartReconciler struct {
	startupReconciler
	started chan struct{}
}

func (r slowStartReconciler) RetryStarts(ctx context.Context) bool {
	close(r.started)
	<-ctx.Done()
	return false
}

func TestUnrelatedQueuesDuringSlowRecovery(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		var scans atomic.Int32
		started := make(chan struct{})
		s := &Service{startup: slowStartReconciler{started: started}}
		go s.RunProjectRecovery(ctx, func() { scans.Add(1) })
		<-started
		time.Sleep(95 * time.Second)
		if scans.Load() != 4 {
			t.Fatalf("got %d queue scans, want startup and three retries", scans.Load())
		}
	})
}

func TestQueueRestoreDuringBlockedHandshake(t *testing.T) {
	f := newStopFixture(t)
	f.stop(t)
	row := f.recovery(t)
	f.sbx.conversationBusy = func(id uint) bool { return id == row.ID }
	handshake := make(chan struct{}, 1)
	f.sbx.conversationBridgeReady = func(ctx context.Context, _ *gateway.Sandbox) error {
		select {
		case handshake <- struct{}{}:
		default:
		}
		<-ctx.Done()
		return ctx.Err()
	}
	restore := make(chan struct{}, 1)
	process := conversationops.NewRecoveryProcess(f.sbx, func() {
		select {
		case restore <- struct{}{}:
		default:
		}
	})
	process.Start(t.Context())
	defer func() {
		drain, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		if err := process.Close(drain); err != nil {
			t.Error(err)
		}
	}()
	select {
	case <-handshake:
	case <-time.After(5 * time.Second):
		t.Fatal("test did not reach readiness check")
	}
	select {
	case <-restore:
		return
	case <-time.After(3 * time.Second):
		t.Error("startup did not scan other queues while waiting for one bridge")
	}
}
