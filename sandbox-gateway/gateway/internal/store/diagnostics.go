package store

import (
	"context"
	"sort"
	"time"

	"sandbox-gateway/internal/models"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const diagnosticEventLimit = 2000

type DiagnosticPage struct {
	Events        []models.DiagnosticEvent `json:"events"`
	Next          uint64                   `json:"next"`
	PrunedThrough uint64                   `json:"prunedThrough,omitempty"`
	HasMore       bool                     `json:"hasMore"`
}

func (s *Store) AppendDiagnosticEvent(ctx context.Context, event models.DiagnosticEvent) error {
	return s.sess(ctx).Transaction(func(tx *gorm.DB) error {
		// Acquire the per-sandbox row lock before allocating the sequence ID.
		// Otherwise a PostgreSQL insert with a lower ID could commit after an
		// already published higher ID for that same sandbox.
		key := models.DiagnosticWatermark{SandboxID: event.SandboxID, UpdatedAt: event.At}
		if err := tx.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "sandbox_id"}},
			DoUpdates: clause.AssignmentColumns([]string{"updated_at"}),
		}).Create(&key).Error; err != nil {
			return err
		}
		return tx.Create(&event).Error
	})
}

// DiagnosticEvents is also available after the live sandbox row is deleted.
func (s *Store) DiagnosticEvents(ctx context.Context, id string, after uint64, limit int) (DiagnosticPage, error) {
	page := DiagnosticPage{Next: after, Events: []models.DiagnosticEvent{}}
	err := s.sess(ctx).Transaction(func(tx *gorm.DB) error {
		var watermark []uint64
		if err := tx.Model(&models.DiagnosticWatermark{}).Where("sandbox_id = ?", id).Pluck("through", &watermark).Error; err != nil {
			return err
		}
		if len(watermark) > 0 {
			page.PrunedThrough = watermark[0]
			page.Next = max(after, page.PrunedThrough)
		}
		if err := tx.Where("sandbox_id = ? AND id > ?", id, page.Next).Order("id").Limit(limit + 1).Find(&page.Events).Error; err != nil {
			return err
		}
		if len(page.Events) > limit {
			page.HasMore = true
			page.Events = page.Events[:limit]
		}
		if len(page.Events) > 0 {
			page.Next = page.Events[len(page.Events)-1].ID
		}
		return nil
	})
	return page, err
}

func (s *Store) PruneDiagnosticEvents(ctx context.Context, now time.Time) error {
	type boundary struct {
		SandboxID string
		Last      uint64
	}
	expiry := now.Add(-14 * 24 * time.Hour)
	return s.sess(ctx).Transaction(func(tx *gorm.DB) error {
		var old []boundary
		if err := tx.Model(&models.DiagnosticEvent{}).Select("sandbox_id, MAX(id) AS last").
			Where("at < ?", expiry).Group("sandbox_id").Scan(&old).Error; err != nil {
			return err
		}
		var crowded []string
		if err := tx.Model(&models.DiagnosticEvent{}).Select("sandbox_id").Group("sandbox_id").
			Having("COUNT(*) > ?", diagnosticEventLimit).Pluck("sandbox_id", &crowded).Error; err != nil {
			return err
		}
		for _, id := range crowded {
			var ids []uint64
			if err := tx.Model(&models.DiagnosticEvent{}).Where("sandbox_id = ?", id).Order("id DESC").
				Offset(diagnosticEventLimit).Limit(1).Pluck("id", &ids).Error; err != nil {
				return err
			}
			if len(ids) > 0 {
				old = append(old, boundary{SandboxID: id, Last: ids[0]})
			}
		}
		sort.Slice(old, func(i, j int) bool { return old[i].SandboxID < old[j].SandboxID })
		for _, row := range old {
			watermark := models.DiagnosticWatermark{SandboxID: row.SandboxID, Through: row.Last, UpdatedAt: now}
			if err := tx.Clauses(clause.OnConflict{
				Columns: []clause.Column{{Name: "sandbox_id"}},
				DoUpdates: clause.Assignments(map[string]any{
					"through":    gorm.Expr("CASE WHEN diagnostic_watermarks.through < ? THEN ? ELSE diagnostic_watermarks.through END", row.Last, row.Last),
					"updated_at": now,
				}),
			}).Create(&watermark).Error; err != nil {
				return err
			}
			if err := tx.Where("sandbox_id = ? AND id <= ?", row.SandboxID, row.Last).Delete(&models.DiagnosticEvent{}).Error; err != nil {
				return err
			}
		}
		return tx.Where("updated_at < ? AND sandbox_id NOT IN (?) AND sandbox_id NOT IN (?)",
			expiry, tx.Model(&models.Sandbox{}).Select("id"), tx.Model(&models.DiagnosticEvent{}).Select("sandbox_id")).
			Delete(&models.DiagnosticWatermark{}).Error
	})
}
