package resident

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
	sandboxrecord "github.com/cocofhu/grasp/plugins/sandbox/records/api/record"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
	sandboxschema "github.com/cocofhu/grasp/plugins/sandbox/records/schema"
	"github.com/cocofhu/grasp/plugins/storage/objectstore"
)

func TestSandboxArchivePruningCommitsDeletionIntentBeforeCleanup(t *testing.T) {
	db := newTestDB(t)
	created := time.Date(2026, 10, 28, 1, 0, 0, 0, time.UTC)
	row := sandboxschema.Sandbox{
		Name: sandboxtest.LocalID("retained-workspace"), Status: sandboxstate.SandboxStatusStopped,
		RecoveryPoints: []sandboxrecord.RecoveryPoint{
			{Store: objectstore.KindLocal, Key: "keep", CreatedAt: created.Add(time.Minute)},
			{Store: objectstore.KindLocal, Key: "failed", CreatedAt: created},
			{Store: objectstore.KindLocal, Key: "already-pending", CreatedAt: created, Deleting: true},
		},
	}
	if err := db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	deleteErr := errors.New("archive still being deleted")
	var calls []string
	store := recoveryPruneObserver{delete: func(_ context.Context, key string) error {
		calls = append(calls, key)
		var latest sandboxschema.Sandbox
		if err := db.First(&latest, row.ID).Error; err != nil {
			t.Fatal(err)
		}
		if len(latest.RecoveryPoints) != 3 || latest.RecoveryPoints[0].Deleting || !latest.RecoveryPoints[1].Deleting || !latest.RecoveryPoints[2].Deleting {
			t.Fatalf("archive deletion intent was not committed before removing %q: %+v", key, latest.RecoveryPoints)
		}
		if key == "failed" {
			return deleteErr
		}
		return nil
	}}
	resident := NewSandboxService(sandboxtest.ResidentStores(db), nil, nil, nil, SandboxOptions{}, nil)
	resident.SetBackupStore(store)
	if err := resident.pruneRecoveryPoints(context.Background(), residentRecord(&row), 1); !errors.Is(err, deleteErr) {
		t.Fatalf("prune returned %v", err)
	}
	if !slices.Equal(calls, []string{"failed", "already-pending"}) {
		t.Fatalf("physical cleanup order was %v", calls)
	}
	var latest sandboxschema.Sandbox
	if err := db.First(&latest, row.ID).Error; err != nil {
		t.Fatal(err)
	}
	want := []sandboxrecord.RecoveryPoint{
		{Store: objectstore.KindLocal, Key: "keep", CreatedAt: created.Add(time.Minute)},
		{Store: objectstore.KindLocal, Key: "failed", CreatedAt: created, Deleting: true},
	}
	if !slices.Equal(latest.RecoveryPoints, want) || !slices.Equal(row.RecoveryPoints, want) {
		t.Fatalf("retained archive state was %+v, persisted %+v", row.RecoveryPoints, latest.RecoveryPoints)
	}
}

type recoveryPruneObserver struct {
	objectstore.Store
	delete func(context.Context, string) error
}

func (r recoveryPruneObserver) Kind() string { return objectstore.KindLocal }

func (r recoveryPruneObserver) Delete(ctx context.Context, key string) error {
	return r.delete(ctx, key)
}
