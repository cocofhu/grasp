package sandboxops

import (
	"gorm.io/gorm"

	conversationmodule "github.com/cocofhu/grasp/internal/conversation/api/storage"
	"github.com/cocofhu/grasp/internal/lang"
)

// PreviewAgentLanguage returns the frozen language of the Agent serving a preview.
func PreviewAgentLanguage(db *gorm.DB, sessionID string) lang.Tag {
	if db == nil {
		return lang.Default
	}
	return conversationmodule.NewRecords(db).SessionLanguage(sessionID)
}
