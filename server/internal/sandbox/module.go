package sandbox

import (
	"github.com/cocofhu/grasp/internal/sandbox/api"
	"github.com/cocofhu/grasp/internal/sandbox/internal/store"
	soloapi "github.com/cocofhu/grasp/internal/solo/api"
	"gorm.io/gorm"
)

// Module provides the sandbox record views used by the server.
type Module struct {
	PreviewRecords api.PreviewRecords
}

func New(db *gorm.DB, sessions soloapi.PreviewSessions) *Module {
	return &Module{PreviewRecords: NewPreviewRecords(db, sessions)}
}

// Start and Stop participate in the server lifecycle for request-scoped work.
func (*Module) Start() {}

func (*Module) Stop() {}

// Records supplies the persisted sandbox and archive operations.
type Records = store.Records

func NewRecords(db *gorm.DB) *Records { return store.NewRecords(db) }
