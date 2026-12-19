package sandbox

import (
	"gorm.io/gorm"

	conversationapi "github.com/cocofhu/grasp/internal/conversation/api"
	"github.com/cocofhu/grasp/internal/sandbox/api"
)

// Module provides the sandbox record views used by the server.
type Module struct {
	PreviewRecords api.PreviewRecords
}

func New(db *gorm.DB, sessions conversationapi.PreviewSessions) *Module {
	return &Module{PreviewRecords: NewPreviewRecords(db, sessions)}
}

// Start and Stop participate in the server lifecycle for request-scoped work.
func (*Module) Start() {}

func (*Module) Stop() {}
