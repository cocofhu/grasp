package database_test

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/plugins/storage/database"
	config "github.com/cocofhu/grasp/plugins/storage/settings"
)

var updateSchemaSnapshot = flag.Bool("update", false, "update the database schema snapshots")

func TestSchemaSnapshot(t *testing.T) {
	for _, fixture := range []struct {
		driver config.DatabaseDriver
		dsn    func(*testing.T) string
	}{
		{databasetest.SQLiteDriver, nil},
		{config.DatabaseDriverMySQL, databasetest.MySQLDSN},
		{config.DatabaseDriverPostgres, databasetest.PostgresDSN},
	} {
		t.Run(string(fixture.driver), func(t *testing.T) {
			root := t.TempDir()
			cfg := config.DatabaseConfig{Driver: fixture.driver}
			if fixture.dsn != nil {
				cfg.DSN = fixture.dsn(t)
			} else {
				cfg.Connector = databasetest.SQLite(filepath.Join(root, "schema.db")).Connector
			}
			db, err := database.ConnectForTest(cfg)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := database.Close(db); err != nil {
					t.Error(err)
				}
			})

			// Build directly from the registered models so -update does not
			// depend on the contract it is about to replace.
			snapshot, err := testSchema.FreshSnapshotForTest(db)
			if err != nil {
				t.Fatal(err)
			}
			golden := filepath.Join("testdata", "schema", string(fixture.driver)+".golden")
			if *updateSchemaSnapshot {
				if err := os.WriteFile(golden, []byte(snapshot), 0o644); err != nil {
					t.Fatal(err)
				}
				return
			}
			want, err := os.ReadFile(golden)
			if err != nil {
				t.Fatal(err)
			}
			if string(want) != snapshot {
				t.Errorf("%s differs from a freshly initialized database\n%s", golden, schemaSnapshotDiff(string(want), snapshot))
			}
		})
	}
}

func schemaSnapshotDiff(want, got string) string {
	oldLines, newLines := strings.Split(want, "\n"), strings.Split(got, "\n")
	start := 0
	for start < len(oldLines) && start < len(newLines) && oldLines[start] == newLines[start] {
		start++
	}
	oldEnd, newEnd := len(oldLines), len(newLines)
	for oldEnd > start && newEnd > start && oldLines[oldEnd-1] == newLines[newEnd-1] {
		oldEnd--
		newEnd--
	}
	var diff strings.Builder
	fmt.Fprintf(&diff, "--- golden\n+++ fresh schema\n@@ line %d @@\n", start+1)
	for _, line := range oldLines[max(0, start-3):start] {
		fmt.Fprintf(&diff, " %s\n", line)
	}
	for _, line := range oldLines[start:oldEnd] {
		fmt.Fprintf(&diff, "-%s\n", line)
	}
	for _, line := range newLines[start:newEnd] {
		fmt.Fprintf(&diff, "+%s\n", line)
	}
	return diff.String()
}
