// Package fixture gives ledger tests access to persisted event and receipt data.
package fixture

import (
	"gorm.io/gorm"

	"github.com/cocofhu/grasp/plugins/identity/usage/internal/store"
)

// Event has the persisted event fields for fixture data.
type Event store.TokenUsageEvent

// Total returns the sum of the four usage components.
func (e Event) Total() int64 { return store.TokenUsageEvent(e).Total() }

func CreateEvent(db *gorm.DB, event *Event) error {
	return db.Create((*store.TokenUsageEvent)(event)).Error
}

func CreateEvents(db *gorm.DB, events []Event) error {
	rows := make([]store.TokenUsageEvent, len(events))
	for i, event := range events {
		rows[i] = store.TokenUsageEvent(event)
	}
	return db.Create(&rows).Error
}

func FirstEvent(db *gorm.DB, event *Event) error {
	return db.First((*store.TokenUsageEvent)(event)).Error
}

func FindEvents(db *gorm.DB, events *[]Event) error {
	var rows []store.TokenUsageEvent
	if err := db.Find(&rows).Error; err != nil {
		return err
	}
	found := make([]Event, len(rows))
	for i, row := range rows {
		found[i] = Event(row)
	}
	*events = found
	return nil
}

func CountEvents(db *gorm.DB, count *int64) error {
	return db.Model(&store.TokenUsageEvent{}).Count(count).Error
}
