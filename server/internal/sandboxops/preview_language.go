package sandboxops

import (
	"github.com/cocofhu/grasp/internal/lang"
	solomodule "github.com/cocofhu/grasp/internal/solo/api/storage"
	"gorm.io/gorm"
)

// PreviewAgentLanguage returns the frozen language of the Agent serving a preview.
func PreviewAgentLanguage(db *gorm.DB, sessionID string) lang.Tag {
	if db == nil {
		return lang.Default
	}
	return solomodule.NewRecords(db).SessionLanguage(sessionID)
}
