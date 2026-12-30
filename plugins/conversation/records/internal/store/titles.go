package store

import (
	"gorm.io/gorm"

	conversationturn "github.com/cocofhu/grasp/plugins/conversation/records/api/turn"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
)

// The caller holds the session lock. A withdrawn queue entry, context
// command or message replay never reaches this transition.
func applyFirstTitle(tx *gorm.DB, id, text string) (bool, error) {
	title := conversationturn.FirstTitle(text)
	if title == "" {
		return false, nil
	}
	r := tx.Model(&conversationschema.ConversationAutoTitle{}).
		Where("session_id = ? AND has_text = ?", id, false).UpdateColumn("has_text", true)
	if r.Error != nil || r.RowsAffected == 0 {
		return false, r.Error
	}
	return true, tx.Model(&conversationschema.Conversation{}).Where("id = ?", id).UpdateColumn("title", title).Error
}

// Recheck the saved title and the original binding under the session lock,
// including when replaying a checkpoint. A rejected echo must leave the
// discovery marker in place even when the visible title would be identical.
func applyNativeTitle(tx *gorm.DB, row *conversationschema.Conversation, out conversationturn.TurnResult) error {
	if out.SessionTitle == "" || out.ChatID == "" || row.WorkspaceDeleted ||
		row.ChatID != out.ChatID || row.ChatVersion != out.ChatVersion {
		return nil
	}
	title := (conversationturn.TitleContext{Current: row.Title}).NativeTitle([]string{out.SessionTitle})
	if title == "" {
		return nil
	}
	r := tx.Delete(&conversationschema.ConversationAutoTitle{}, "session_id = ?", row.ID)
	if r.Error != nil || r.RowsAffected == 0 {
		return r.Error
	}
	return tx.Model(&conversationschema.Conversation{}).Where("id = ?", row.ID).UpdateColumn("title", title).Error
}
