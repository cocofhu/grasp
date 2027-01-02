package embed_test

import (
	"testing"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/plugins/page-harness/embed"
	"github.com/cocofhu/grasp/plugins/page-harness/embed/api"
	"github.com/cocofhu/grasp/plugins/page-harness/embed/embedtest"
)

func TestEmbeddingContract(t *testing.T) {
	t.Run("memory", func(t *testing.T) {
		embedtest.RunEmbeddingContract(t, func(*testing.T) api.Embedding { return embedtest.NewEmbedding() })
	})
	t.Run("postgres", func(t *testing.T) {
		embedtest.RunEmbeddingContract(t, func(t *testing.T) api.Embedding {
			t.Helper()
			db := databasetest.Temporary(t)
			return embed.NewStore(db)
		})
	})
}
