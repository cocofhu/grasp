package databasetest

import (
	"testing"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/cocofhu/grasp/plugins/storage/database"
	config "github.com/cocofhu/grasp/plugins/storage/settings"
)

// Postgres reserves an isolated schema. Reuse the config across restarts
// or controllers that must see the same installation.
func Postgres(t testing.TB) config.DatabaseConfig {
	t.Helper()
	return config.DatabaseConfig{Driver: config.DatabaseDriverPostgres, DSN: postgresDSN(t)}
}

// Temporary opens a fresh installation with a private payload store.
func Temporary(t testing.TB) *gorm.DB {
	t.Helper()
	return TemporaryWithFiles(t, t.TempDir())
}

// TemporaryWithFiles uses the supplied directory for tests that inspect or
// move payloads to simulate file loss.
func TemporaryWithFiles(t testing.TB, root string) *gorm.DB {
	t.Helper()
	db, err := migratedSchema.Open(Postgres(t))
	db, err = attach(db, err, root)
	if err != nil {
		t.Fatalf("open test database: %v", err)
	}
	t.Cleanup(func() {
		if err := database.Close(db); err != nil {
			t.Error(err)
		}
	})
	return db
}

// Connect opens a test schema without migrating any models.
// Use this for tests that migrate a subset of tables or supply a custom store.
func Connect(t testing.TB, dsn string) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := database.Close(db); err != nil {
			t.Error(err)
		}
	})
	return db
}
