package database_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/cocofhu/grasp/internal/databasetest"
)

func TestOpenSQLiteTestBadParent(t *testing.T) {
	base := t.TempDir()
	blocker := filepath.Join(base, "blocker")
	if err := os.WriteFile(blocker, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := databasetest.OpenClone(filepath.Join(blocker, "nested.db")); err == nil {
		t.Fatal("expected mkdir failure when parent is a file")
	}
}
