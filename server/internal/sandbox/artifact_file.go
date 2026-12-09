package sandbox

import (
	"github.com/cocofhu/grasp/internal/sandbox/api"
	"github.com/cocofhu/grasp/internal/sandbox/internal/store"
	"gorm.io/gorm"
)

func NewArtifactFileOwner(db *gorm.DB) api.ArtifactFileOwner {
	return store.NewRecords(db)
}
