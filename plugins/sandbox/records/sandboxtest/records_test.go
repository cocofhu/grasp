package sandboxtest

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/record"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
	sandboxrecords "github.com/cocofhu/grasp/plugins/sandbox/records/api/storage"
	"github.com/cocofhu/grasp/plugins/storage/database"
)

type reservation interface {
	ReservationStatus(context.Context, uint, string) (sandboxstate.SandboxStatus, error)
	ReserveRecoveryInTransaction(context.Context, uint) error
}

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
	transaction(context.Context, func(context.Context, reservation) error) error
	ReleaseOwnedRecovery(uint, string) error
	BeginRemoval(uint) error
	MarkReleased(uint) error

	SaveArchive(name, content string) error
	ReadArchive(name string) (string, error)
}

type sqliteRecords struct {
	sandboxrecords.Records
	db *gorm.DB
}

func (s sqliteRecords) transaction(ctx context.Context, apply func(context.Context, reservation) error) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		return apply(database.WithTx(ctx, tx), s.Records)
	})
}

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
	return sqliteRecords{sandboxrecords.NewRecords(db), db}
}
