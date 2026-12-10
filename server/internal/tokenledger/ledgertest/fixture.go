package ledgertest

import (
	"github.com/cocofhu/grasp/internal/tokenledger/internal/fixture"
	"gorm.io/gorm"
)

// Event contains persisted ledger event fixture data.
type Event = fixture.Event

// Report contains persisted ledger receipt fixture data.
type Report = fixture.Report

// CreateEvent inserts a single fixture event.
func CreateEvent(db *gorm.DB, event *Event) error {
	return fixture.CreateEvent(db, event)
}

// CreateEvents inserts fixture events in one batch.
func CreateEvents(db *gorm.DB, events []Event) error {
	return fixture.CreateEvents(db, events)
}

// CreateReports inserts fixture receipts in one batch.
func CreateReports(db *gorm.DB, reports []Report) error {
	return fixture.CreateReports(db, reports)
}

// FirstEvent loads the first event matching the supplied query.
func FirstEvent(db *gorm.DB, event *Event) error {
	return fixture.FirstEvent(db, event)
}

// FindEvents loads the events matching the supplied query.
func FindEvents(db *gorm.DB, events *[]Event) error {
	return fixture.FindEvents(db, events)
}

// FindReports loads the receipts matching the supplied query.
func FindReports(db *gorm.DB, reports *[]Report) error {
	return fixture.FindReports(db, reports)
}

// CountEvents counts the events matching the supplied query.
func CountEvents(db *gorm.DB, count *int64) error {
	return fixture.CountEvents(db, count)
}
