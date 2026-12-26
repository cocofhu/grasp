package tokenledger

import (
	"context"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/plugins/identity/usage/api/usageinput"
	"github.com/cocofhu/grasp/plugins/identity/usage/internal/app"
	"github.com/cocofhu/grasp/plugins/storage/database"
	"github.com/cocofhu/grasp/plugins/storage/objectstore"
)

// Module binds accounting to the database.
type Module struct {
	db       database.Handle
	recorder *app.Recorder
}

func New(db *gorm.DB) *Module {
	return &Module{db: database.NewHandle(db)}
}

func (m *Module) Start(bucket objectstore.Bucket) error {
	recorder, err := app.Start(m.db.For(context.Background()), bucket)
	if err != nil {
		return err
	}
	m.recorder = recorder
	return nil
}

func (m *Module) Stop() {
	if m.recorder != nil {
		m.recorder.Close()
	}
}

// Report uses the recorder's own timeout even when the caller was cancelled.
func (m *Module) Report(_ context.Context, report usageinput.Report) {
	app.Record(m.db.For(context.Background()), report)
}
