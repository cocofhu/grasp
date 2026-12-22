package ledgertest

import (
	"gorm.io/gorm"

	"github.com/cocofhu/grasp/plugins/identity/usage/internal/fixture"
)

// Event contains persisted ledger event fixture data.
type Event = fixture.Event

// CreateEvent inserts a single fixture event.
func CreateEvent(db *gorm.DB, event *Event) error {
	return fixture.CreateEvent(db, event)
}

// CreateEvents inserts fixture events in one batch.
func CreateEvents(db *gorm.DB, events []Event) error {
	return fixture.CreateEvents(db, events)
}

// FirstEvent loads the first event matching the supplied query.
func FirstEvent(db *gorm.DB, event *Event) error {
	return fixture.FirstEvent(db, event)
}

// FindEvents loads the events matching the supplied query.
func FindEvents(db *gorm.DB, events *[]Event) error {
	return fixture.FindEvents(db, events)
}

// CountEvents counts the events matching the supplied query.
func CountEvents(db *gorm.DB, count *int64) error {
	return fixture.CountEvents(db, count)
}
