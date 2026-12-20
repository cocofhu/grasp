package resident

import (
	"fmt"
	"path/filepath"
	"sync"
	"testing"

	"github.com/cocofhu/grasp/internal/database"
	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/internal/models"
	sandboxrecord "github.com/cocofhu/grasp/internal/sandbox/record"
	"github.com/cocofhu/grasp/internal/tokenledger/ledgertest"
)

func TestWorkflowResidentAdmissionReusesOneReservationAcrossConnections(t *testing.T) {
	path := filepath.Join(t.TempDir(), "workflow-admission.db")
	var services [2]*SandboxService
	for i := range services {
		db, err := databasetest.OpenSQLiteTest(path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = database.Close(db) })
		services[i] = NewSandboxService(db, nil, nil, nil, SandboxOptions{Max: 2}, ledgertest.Writer(db))
	}

	var results [2]workflowAdmissionResult
	var wg sync.WaitGroup
	for i, service := range services {
		wg.Go(func() {
			row := workflowReservation(i)
			prior, err := service.admitSoloOpening(row, true, nil)
			results[i] = workflowAdmissionResult{row: row, prior: prior, err: err}
		})
	}
	wg.Wait()
	id := singleWorkflowReservation(t, results[:])

	services[1].SetMaxSandboxes(1)
	prior, err := services[1].admitSoloOpening(workflowReservation(2), true, nil)
	if err != nil || prior == nil || prior.ID != id {
		t.Fatalf("reattach when all slots are occupied: %+v, %v", prior, err)
	}
}

type workflowAdmissionResult struct {
	row   *sandboxrecord.Resident
	prior *sandboxrecord.Resident
	err   error
}

func workflowReservation(i int) *sandboxrecord.Resident {
	return &sandboxrecord.Resident{
		Name: fmt.Sprintf("workflow-opening-%d", i), RunID: "run", ThreadID: "session",
		Purpose: models.SandboxPurposeSolo, Status: models.SandboxStatusCreating,
	}
}

func singleWorkflowReservation(t *testing.T, results []workflowAdmissionResult) uint {
	t.Helper()
	var created, reused uint
	for _, result := range results {
		if result.err != nil {
			t.Fatal(result.err)
		}
		if result.prior != nil {
			reused = result.prior.ID
		} else {
			created = result.row.ID
		}
	}
	if created == 0 || reused != created {
		t.Fatalf("created resident %d, reused %d", created, reused)
	}
	return created
}
