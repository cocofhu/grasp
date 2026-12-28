// Package artifact assembles the artifact application and its consumers.
package artifact

import (
	"errors"

	"github.com/cocofhu/grasp/plugins/artifact/internal/app"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
)

const MaxFileBytes = app.MaxArtifactFileBytes

// Module binds the catalog and file delivery to the same session store.
type Module struct {
	project Project
	Store   *app.ArtifactService
	pins    conversationapi.ArtifactPins
}

// New requires both the write lock and the catalog scope before publishing the store.
func New(in Inputs) (*Module, error) {
	if in.DB == nil || in.LockSession == nil || in.ArtifactSessions == nil || in.ArtifactPins == nil {
		return nil, errors.New("artifact requires storage, a session lock, a scoped session catalog and artifact pins")
	}
	return &Module{project: in.Project, pins: in.ArtifactPins, Store: app.NewArtifactService(in.DB, in.MaxFileBytes, in.LockSession, in.ArtifactSessions, in.ArtifactPins)}, nil
}

func (m *Module) API() attachments.Service { return m.Store.API(m.pins, m.project) }
