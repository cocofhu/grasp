package store

import (
	"gorm.io/gorm"

	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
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
	r := tx.Model(&conversationschema.Conversation{}).
		Where("id = ? AND title_state = ?", id, sessionstate.TitlePending).
		UpdateColumns(map[string]any{"title": title, "title_state": sessionstate.TitleFromPrompt})
	return r.RowsAffected == 1, r.Error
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
	return tx.Model(&conversationschema.Conversation{}).
		Where("id = ? AND title_state <> ?", row.ID, sessionstate.TitleFixed).
		UpdateColumns(map[string]any{"title": title, "title_state": sessionstate.TitleFixed}).Error
}
