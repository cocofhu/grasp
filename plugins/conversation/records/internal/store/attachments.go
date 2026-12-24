package store

import (
	"context"
	"maps"
	"slices"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
)

// PinAttachments participates in FIFO admission. Caller-supplied references
// are not ours to delete unless a managed inline upload already owns the ref.
func (s *Records) PinAttachments(ctx context.Context, id, turnID string, refs map[string]bool) error {
	db := s.db.For(ctx)
	for _, ref := range slices.Sorted(maps.Keys(refs)) {
		if !refs[ref] {
			var links []conversationschema.ConversationAttachment
			if err := db.Clauses(clause.Locking{Strength: "UPDATE"}).Where("ref = ?", ref).Find(&links).Error; err != nil {
				return err
			}
			if len(links) == 0 {
				continue
			}
		}
		link := conversationschema.ConversationAttachment{SessionID: id, TurnID: turnID, Ref: ref}
		if err := db.Clauses(clause.OnConflict{DoNothing: true}).Create(&link).Error; err != nil {
			return err
		}
	}
	return nil
}

// The web composer can resubmit the same ref after withdrawing a waiter.
// Keep drafts for up to a day. History and other turns have independent pins.
func releaseDiscarded(db *gorm.DB, id string, ids []string) error {
	history := db.Model(&conversationschema.ConversationMessage{}).Select("id").Where("session_id = ? AND id IN ?", id, ids)
	return db.Model(&conversationschema.ConversationAttachment{}).
		Where("session_id = ? AND turn_id IN ? AND turn_id NOT IN (?) AND release_at IS NULL", id, ids, history).
		Update("release_at", time.Now().Add(24*time.Hour)).Error
}

// CollectAttachments is invoked on close, deletion and startup. A failed
// object removal leaves its retired link durable for the next attempt.
func (s *Records) CollectAttachments(ctx context.Context, drop func(string) error) error {
	db := s.db.For(ctx).WithContext(ctx)
	now := time.Now()
	var refs []string
	if err := db.Model(&conversationschema.ConversationAttachment{}).Distinct("ref").Where("release_at <= ?", now).Pluck("ref", &refs).Error; err != nil {
		return err
	}
	for _, ref := range refs {
		if err := db.Transaction(func(tx *gorm.DB) error {
			var links []conversationschema.ConversationAttachment
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("ref = ?", ref).Find(&links).Error; err != nil {
				return err
			}
			alive := slices.ContainsFunc(links, func(link conversationschema.ConversationAttachment) bool {
				return link.ReleaseAt == nil || link.ReleaseAt.After(now)
			})
			if len(links) > 0 && !alive {
				if err := drop(ref); err != nil {
					return err
				}
			}
			return tx.Where("ref = ? AND release_at <= ?", ref, now).Delete(&conversationschema.ConversationAttachment{}).Error
		}); err != nil {
			return err
		}
	}
	return nil
}
