// Package artifact assembles the artifact application and its consumers.
package artifact

import (
	"context"
	"io"

	"github.com/cocofhu/grasp/internal/artifact/api"
	implementation "github.com/cocofhu/grasp/internal/artifact/internal/app"
	"github.com/cocofhu/grasp/internal/mcp"
	"github.com/cocofhu/grasp/internal/models"
	"gorm.io/gorm"
)

type LegacyService = implementation.ArtifactService
type LegacyFile = implementation.ArtifactFile
type LegacyDelivery = implementation.ArtifactDeliveryService
type Turn = implementation.ArtifactTurn

const MaxFileBytes = implementation.MaxArtifactFileBytes

var (
	ErrNotFound       = implementation.ErrArtifactNotFound
	ErrRunNotTerminal = implementation.ErrArtifactRunNotTerminal
)

func NewLegacyService(db *gorm.DB) *LegacyService {
	return implementation.NewArtifactService(db)
}

func NewLegacyDelivery(db *gorm.DB, arts *LegacyService, open func(context.Context, string, string, string) (io.ReadCloser, string, error)) *LegacyDelivery {
	return implementation.NewFileDeliveryService(db, arts, open)
}

func LegacyVisibleQuery(db *gorm.DB, column string) *gorm.DB {
	return implementation.ExcludeHiddenArtifacts(db, column)
}

func LegacyEscapeLikePattern(value string) string {
	return implementation.EscapeLikePattern(value)
}

type Module struct {
	legacy *LegacyService
}

func New(db *gorm.DB, maxFileBytes int64) *Module {
	legacy := NewLegacyService(db)
	legacy.SetFileSizeLimit(maxFileBytes)
	return &Module{legacy: legacy}
}

func (m *Module) Legacy() *LegacyService { return m.legacy }

func (m *Module) API() api.Service { return APIOf(m.legacy) }

func (m *Module) MCPStore() mcp.Store { return mcpStore{service: m.API()} }

func LegacyTurnFiles(db *gorm.DB, runID, nodeID, turnID string) []models.ArtifactAttachment {
	return implementation.ArtifactTurnFiles(db, runID, nodeID, turnID)
}
