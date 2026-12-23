package resident

import (
	"context"
	"errors"
	"testing"

	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	"github.com/cocofhu/grasp/plugins/storage/objectstore"
)

type deleteFailStore struct {
	objectstore.Store
	fail bool
}

func (s *deleteFailStore) Delete(ctx context.Context, key string) error {
	if s.fail {
		return errors.New("storage offline")
	}
	return s.Store.Delete(ctx, key)
}

func TestCancellationRetriesPhysicalBackupDeletion(t *testing.T) {
	f := newStopFixture(t)
	f.stop(t)
	row := f.recovery(t)
	key := row.RecoveryPoints[0].Key
	store := &deleteFailStore{Store: f.store, fail: true}
	f.sbx.SetBackupStore(store)
	if err := f.sbx.CancelSandbox(t.Context(), f.row(t).SandboxID); err == nil {
		t.Fatal(err)
	}
	pending, err := f.sbx.Get(row.ID)
	if err != nil || !pending.CleanupPending || pending.Status != "stopped" || len(pending.RecoveryPoints) != 1 || !pending.RecoveryPoints[0].Deleting {
		t.Fatalf("cleanup intent lost: %+v %v", pending, err)
	}
	if capacity, err := f.sbx.Capacity(); err != nil || capacity.Used != 0 {
		t.Fatalf("released workload occupied capacity: %+v %v", capacity, err)
	}
	if pending.Error == "" {
		t.Fatal("cancel falsely claimed all storage released")
	}
	store.fail = false
	f.sbx.RetryRecoveryCleanup(context.Background())
	if _, err := f.sbx.Get(row.ID); err == nil {
		t.Fatal("successful cleanup kept row")
	}
	if rc, err := f.store.Open(context.Background(), key); err == nil {
		_ = rc.Close()
		t.Fatal("retry left object")
	}
}

func TestRetentionDeleteFailureKeepsRetryKeys(t *testing.T) {
	f := newStopFixture(t)
	f.stop(t)
	first := f.recovery(t).RecoveryPoints[0]
	f.resume(t)
	f.waitStatus(t, sessionstate.Running)
	store := &deleteFailStore{Store: f.store, fail: true}
	f.sbx.SetBackupStore(store)
	if err := f.sbx.Stop(t.Context(), f.row(t).SandboxID); err == nil {
		t.Fatal("expected failed prune")
	}
	row := f.recovery(t)
	if len(row.RecoveryPoints) != 2 || !row.RecoveryPoints[1].Deleting {
		t.Fatalf("prune lost failed key: %+v", row.RecoveryPoints)
	}
	store.fail = false
	f.sbx.RetryRecoveryCleanup(context.Background())
	row = f.recovery(t)
	if len(row.RecoveryPoints) != 1 || row.RecoveryPoints[0].Key == first.Key {
		t.Fatal("prune retry did not finish")
	}
}
