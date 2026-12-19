// Package artifact assembles the artifact application and its consumers.
package artifact

import (
	"github.com/cocofhu/grasp/internal/artifact/api"
	implementation "github.com/cocofhu/grasp/internal/artifact/internal/app"

	"gorm.io/gorm"
)

type Turn = implementation.ArtifactTurn

const MaxFileBytes = implementation.MaxArtifactFileBytes

var ErrNotFound = implementation.ErrArtifactNotFound

// Module binds the catalog and file delivery to the same session store.
type Module struct {
	Store *implementation.ArtifactService
}

func New(db *gorm.DB, maxFileBytes int64) *Module {
	store := implementation.NewArtifactService(db)
	store.SetFileSizeLimit(maxFileBytes)
	return &Module{Store: store}
}

func (m *Module) API() api.Service { return serviceAdapter{store: m.Store} }
