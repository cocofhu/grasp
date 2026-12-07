package ledgertest

import (
	"github.com/cocofhu/grasp/internal/run/attribution"
	"github.com/cocofhu/grasp/internal/tokenledger"
	"github.com/cocofhu/grasp/internal/tokenledger/api"
	"github.com/cocofhu/grasp/internal/tokenledger/internal/app"
	"gorm.io/gorm"
)

// Writer constructs the same bound writer used by the server.
func Writer(db *gorm.DB) api.Writer {
	return tokenledger.New(db, attribution.New(db)).Writer()
}

// Entry is the legacy recorder input used by the storage tests.
type Entry = app.Entry

func Record(db *gorm.DB, entry Entry) { app.Record(db, entry, attribution.New(db)) }

func Start(db *gorm.DB, dir string) (*app.Recorder, error) {
	return app.Start(db, dir, attribution.New(db))
}

func Pending(db *gorm.DB) int { return app.Pending(db) }
