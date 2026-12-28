package database

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"strings"

	"sandbox-gateway/internal/models"

	"gorm.io/gorm"
)

const stateDDL = "CREATE TABLE gateway_state(name text PRIMARY KEY,body text NOT NULL,revision text NOT NULL)"

// The installation ID is allocated once, before any sandbox table is
// created. Interrupted DDL can resume without changing ownership.
type bootstrap struct {
	ID             uint   `gorm:"primaryKey;autoIncrement:false"`
	InstallationID string `gorm:"size:24;not null"`
	Complete       bool   `gorm:"not null"`
}

func (bootstrap) TableName() string { return "gateway_bootstrap" }

func (b bootstrap) valid() bool {
	raw, err := hex.DecodeString(b.InstallationID)
	return b.ID == 1 && err == nil && len(raw) == 12 && b.InstallationID == strings.ToLower(b.InstallationID)
}

// InstallationID identifies the backend resources owned by this database.
func InstallationID(db *gorm.DB) (string, error) {
	var state bootstrap
	if err := db.Where("complete = ?", true).Take(&state, 1).Error; err != nil {
		return "", err
	}
	if !state.valid() {
		return "", errors.New("invalid Gateway installation identity")
	}
	return state.InstallationID, nil
}

func initializeSchema(db *gorm.DB) error {
	tables, err := checkCatalog(db)
	if err != nil {
		return err
	}
	var state bootstrap
	if len(tables) != 0 {
		var rows []bootstrap
		if err := db.Limit(2).Find(&rows).Error; err != nil {
			return err
		}
		switch {
		case len(rows) == 0 && len(tables) == 1:
			// DDL completed, but the installation ID was never allocated.
		case len(rows) == 1 && rows[0].valid():
			state = rows[0]
		default:
			return errors.New("invalid Gateway installation metadata")
		}
	}
	if state.Complete {
		if tables["gateway_state"] == nil {
			return errors.New("missing gateway state table")
		}
		if tables["sandboxes"] == nil {
			return errors.New("missing gateway sandbox table")
		}
		return nil
	}
	if len(tables) == 0 {
		if err := db.Migrator().CreateTable(&state); err != nil {
			return err
		}
	}
	if state.ID == 0 {
		var identity [12]byte
		rand.Read(identity[:])
		state.ID, state.InstallationID = 1, hex.EncodeToString(identity[:])
		if err := db.Create(&state).Error; err != nil {
			return err
		}
	}
	if tables["sandboxes"] == nil {
		if err := db.Migrator().CreateTable(&models.Sandbox{}); err != nil {
			return err
		}
		if _, err := checkCatalog(db); err != nil {
			return err
		}
	}
	if tables["gateway_state"] == nil {
		if err := db.Exec(stateDDL).Error; err != nil {
			return err
		}
	}
	if _, err := checkCatalog(db); err != nil {
		return err
	}
	return db.Model(&state).UpdateColumn("complete", true).Error
}
