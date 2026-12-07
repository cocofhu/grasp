package services

import (
	"context"
	"io"

	"github.com/cocofhu/grasp/internal/artifact"
	"github.com/cocofhu/grasp/internal/artifact/api"
	"github.com/cocofhu/grasp/internal/models"
	"gorm.io/gorm"
)

type ArtifactService = artifact.LegacyService
type ArtifactDeliveryService = artifact.LegacyDelivery
type ArtifactFile = artifact.LegacyFile
type ArtifactTurn = artifact.Turn
type ArtifactFilter = api.Filter
type ArtifactTree = api.Tree
type ArtifactTreeWorkflow = api.TreeWorkflow

const MaxArtifactFileBytes = artifact.MaxFileBytes

var (
	ErrArtifactNotFound       = artifact.ErrNotFound
	ErrArtifactRunNotTerminal = artifact.ErrRunNotTerminal
)

func NewArtifactService(db *gorm.DB) *ArtifactService { return artifact.NewLegacyService(db) }

func NewFileDeliveryService(db *gorm.DB, arts *ArtifactService, open func(context.Context, string, string, string) (io.ReadCloser, string, error)) *ArtifactDeliveryService {
	return artifact.NewLegacyDelivery(db, arts, open)
}

func ExcludeHiddenArtifacts(db *gorm.DB, column string) *gorm.DB {
	return artifact.LegacyVisibleQuery(db, column)
}

func EscapeLikePattern(value string) string { return artifact.LegacyEscapeLikePattern(value) }

func ArtifactTurnFiles(db *gorm.DB, runID, nodeID, turnID string) []models.ArtifactAttachment {
	return artifact.LegacyTurnFiles(db, runID, nodeID, turnID)
}
