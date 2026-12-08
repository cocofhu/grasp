package services

import (
	"github.com/cocofhu/grasp/internal/lang"
	"gorm.io/gorm"
)

// PreviewAgentLanguage is the language of the Agent that sb runs.
func PreviewAgentLanguage(db *gorm.DB, solo bool, threadID, runID, nodeID string) lang.Tag {
	if db == nil {
		return lang.Default
	}
	return sandboxLanguageFor(db, solo, threadID, runID, nodeID, soloSessionLanguage)
}
