package database

import (
	"crypto/rand"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"strings"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/cocofhu/grasp/internal/config"
	"github.com/cocofhu/grasp/internal/models"
)

type schemaBaseline struct {
	ID uint `gorm:"primaryKey;autoIncrement:false"`
}

func (schemaBaseline) TableName() string { return "grasp_schema_v1" }

func schemaReady(db *gorm.DB) (bool, error) {
	if !db.Migrator().HasTable(&schemaBaseline{}) {
		return false, nil
	}
	var count int64
	err := db.Model(&schemaBaseline{}).Where("id = 1").Count(&count).Error
	return count == 1, err
}

func (s *Schema) initializeSchema(db *gorm.DB, freshDirs []string) error {
	ready, err := schemaReady(db)
	if err != nil {
		return err
	}
	baseline := &schemaBaseline{ID: 1}
	if !ready && !db.Migrator().HasTable(baseline) {
		tables, err := db.Migrator().GetTables()
		if err != nil {
			return err
		}
		for _, table := range tables {
			if db.Name() == string(config.DatabaseDriverSQLite) && strings.HasPrefix(table, "sqlite_") {
				continue
			}
			return fmt.Errorf("an empty Grasp database is required, found table %q from another installation or version", table)
		}
		if err := requireEmptyDirectories(freshDirs); err != nil {
			return err
		}
		if err := db.Migrator().CreateTable(baseline); err != nil {
			return err
		}
	}
	// MySQL may leave a partially created schema if its connection dies during
	// DDL. The baseline table is created first and sealed only after all seeds.
	if err := db.AutoMigrate(s.tables...); err != nil {
		return fmt.Errorf("apply Grasp schema: %w", err)
	}
	if ready {
		return nil
	}
	if err := ensureWorkspace(db); err != nil {
		return err
	}
	state := models.Installation{ID: models.InstallationRowID, Identity: strings.ToLower(rand.Text())}
	if err := db.Clauses(clause.OnConflict{DoNothing: true}).Create(&state).Error; err != nil {
		return err
	}
	return db.Create(baseline).Error
}

func requireEmptyDirectories(paths []string) error {
	for _, path := range paths {
		path = strings.TrimSpace(path)
		if path == "" {
			continue
		}
		err := filepath.WalkDir(path, func(_ string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if !d.IsDir() {
				return fmt.Errorf("fresh installation requires an empty data directory at %q", path)
			}
			return nil
		})
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return nil
}
