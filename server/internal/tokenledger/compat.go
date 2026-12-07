package tokenledger

import (
	"github.com/cocofhu/grasp/internal/models"
	ledger "github.com/cocofhu/grasp/internal/tokenledger/internal/app"
	ledgerrows "github.com/cocofhu/grasp/internal/tokenledger/internal/rows"
	"gorm.io/gorm"
)

// Entry carries the measured delta and snapshot attribution of one operation.
type Entry = ledger.Entry

// Recorder writes usage reports through the durable journal.
type Recorder = ledger.Recorder

// Rows splits a usage delta into model buckets for persistence.
func Rows(entry Entry) []ledgerrows.Event { return ledger.Rows(entry) }

// Record queues an operation for the recorder associated with the database.
func Record(db *gorm.DB, entry Entry) { ledger.Record(db, entry) }

// Start replays existing reports before beginning the retry loop.
func Start(db *gorm.DB, dir string) (*Recorder, error) { return ledger.Start(db, dir) }

// Pending counts usage reports that still need to be committed.
func Pending(db *gorm.DB) int { return ledger.Pending(db) }

func StatusFromNode(status models.NodeRunStatus) models.TokenLedgerStatus {
	return ledger.StatusFromNode(status)
}
