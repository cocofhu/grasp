package resident

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/sandboxbackup"
	"github.com/cocofhu/grasp/internal/sandboxgw/sandboxtest"
)

func TestSandboxArchivePruningCommitsDeletionIntentBeforeCleanup(t *testing.T) {
	db := newTestDB(t)
	created := time.Date(2026, 10, 28, 1, 0, 0, 0, time.UTC)
	row := models.Sandbox{
		Name: sandboxtest.LocalID("retained-workspace"), Status: models.SandboxStatusStopped,
		RecoveryPoints: []models.SandboxRecoveryPoint{
			{Store: sandboxbackup.KindLocal, Key: "keep", CreatedAt: created.Add(time.Minute)},
			{Store: sandboxbackup.KindLocal, Key: "failed", CreatedAt: created},
			{Store: sandboxbackup.KindLocal, Key: "already-pending", CreatedAt: created, Deleting: true},
		},
	}
	if err := db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	deleteErr := errors.New("archive still being deleted")
	var calls []string
	store := recoveryPruneObserver{delete: func(_ context.Context, key string) error {
		calls = append(calls, key)
		var latest models.Sandbox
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
	resident := NewSandboxService(db, nil, nil, nil, SandboxOptions{}, nil)
	resident.SetBackupStore(store)
	if err := resident.pruneRecoveryPoints(context.Background(), residentRecord(&row), 1); !errors.Is(err, deleteErr) {
		t.Fatalf("prune returned %v", err)
	}
	if !slices.Equal(calls, []string{"failed", "already-pending"}) {
		t.Fatalf("physical cleanup order was %v", calls)
	}
	var latest models.Sandbox
	if err := db.First(&latest, row.ID).Error; err != nil {
		t.Fatal(err)
	}
	want := []models.SandboxRecoveryPoint{
		{Store: sandboxbackup.KindLocal, Key: "keep", CreatedAt: created.Add(time.Minute)},
		{Store: sandboxbackup.KindLocal, Key: "failed", CreatedAt: created, Deleting: true},
	}
	if !slices.Equal(latest.RecoveryPoints, want) || !slices.Equal(row.RecoveryPoints, want) {
		t.Fatalf("retained archive state was %+v, persisted %+v", row.RecoveryPoints, latest.RecoveryPoints)
	}
}

type recoveryPruneObserver struct {
	sandboxbackup.Store
	delete func(context.Context, string) error
}

func (r recoveryPruneObserver) Kind() string { return sandboxbackup.KindLocal }

func (r recoveryPruneObserver) Delete(ctx context.Context, key string) error {
	return r.delete(ctx, key)
}
