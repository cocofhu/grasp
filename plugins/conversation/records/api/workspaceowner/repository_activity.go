// Package workspaceowner reports which sessions still hold a repository.
package workspaceowner

import (
	"strings"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/models"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
)

// ActiveRepositorySessions lists sessions still holding a sandbox for the repository.
// A session counts when the id is in its frozen repository list.
func ActiveRepositorySessions(db *gorm.DB, id string) ([]conversationschema.Conversation, error) {
	id = strings.TrimSpace(id)
	var rows []conversationschema.Conversation
	err := db.Where("status IN ?", []models.ConversationStatus{models.ConversationStatusStarting, models.ConversationStatusRunning}).
		Order("updated_at desc").Find(&rows).Error
	if err != nil {
		return nil, err
	}
	out := make([]conversationschema.Conversation, 0)
	for i := range rows {
		if sessionUsesRepository(&rows[i], id) {
			out = append(out, rows[i])
		}
	}
	return out, nil
}

func sessionUsesRepository(row *conversationschema.Conversation, id string) bool {
	if id == "" {
		return false
	}
	for _, repo := range row.Repos {
		if repo.RepositoryID == id {
			return true
		}
	}
	return false
}
