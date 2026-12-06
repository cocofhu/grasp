package database

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"

	"sandbox-gateway/internal/models"

	"gorm.io/gorm"
)

type schemaBaseline struct {
	ID             uint   `gorm:"primaryKey;autoIncrement:false"`
	InstallationID string `gorm:"size:24;not null"`
}

func (schemaBaseline) TableName() string { return "gateway_schema_v1" }

// InstallationID identifies the backend resources owned by this database.
func InstallationID(db *gorm.DB) (string, error) {
	var baseline schemaBaseline
	if err := db.Take(&baseline, 1).Error; err != nil {
		return "", err
	}
	if bytes, err := hex.DecodeString(baseline.InstallationID); err != nil || len(bytes) != 12 || baseline.InstallationID != strings.ToLower(baseline.InstallationID) {
		return "", errors.New("invalid Gateway installation identity")
	}
	return baseline.InstallationID, nil
}

func initializeSchema(db *gorm.DB, stateDirs []string) error {
	baseline := &schemaBaseline{ID: 1}
	var count int64
	if db.Migrator().HasTable(baseline) {
		if err := db.Model(baseline).Where("id = 1").Count(&count).Error; err != nil {
			return err
		}
	} else {
		tables, err := db.Migrator().GetTables()
		if err != nil {
			return err
		}
		for _, table := range tables {
			if db.Name() == "sqlite" && strings.HasPrefix(table, "sqlite_") {
				continue
			}
			return fmt.Errorf("an empty sandbox-gateway database is required, found table %q from another installation or version", table)
		}
		for _, dir := range stateDirs {
			entries, err := os.ReadDir(dir)
			if err != nil && !errors.Is(err, fs.ErrNotExist) {
				return err
			}
			if len(entries) != 0 {
				return fmt.Errorf("fresh installation requires an empty E2B state directory at %q", dir)
			}
		}
		if err := db.Migrator().CreateTable(baseline); err != nil {
			return err
		}
	}
	if err := db.AutoMigrate(&models.Sandbox{}, &models.DiagnosticEvent{}, &models.DiagnosticWatermark{}); err != nil {
		return err
	}
	if count == 1 {
		return nil
	}
	var identity [12]byte
	rand.Read(identity[:])
	baseline.InstallationID = hex.EncodeToString(identity[:])
	return db.Create(baseline).Error
}
