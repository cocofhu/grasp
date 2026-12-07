// Package fixture gives ledger tests access to persisted event and receipt data.
package fixture

import (
	"github.com/cocofhu/grasp/internal/tokenledger/internal/store"
	"gorm.io/gorm"
)

// Event has the persisted event fields for fixture data.
type Event store.TokenUsageEvent

// Total returns the sum of the four usage components.
func (e Event) Total() int64 { return store.TokenUsageEvent(e).Total() }

// Report has the persisted receipt fields for fixture data.
type Report store.TokenUsageReport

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

func CreateReports(db *gorm.DB, reports []Report) error {
	rows := make([]store.TokenUsageReport, len(reports))
	for i, report := range reports {
		rows[i] = store.TokenUsageReport(report)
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

func FindReports(db *gorm.DB, reports *[]Report) error {
	var rows []store.TokenUsageReport
	if err := db.Find(&rows).Error; err != nil {
		return err
	}
	found := make([]Report, len(rows))
	for i, row := range rows {
		found[i] = Report(row)
	}
	*reports = found
	return nil
}

func CountEvents(db *gorm.DB, count *int64) error {
	return db.Model(&store.TokenUsageEvent{}).Count(count).Error
}

func DeleteEvents(db *gorm.DB) error {
	return db.Session(&gorm.Session{AllowGlobalUpdate: true}).Delete(&store.TokenUsageEvent{}).Error
}
