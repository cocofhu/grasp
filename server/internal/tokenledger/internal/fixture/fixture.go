// Package fixture gives ledger tests access to persisted event and receipt data.
package fixture

import (
	ledgerrows "github.com/cocofhu/grasp/internal/tokenledger/internal/rows"
	"gorm.io/gorm"
)

// Event has the persisted event fields for fixture data.
type Event ledgerrows.Event

// Total returns the sum of the four usage components.
func (e Event) Total() int64 { return ledgerrows.Event(e).Total() }

// Report has the persisted receipt fields for fixture data.
type Report ledgerrows.Report

func CreateEvent(db *gorm.DB, event *Event) error {
	return db.Create((*ledgerrows.Event)(event)).Error
}

func CreateEvents(db *gorm.DB, events []Event) error {
	rows := make([]ledgerrows.Event, len(events))
	for i, event := range events {
		rows[i] = ledgerrows.Event(event)
	}
	return db.Create(&rows).Error
}

func CreateReports(db *gorm.DB, reports []Report) error {
	rows := make([]ledgerrows.Report, len(reports))
	for i, report := range reports {
		rows[i] = ledgerrows.Report(report)
	}
	return db.Create(&rows).Error
}

func FirstEvent(db *gorm.DB, event *Event) error {
	return db.First((*ledgerrows.Event)(event)).Error
}

func FindEvents(db *gorm.DB, events *[]Event) error {
	var rows []ledgerrows.Event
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
	var rows []ledgerrows.Report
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
	return db.Model(&ledgerrows.Event{}).Count(count).Error
}

func DeleteEvents(db *gorm.DB) error {
	return db.Session(&gorm.Session{AllowGlobalUpdate: true}).Delete(&ledgerrows.Event{}).Error
}
