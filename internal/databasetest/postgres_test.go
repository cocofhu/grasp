package databasetest_test

import (
	"testing"

	"github.com/cocofhu/grasp/internal/databasetest"
)

// A second connection can reopen a fixture, while another test with the
// same table names sees its own schema and can clean up independently.
func TestPostgresSchemaLifetime(t *testing.T) {
	outer := databasetest.Connect(t, databasetest.PostgresDSN(t))
	var schema string
	t.Run("owner", func(t *testing.T) {
		cfg := databasetest.Postgres(t)
		db := databasetest.Connect(t, cfg.DSN)
		if err := db.Raw("SELECT current_schema()").Scan(&schema).Error; err != nil || schema == "" {
			t.Fatalf("test schema %q: %v", schema, err)
		}
		if err := db.Exec("CREATE TABLE fixture_probe AS SELECT 42 AS value").Error; err != nil {
			t.Fatal(err)
		}
		peer := databasetest.Connect(t, cfg.DSN)
		var value int
		if err := peer.Raw("SELECT value FROM fixture_probe").Scan(&value).Error; err != nil || value != 42 {
			t.Fatalf("peer read %d: %v", value, err)
		}
		if outer.Migrator().HasTable("fixture_probe") {
			t.Fatal("another test can see this fixture's table")
		}
	})
	var removed bool
	if err := outer.Raw("SELECT to_regnamespace(?) IS NULL", schema).Scan(&removed).Error; err != nil || !removed {
		t.Fatalf("test schema %q survived cleanup: %v", schema, err)
	}
}
