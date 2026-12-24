// Package artifact assembles the artifact application and its consumers.
package artifact

import (
	"errors"

	"github.com/cocofhu/grasp/plugins/artifact/internal/app"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
)

const MaxFileBytes = app.MaxArtifactFileBytes

// Module binds the catalog and file delivery to the same session store.
type Module struct {
	Store *app.ArtifactService
}

// New requires both the write lock and the catalog scope before publishing the store.
func New(in Inputs) (*Module, error) {
	if in.DB == nil || in.LockSession == nil || in.ArtifactSessions == nil {
		return nil, errors.New("artifact requires storage, a session lock and a scoped session catalog")
	}
	return &Module{Store: app.NewArtifactService(in.DB, in.MaxFileBytes, in.LockSession, in.ArtifactSessions)}, nil
}

func (m *Module) API() attachments.Service { return m.Store.API() }
