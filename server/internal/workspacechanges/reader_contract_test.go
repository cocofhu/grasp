package workspacechanges_test

import (
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/cocofhu/grasp/internal/database"
	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/workspacechanges/api"
	"github.com/cocofhu/grasp/internal/workspacechanges/internal/store"
	"github.com/cocofhu/grasp/internal/workspacechanges/workspacechangestest"
)

func TestSQLiteReaderContract(t *testing.T) {
	workspacechangestest.TestReaderContract(t, func(t *testing.T, fixture workspacechangestest.ReaderFixture) api.Reader {
		t.Helper()
		db, err := databasetest.OpenSQLiteTest(filepath.Join(t.TempDir(), "workspace_changes.db"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = database.Close(db) })
		for _, seed := range fixture.Baselines {
			row := store.WorkspaceChangeBaseline{
				OwnerKind: models.WorkspaceChangeKind(seed.Scope.Kind), OwnerID: seed.Scope.OwnerID,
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
				OwnerKind: models.WorkspaceChangeKind(seed.Scope.Kind), OwnerID: seed.Scope.OwnerID,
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
		return workspacechangestest.NewModule(db).Reader()
	})
}

func fixtureBytes(text *string) []byte {
	if text == nil {
		return nil
	}
	return []byte(*text)
}
