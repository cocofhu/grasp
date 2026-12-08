package workspaceowner

import (
	"strings"

	"github.com/cocofhu/grasp/internal/models"
	"gorm.io/gorm"
)

// ActiveProjectSessions lists sessions still holding a sandbox for the project.
// A session counts when the id is in its frozen repository list.
func ActiveProjectSessions(db *gorm.DB, id string) ([]models.SoloSession, error) {
	id = strings.TrimSpace(id)
	var rows []models.SoloSession
	err := db.Where("status IN ?", []models.SoloStatus{models.SoloStatusStarting, models.SoloStatusRunning}).
		Order("updated_at desc").Find(&rows).Error
	if err != nil {
		return nil, err
	}
	out := make([]models.SoloSession, 0)
	for i := range rows {
		if sessionUsesProject(&rows[i], id) {
			out = append(out, rows[i])
		}
	}
	return out, nil
}

func sessionUsesProject(row *models.SoloSession, id string) bool {
	if id == "" {
		return false
	}
	for _, repo := range row.Repos {
		if repo.ProjectID == id {
			return true
		}
	}
	return false
}
