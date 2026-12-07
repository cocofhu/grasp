package artifact_test

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/artifact"
	"github.com/cocofhu/grasp/internal/database"
	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/internal/filestore/local"
)

func TestSaveKeepsVersionsInSharedStoreAfterCancellation(t *testing.T) {
	db, err := databasetest.OpenSQLiteTest(filepath.Join(t.TempDir(), "artifacts.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close(db) })
	service := artifact.New(db, 0).API()
	id, err := service.Save(t.Context(), "run", "node", "notes.md", "markdown", "first version")
	if err != nil {
		t.Fatal(err)
	}
	store, err := filestore.FromDB(db)
	if err != nil {
		t.Fatal(err)
	}
	archive, err := store.PrepareWorkspaceArchive(t.Context(), "784942e7-e82a-4c42-b7d7-4d6658227b22")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(archive)
	cancel()
	if _, err := service.Save(ctx, "run", "node", "notes.md", "markdown", "updated version"); err != nil {
		t.Fatal(err)
	}
	var ref string
	if err := db.Raw("SELECT content FROM artifact_versions WHERE artifact_id = ? AND revision = ?", id, 1).Scan(&ref).Error; err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(ref, filestore.Prefix+filestore.Text+"/") {
		t.Fatalf("version should use a shared text reference: %q", ref)
	}
}
