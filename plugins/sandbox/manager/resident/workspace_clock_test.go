package resident

import (
	"errors"
	"path/filepath"
	"testing"
	"testing/synctest"
	"time"

	"github.com/cocofhu/grasp/internal/databasetest"
	sandboxapi "github.com/cocofhu/grasp/plugins/sandbox/records/api"
	sandboxrecord "github.com/cocofhu/grasp/plugins/sandbox/records/api/record"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
	sandboxrecords "github.com/cocofhu/grasp/plugins/sandbox/records/api/storage"
	"github.com/cocofhu/grasp/plugins/storage/database"
	storageconfig "github.com/cocofhu/grasp/plugins/storage/settings"
)

func TestWorkspaceLeaseUsesDatabaseClock(t *testing.T) {
	cfg := storageconfig.DatabaseConfig{Driver: storageconfig.DatabaseDriverSQLite, Path: filepath.Join(t.TempDir(), "test.db")}
	root := t.TempDir()
	open := func(t *testing.T) sandboxrecords.Records {
		db, err := databasetest.OpenWithFiles(cfg, root)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = database.Close(db) })
		return sandboxrecords.NewRecords(db)
	}
	a, b := open(t), open(t)
	row := &sandboxrecord.Resident{Name: "shared", ProjectOwner: "alice", ProjectID: "shared", Status: sandboxstate.SandboxStatusRunning}
	if err := a.InsertAdmitted(t.Context(), row); err != nil {
		t.Fatal(err)
	}
	realStart := time.Now()
	synctest.Test(t, func(t *testing.T) {
		if err := a.AcquireWorkspace(t.Context(), row.ID, "reader", false, workspaceLease); err != nil {
			t.Fatal(err)
		}
		if err := a.AcquireWorkspace(t.Context(), row.ID, "writer", true, workspaceLease); !errors.Is(err, sandboxapi.ErrWorkspaceBusy) {
			t.Fatalf("expected busy with same clock: %v", err)
		}
	})
	synctest.Test(t, func(t *testing.T) {
		time.Sleep(workspaceLease + time.Second)
		if err := b.CheckWorkspace(t.Context(), row.ID, "reader"); err != nil {
			t.Fatal(err)
		}
		if err := b.RenewWorkspace(t.Context(), row.ID, "reader", workspaceLease); err != nil {
			t.Fatal(err)
		}
		if err := b.AcquireWorkspace(t.Context(), row.ID, "writer", true, workspaceLease); !errors.Is(err, sandboxapi.ErrWorkspaceBusy) {
			t.Errorf("peer clock +91s admitted writer, got %v", err)
		}
	})
	if elapsed := time.Since(realStart); elapsed >= workspaceLease {
		t.Fatal("expired in real time")
	}
}
