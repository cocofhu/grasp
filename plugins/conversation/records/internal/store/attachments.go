package store

import (
	"context"
	"maps"
	"slices"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
)

// PinAttachments participates in FIFO admission. Caller-supplied references
// are not ours to delete unless a managed inline upload already owns the ref.
func (s *Records) PinAttachments(ctx context.Context, id string, refs map[string]bool) error {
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
		link := conversationschema.ConversationAttachment{SessionID: id, Ref: ref}
		if err := db.Clauses(clause.OnConflict{DoNothing: true}).Create(&link).Error; err != nil {
			return err
		}
	}
	return nil
}

// CollectAttachments is invoked after deletion and at startup. A failed
// object removal leaves its retired link durable for the next attempt.
func (s *Records) CollectAttachments(ctx context.Context, drop func(string) error) error {
	db := s.db.For(ctx).WithContext(ctx)
	var refs []string
	if err := db.Model(&conversationschema.ConversationAttachment{}).Distinct("ref").Where("retired = ?", true).Pluck("ref", &refs).Error; err != nil {
		return err
	}
	for _, ref := range refs {
		if err := db.Transaction(func(tx *gorm.DB) error {
			var links []conversationschema.ConversationAttachment
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("ref = ?", ref).Find(&links).Error; err != nil {
				return err
			}
			alive := slices.ContainsFunc(links, func(link conversationschema.ConversationAttachment) bool { return !link.Retired })
			if len(links) > 0 && !alive {
				if err := drop(ref); err != nil {
					return err
				}
			}
			return tx.Where("ref = ? AND retired = ?", ref, true).Delete(&conversationschema.ConversationAttachment{}).Error
		}); err != nil {
			return err
		}
	}
	return nil
}
