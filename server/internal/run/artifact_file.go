package run

import (
	"github.com/cocofhu/grasp/internal/run/api"
	"github.com/cocofhu/grasp/internal/run/internal/store"
	"gorm.io/gorm"
)

func NewArtifactFileOwner(db *gorm.DB) api.ArtifactFileOwner {
	return store.NewArtifactFileOwner(db)
}
