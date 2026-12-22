package share_test

import (
	"path/filepath"
	"testing"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/plugins/identity/share"
	"github.com/cocofhu/grasp/plugins/identity/share/api"
	"github.com/cocofhu/grasp/plugins/identity/share/sharetest"
	"github.com/cocofhu/grasp/plugins/storage/database"
)

func TestEmbeddingContract(t *testing.T) {
	t.Run("memory", func(t *testing.T) {
		sharetest.RunEmbeddingContract(t, func(*testing.T) api.Embedding { return sharetest.NewEmbedding() })
	})
	t.Run("sqlite", func(t *testing.T) {
		sharetest.RunEmbeddingContract(t, func(t *testing.T) api.Embedding {
			t.Helper()
			db, err := databasetest.OpenSQLiteTest(filepath.Join(t.TempDir(), "embed.db"))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := database.Close(db); err != nil {
					t.Error(err)
				}
			})
			return share.EmbeddingFor(db)
		})
	})
}
