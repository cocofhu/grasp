package sandboxtest

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/record"
	sandboxrecords "github.com/cocofhu/grasp/plugins/sandbox/records/api/storage"
	"github.com/cocofhu/grasp/plugins/storage/database"
)

// records is the subset of the Sandbox record store exercised by the contract.
type records interface {
	InsertAdmitted(context.Context, *record.Resident) error
	Get(uint) (*record.Resident, error)
	ByName(string) (*record.Resident, error)
	ListOwned(context.Context, string) ([]record.Resident, error)
	Delete(uint) error

	UpdatePulling(uint) error
	UpdateCreating(uint) error
	CompleteStart(id uint, reservation, name string, services api.ResidentServices, gitFingerprint string, at time.Time) (bool, error)
	Occupied() (int64, error)
	ReserveRecovery(uint) error
	ReleaseRecovery(uint) error
	BeginRemoval(uint) error
	MarkReleased(uint) error

	SaveArchive(name, content string) error
	ReadArchive(name string) (string, error)
}

var (
	_ records = (sandboxrecords.Records)(nil)
	_ records = (*memoryRecords)(nil)
)

func TestSandboxRecordsContract(t *testing.T) {
	for _, backend := range []struct {
		name string
		open func(*testing.T) records
	}{
		{"sqlite", openSQLiteRecords},
		{"memory", func(*testing.T) records { return newMemoryRecords() }},
	} {
		t.Run(backend.name, func(t *testing.T) {
			for _, test := range []struct {
				name string
				run  func(*testing.T, records)
			}{
				{"resident_crud", checkResidentCRUD},
				{"start_and_status_predicates", checkStart},
				{"capacity_and_removal", checkCapacityAndRemoval},
				{"archive_scope_and_retention", checkArchives},
			} {
				t.Run(test.name, func(t *testing.T) { test.run(t, backend.open(t)) })
			}
		})
	}
}

func openSQLiteRecords(t *testing.T) records {
	t.Helper()
	db, err := databasetest.OpenSQLiteTest(filepath.Join(t.TempDir(), "sandbox.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := database.Close(db); err != nil {
			t.Error(err)
		}
	})
	return sandboxrecords.NewRecords(db)
}
