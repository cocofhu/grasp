package services

import (
	"github.com/cocofhu/grasp/internal/preview"
	"gorm.io/gorm"
)

func NewArtifactDeliveryService(db *gorm.DB, arts *ArtifactService, preview *preview.Service) *ArtifactDeliveryService {
	return NewFileDeliveryService(db, arts, preview.OpenArtifactSource)
}
