package sandbox_test

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/config"
	"github.com/cocofhu/grasp/internal/database"
	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/sandbox"
)

func TestRecoveryPointsRejectStaleWrites(t *testing.T) {
	for _, driver := range []config.DatabaseDriver{config.DatabaseDriverSQLite, config.DatabaseDriverMySQL, config.DatabaseDriverPostgres} {
		t.Run(string(driver), func(t *testing.T) {
			root := t.TempDir()
			cfg := config.DatabaseConfig{Driver: driver}
			switch driver {
			case config.DatabaseDriverMySQL:
				cfg.DSN = databasetest.MySQLDSN(t)
			case config.DatabaseDriverPostgres:
				cfg.DSN = databasetest.PostgresDSN(t)
			default:
				cfg.Path = filepath.Join(root, "test.db")
			}
			db, err := databasetest.OpenWithFiles(cfg, filepath.Join(root, "payloads"))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = database.Close(db) })
			records := sandbox.NewRecords(db)
			row := models.Sandbox{Name: "retained", Purpose: models.SandboxPurposeSolo, Status: models.SandboxStatusStopped}
			if err := records.Insert(&row); err != nil {
				t.Fatal(err)
			}
			write := func(old, next []models.SandboxRecoveryPoint, want bool) {
				t.Helper()
				ok, err := records.SaveRecoveryPoints(t.Context(), row.ID, old, next)
				if err != nil || ok != want {
					t.Fatalf("write %v -> %v matched=%v, want %v, err=%v", old, next, ok, want, err)
				}
			}
			// A prune that observed an unfinished upload cannot remove the
			// same key after the save commits the verified recovery point.
			pending := []models.SandboxRecoveryPoint{{Key: "file", CreatedAt: time.Now(), Deleting: true}}
			verified := []models.SandboxRecoveryPoint{pending[0]}
			verified[0].Deleting = false
			write(nil, pending, true)
			write(pending, verified, true)
			write(pending, nil, false)
			write(nil, pending, false)
			write(verified, nil, true)
		})
	}
}
