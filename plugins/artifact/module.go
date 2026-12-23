// Package artifact assembles the artifact application and its consumers.
package artifact

import (
	"gorm.io/gorm"

	"github.com/cocofhu/grasp/plugins/artifact/internal/app"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
)

const MaxFileBytes = app.MaxArtifactFileBytes

// Module binds the catalog and file delivery to the same session store.
type Module struct {
	Store *app.ArtifactService
}

func New(db *gorm.DB, maxFileBytes int64) *Module {
	store := app.NewArtifactService(db)
	store.SetFileSizeLimit(maxFileBytes)
	return &Module{Store: store}
}

func (m *Module) API() attachments.Service { return serviceAdapter{store: m.Store} }
