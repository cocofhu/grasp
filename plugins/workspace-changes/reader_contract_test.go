package changes_test

import (
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/cocofhu/grasp/internal/databasetest"
	changesapi "github.com/cocofhu/grasp/plugins/projects/workspaces/api/changes"
	"github.com/cocofhu/grasp/plugins/storage/database"
	"github.com/cocofhu/grasp/plugins/workspace-changes/changestest"
	"github.com/cocofhu/grasp/plugins/workspace-changes/internal/store"
)

func TestSQLiteReaderContract(t *testing.T) {
	changestest.TestReaderContract(t, func(t *testing.T, fixture changestest.ReaderFixture) changesapi.Reader {
		t.Helper()
		db, err := databasetest.OpenSQLiteTest(filepath.Join(t.TempDir(), "workspace_changes.db"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = database.Close(db) })
		for _, seed := range fixture.Baselines {
			row := store.WorkspaceChangeBaseline{
				SpaceID:    seed.Scope.SpaceID,
				Generation: seed.Scope.Generation, Trees: seed.Trees,
			}
			if err := db.Create(&row).Error; err != nil {
				t.Fatal(err)
			}
		}
		for _, seed := range fixture.Snapshots {
			payload, err := json.Marshal(seed.Snapshot)
			if err != nil {
				t.Fatal(err)
			}
			row := store.WorkspaceChangeSnapshot{
				SpaceID:    seed.Scope.SpaceID,
				Generation: seed.Scope.Generation,
			}
			if err := json.Unmarshal(payload, &row); err != nil {
				t.Fatal(err)
			}
			if err := db.Create(&row).Error; err != nil {
				t.Fatal(err)
			}
			for fileID, file := range seed.Files {
				content := store.WorkspaceChangeContent{
					SnapshotID: row.ID, FileID: fileID,
					Patch: fixtureBytes(file.Patch), Before: fixtureBytes(file.Before), After: fixtureBytes(file.After),
				}
				if err := db.Create(&content).Error; err != nil {
					t.Fatal(err)
				}
			}
		}
		return changestest.NewModule(db, nil).Reader()
	})
}

func fixtureBytes(text *string) []byte {
	if text == nil {
		return nil
	}
	return []byte(*text)
}
