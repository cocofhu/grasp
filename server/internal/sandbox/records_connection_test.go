package sandbox_test

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/cocofhu/grasp/internal/database"
	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/sandbox/api/record"

	sandboxrecords "github.com/cocofhu/grasp/internal/sandbox/api/storage"
	"gorm.io/gorm"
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
