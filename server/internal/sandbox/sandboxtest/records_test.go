package sandboxtest

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/database"
	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/internal/sandbox"
	"github.com/cocofhu/grasp/internal/sandbox/api"
	"github.com/cocofhu/grasp/internal/sandbox/record"
)

// records is the subset of the Sandbox record store exercised by the contract.
type records interface {
	InsertAdmitted(context.Context, *record.Resident) error
	Get(uint) (*record.Resident, error)
	ByName(string) (*record.Resident, error)
	List() ([]record.Resident, error)
	RunNode(runID, nodeID string) (record.Resident, error)
	Delete(uint) error

	UpdatePulling(uint) error
	UpdateCreating(uint) error
	CompleteStart(id uint, name, home string, endpoint api.ResidentEndpoint, modelFingerprint, gitFingerprint string, at time.Time) (bool, error)
	Occupied() (int64, error)
	ReserveRecovery(uint) error
	ReleaseRecovery(uint) error
	BeginRemoval(uint) error
	MarkReleased(uint) error

	SaveArchive(name, content string) error
	ReadArchive(name string) (string, error)
	ReadNodeArchive(runID, nodeID string, resident record.Resident) (string, error)
	RunArchives(runID string) []api.ArchivedLog
}

var (
	_ records = (*sandbox.Records)(nil)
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
				{"run_node_selection", checkRunNodeSelection},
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
	return sandbox.NewRecords(db)
}
