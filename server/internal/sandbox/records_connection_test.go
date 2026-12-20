package sandbox_test

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/database"
	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/internal/models"
	sandboxapi "github.com/cocofhu/grasp/internal/sandbox/api"
	"github.com/cocofhu/grasp/internal/sandbox/api/record"
	sandboxrecords "github.com/cocofhu/grasp/internal/sandbox/api/storage"
)

func TestRecordsKeepTheSuppliedConnectionAndStatementContext(t *testing.T) {
	db, err := databasetest.OpenSQLiteTest(filepath.Join(t.TempDir(), "records.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close(db) })

	rollback := errors.New("force sandbox rollback")
	row := record.Resident{Name: "transaction-resident", Status: models.SandboxStatusRunning}
	err = db.Transaction(func(tx *gorm.DB) error {
		records := sandboxrecords.NewRecords(tx)
		if err := records.InsertAdmitted(context.Background(), &row); err != nil {
			return err
		}
		got, err := records.Get(row.ID)
		if err != nil || got.Name != row.Name {
			t.Fatalf("sandbox record was unavailable in its own transaction: %+v, %v", got, err)
		}
		return rollback
	})
	if !errors.Is(err, rollback) {
		t.Fatalf("transaction returned %v", err)
	}
	if _, err := sandboxrecords.NewRecords(db).Get(row.ID); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("rolled-back sandbox lookup returned %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := sandboxrecords.NewRecords(db.WithContext(ctx)).Get(row.ID); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled statement context returned %v", err)
	}
}

func TestLateObservationCannotReplaceCurrentResident(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	rows := sandboxrecords.NewRecords(db)
	row := record.Resident{ProjectID: new("project"), ProjectOwner: "alice", Name: "first", Status: models.SandboxStatusRunning, Token: "fixture"}
	if err := rows.InsertAdmitted(t.Context(), &row); err != nil {
		t.Fatal(err)
	}
	endpoint := sandboxapi.ResidentEndpoint{Host: "current", ACPPort: 4321, CodeServerPort: 2222}
	if changed, err := rows.ReconnectResident(row.ID, row.Name, "second", endpoint); err != nil || !changed {
		t.Fatalf("initial observation %t %v", changed, err)
	}
	if changed, err := rows.ReconnectResident(row.ID, row.Name, "stale", sandboxapi.ResidentEndpoint{}); err != nil || changed {
		t.Fatalf("stale endpoint %t %v", changed, err)
	}
	if changed, err := rows.FailReconnect(row.ID, row.Name, "late error"); err != nil || changed {
		t.Fatalf("stale error %t %v", changed, err)
	}
	if rows.RecordPaused(row.ID, row.Name) {
		t.Fatal("late pause overwrote the current guest")
	}
	current, err := rows.Get(row.ID)
	if err != nil || current.Name != "second" || current.Host != endpoint.Host || current.ACPPort != endpoint.ACPPort || current.CodeServerPort != endpoint.CodeServerPort || current.Status != models.SandboxStatusRunning || current.Error != "" {
		t.Fatalf("current guest changed after late observation: %v", err)
	}
	if rows.DataPlanePassword("first") != "" || rows.DataPlanePassword("  ") != "" || rows.DataPlanePassword(" second ") != "fixture" {
		t.Fatal("data-plane lookup did not follow the current allocation")
	}
	if changed, err := rows.FailReconnect(row.ID, current.Name, "confirmed"); err != nil || !changed {
		t.Fatalf("current failure %t %v", changed, err)
	}
	failed, err := rows.Get(row.ID)
	if err != nil || failed.Status != models.SandboxStatusError || failed.Error != "confirmed" {
		t.Fatalf("current failure missing: %v", err)
	}
}

func TestReconciliationCannotPublishDuringRemoval(t *testing.T) {
	rows := sandboxrecords.NewRecords(databasetest.TemporarySQLite(t))
	row := record.Resident{ProjectID: new("project"), ProjectOwner: "alice", Name: "removing", Status: models.SandboxStatusRunning}
	if err := rows.InsertAdmitted(t.Context(), &row); err != nil {
		t.Fatal(err)
	}
	if found, err := rows.MarkCleanupPending(row.ID); err != nil || !found {
		t.Fatalf("mark for removal %t %v", found, err)
	}
	if changed, err := rows.ReconnectResident(row.ID, row.Name, "late", sandboxapi.ResidentEndpoint{}); err != nil || changed {
		t.Fatalf("reconnected removing guest %t %v", changed, err)
	}
	if changed, err := rows.FailReconnect(row.ID, row.Name, "late"); err != nil || changed {
		t.Fatalf("failed removing guest %t %v", changed, err)
	}
	if rows.RecordPaused(row.ID, row.Name) {
		t.Fatal("paused removing guest")
	}
}
