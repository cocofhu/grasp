package sandbox_test

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/databasetest"
	sandboxapi "github.com/cocofhu/grasp/plugins/sandbox/records/api"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/record"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
	sandboxrecords "github.com/cocofhu/grasp/plugins/sandbox/records/api/storage"
	"github.com/cocofhu/grasp/plugins/storage/database"
)

func TestRecordsKeepTheSuppliedConnectionAndStatementContext(t *testing.T) {
	db, err := databasetest.OpenSQLiteTest(filepath.Join(t.TempDir(), "records.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close(db) })

	rollback := errors.New("force sandbox rollback")
	row := record.Resident{Name: "transaction-resident", ProjectOwner: "alice", ProjectID: "transaction-resident", Status: sandboxstate.SandboxStatusRunning}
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
	row := record.Resident{ProjectID: "project", ProjectOwner: "alice", Name: "first", Status: sandboxstate.SandboxStatusRunning, Token: "fixture"}
	if err := rows.InsertAdmitted(t.Context(), &row); err != nil {
		t.Fatal(err)
	}
	services := sandboxapi.ResidentServices{ACP: true, IDE: true}
	if changed, err := rows.ReconnectResident(&row, "second", services); err != nil || !changed {
		t.Fatalf("initial observation %t %v", changed, err)
	}
	if changed, err := rows.ReconnectResident(&row, "stale", sandboxapi.ResidentServices{}); err != nil || changed {
		t.Fatalf("stale services %t %v", changed, err)
	}
	if changed, err := rows.FailReconnect(&row, "late error"); err != nil || changed {
		t.Fatalf("stale error %t %v", changed, err)
	}
	if rows.RecordPaused(&row) {
		t.Fatal("late pause overwrote the current guest")
	}
	current, err := rows.Get(row.ID)
	if err != nil || current.Name != "second" || current.SupportsACP != services.ACP || current.SupportsIDE != services.IDE || current.Status != sandboxstate.SandboxStatusRunning || current.Error != "" {
		t.Fatalf("current guest changed after late observation: %v", err)
	}
	if rows.DataPlanePassword("first") != "" || rows.DataPlanePassword("  ") != "" || rows.DataPlanePassword(" second ") != "fixture" {
		t.Fatal("data-plane lookup did not follow the current allocation")
	}
	if changed, err := rows.ReconnectResident(current, current.Name, sandboxapi.ResidentServices{ACP: true}); err != nil || !changed {
		t.Fatalf("service update %t %v", changed, err)
	}
	if refreshed, err := rows.Get(row.ID); err != nil || !refreshed.SupportsACP || refreshed.SupportsIDE {
		t.Fatalf("reconnect did not clear the retired IDE service: %v", err)
	}
	// The gateway name survives a stop/resume. Even a result for that
	// same name must belong to the observed revision.
	if rows.RecordPaused(current) {
		t.Fatal("stale pause with the same guest name")
	}
	if changed, err := rows.FailReconnect(current, "late"); err != nil || changed {
		t.Fatalf("stale failure: %v %v", changed, err)
	}
	if changed, err := rows.ReconnectResident(current, current.Name, services); err != nil || changed {
		t.Fatalf("stale connection: %v %v", changed, err)
	}
	current, err = rows.Get(row.ID)
	if err != nil {
		t.Fatal(err)
	}
	if changed, err := rows.FailReconnect(current, "confirmed"); err != nil || !changed {
		t.Fatalf("current failure %t %v", changed, err)
	}
	failed, err := rows.Get(row.ID)
	if err != nil || failed.Status != sandboxstate.SandboxStatusError || failed.Error != "confirmed" {
		t.Fatalf("current failure missing: %v", err)
	}
}

func TestReconciliationCannotPublishDuringRemoval(t *testing.T) {
	rows := sandboxrecords.NewRecords(databasetest.TemporarySQLite(t))
	row := record.Resident{ProjectID: "project", ProjectOwner: "alice", Name: "removing", Status: sandboxstate.SandboxStatusRunning}
	if err := rows.InsertAdmitted(t.Context(), &row); err != nil {
		t.Fatal(err)
	}
	if found, err := rows.MarkCleanupPending(row.ID); err != nil || !found {
		t.Fatalf("mark for removal %t %v", found, err)
	}
	if changed, err := rows.ReconnectResident(&row, "late", sandboxapi.ResidentServices{}); err != nil || changed {
		t.Fatalf("reconnected removing guest %t %v", changed, err)
	}
	if changed, err := rows.FailReconnect(&row, "late"); err != nil || changed {
		t.Fatalf("failed removing guest %t %v", changed, err)
	}
	if rows.RecordPaused(&row) {
		t.Fatal("paused removing guest")
	}
}

func TestProjectRetryRequiresReleasedReservationRegardlessOfServices(t *testing.T) {
	rows := sandboxrecords.NewRecords(databasetest.TemporarySQLite(t))
	for _, tc := range []struct {
		name                     string
		state                    sandboxstate.SandboxStartState
		pending, services, retry bool
	}{
		{name: "recoverable", state: sandboxstate.SandboxStartNormal},
		{name: "checking", state: sandboxstate.SandboxStartChecking},
		{name: "cleanup", state: sandboxstate.SandboxStartReleased, pending: true},
		{name: "released", state: sandboxstate.SandboxStartReleased, services: true, retry: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			row := record.Resident{Name: tc.name, ProjectID: tc.name, ProjectOwner: "alice",
				Status: sandboxstate.SandboxStatusError, StartState: tc.state, CleanupPending: tc.pending,
				SupportsACP: tc.services, SupportsIDE: tc.services}
			if err := rows.InsertAdmitted(t.Context(), &row); err != nil {
				t.Fatal(err)
			}
			replacement := record.Resident{ID: row.ID, Name: tc.name + "-next", StartState: sandboxstate.SandboxStartAllocating}
			err := rows.RetryProjectStart(t.Context(), row.Name, &replacement)
			if (err == nil) != tc.retry {
				t.Fatalf("retry=%t, err=%v", tc.retry, err)
			}
			got, err := rows.Get(row.ID)
			if err != nil {
				t.Fatal(err)
			}
			if tc.retry {
				if got.Name != replacement.Name || got.Status != sandboxstate.SandboxStatusCreating || got.SupportsACP || got.SupportsIDE {
					t.Fatal("replacement inherited old services or did not start")
				}
			} else if got.Name != row.Name || got.Status != row.Status || got.StartState != tc.state {
				t.Fatal("protected project was replaced")
			}
		})
	}
}
