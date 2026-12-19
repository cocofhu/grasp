package ledgertest

import (
	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/tokenledger"
	"github.com/cocofhu/grasp/internal/tokenledger/api"
	"github.com/cocofhu/grasp/internal/tokenledger/internal/app"
)

// Writer constructs the same bound writer used by the server.
func Writer(db *gorm.DB) api.Writer {
	return tokenledger.New(db).Writer()
}

// Entry is the recorder input used by the storage tests.
type Entry = app.Entry

func Record(db *gorm.DB, entry Entry) { app.Record(db, entry) }

func Start(db *gorm.DB, dir string) (*app.Recorder, error) {
	return app.Start(db, dir)
}

func Pending(db *gorm.DB) int { return app.Pending(db) }
