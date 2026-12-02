package database

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/config"
	"github.com/cocofhu/grasp/internal/models"
	"gorm.io/gorm"
)

func TestReadSnapshotLeavesSQLiteWriterAvailable(t *testing.T) {
	db, err := Open(config.DatabaseConfig{Driver: "sqlite", Path: filepath.Join(t.TempDir(), "snapshot space.db")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = Close(db) })
	row := models.SoloSession{ID: "snapshot-session", Title: "before"}
	if err := db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	if err := ReadSnapshot(t.Context(), db, func(reader *gorm.DB) error {
		var first, second models.SoloSession
		if err := reader.Take(&first, "id = ?", row.ID).Error; err != nil {
			return err
		}
		ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
		defer cancel()
		if err := db.WithContext(ctx).Model(&row).Update("title", "after").Error; err != nil {
			return fmt.Errorf("writer could not run during the snapshot: %w", err)
		}
		if err := reader.Take(&second, "id = ?", row.ID).Error; err != nil {
			return err
		}
		if first.Title != "before" || second.Title != "before" {
			return fmt.Errorf("snapshot changed from %q to %q", first.Title, second.Title)
		}
		if err := reader.Model(&row).Update("title", "unexpected").Error; err == nil {
			return fmt.Errorf("snapshot connection accepted a write")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	var current models.SoloSession
	if err := db.Take(&current, "id = ?", row.ID).Error; err != nil || current.Title != "after" {
		t.Fatalf("writer update was lost: %s, %v", current.Title, err)
	}
}
