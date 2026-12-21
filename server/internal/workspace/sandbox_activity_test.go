package workspace

import (
	"path/filepath"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/config"
	"github.com/cocofhu/grasp/internal/database"
	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/internal/models"
)

func TestSandboxActivityAcrossConnections(t *testing.T) {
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
			open := func() *gorm.DB {
				t.Helper()
				db, err := databasetest.OpenWithFiles(cfg, filepath.Join(root, "payloads"))
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = database.Close(db) })
				return db
			}
			checkSandboxActivity(t, open(), open())
		})
	}
}

func checkSandboxActivity(t *testing.T, db, peer *gorm.DB) {
	t.Helper()
	first, second := NewSandboxCapacityLock(db), NewSandboxCapacityLock(peer)
	ctx := t.Context()
	track := func(l *SandboxCapacityLock) func() {
		t.Helper()
		release, err := l.Track(ctx, "launch")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(release)
		return release
	}
	check := func(want bool) {
		t.Helper()
		if active, err := second.Active(ctx, "launch"); err != nil || active != want {
			t.Fatalf("active=%v, want %v, err=%v", active, want, err)
		}
	}
	release := track(first)
	check(true)
	other := track(second)
	release()
	check(true)
	other()
	check(false)
	track(first)
	if err := db.Model(&models.Setting{}).Where(map[string]any{"value": "launch"}).
		Update("updated_at", time.Now().Add(-2*activityTTL)).Error; err != nil {
		t.Fatal(err)
	}
	check(false)
}
