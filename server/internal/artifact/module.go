// Package artifact assembles the artifact application and its consumers.
package artifact

import (
	"context"
	"io"

	"github.com/cocofhu/grasp/internal/artifact/api"
	implementation "github.com/cocofhu/grasp/internal/artifact/internal/app"
	"github.com/cocofhu/grasp/internal/artifact/internal/store"
	"github.com/cocofhu/grasp/internal/mcp"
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

func NewLegacyDelivery(db *gorm.DB, arts *LegacyService, open func(context.Context, string, string, string) (io.ReadCloser, string, error), commit api.DeliveryCommitter) *LegacyDelivery {
	return implementation.NewFileDeliveryService(db, arts, open, commit)
}

type Module struct {
	legacy *LegacyService
}

func New(db *gorm.DB, maxFileBytes int64) *Module {
	return NewWithFileSave(db, maxFileBytes, nil)
}

// NewWithFileSave wires the sandbox file import transaction.
func NewWithFileSave(db *gorm.DB, maxFileBytes int64, fileSave api.FileSaveTransaction) *Module {
	legacy := implementation.NewArtifactServiceWithFileSave(db, fileSave)
	legacy.SetFileSizeLimit(maxFileBytes)
	return &Module{legacy: legacy}
}

func (m *Module) Legacy() *LegacyService { return m.legacy }

func (m *Module) API() api.Service { return APIOf(m.legacy) }

func (m *Module) MCPStore() mcp.Store { return mcpStore{service: m.API()} }

func NewWorkflowArtifactDeletion(db *gorm.DB) api.WorkflowArtifactDeletion {
	return store.NewWorkflowArtifactDeletion(db)
}
