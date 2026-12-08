package services

import (
	"strings"

	"github.com/cocofhu/grasp/internal/modelrouting"
	"github.com/cocofhu/grasp/internal/models"
)

func chatConfigurationID(row *models.SoloSession) string {
	if row.CurrentModelSet {
		return strings.TrimSpace(row.CurrentConfigurationID)
	}
	return strings.TrimSpace(row.InitialConfigurationID)
}

func appliedChatConfigurationID(row *models.SoloSession) string {
	if row.AppliedModelSet {
		return strings.TrimSpace(row.AppliedConfigurationID)
	}
	return strings.TrimSpace(row.InitialConfigurationID)
}

// chatModelID is the model the next turn should use. An old row that never
// stored a current model still follows its opening model.
func chatModelID(row *models.SoloSession) string {
	if row == nil {
		return ""
	}
	if row.CurrentModelSet {
		return strings.TrimSpace(row.CurrentModelID)
	}
	return strings.TrimSpace(row.InitialModelID)
}

// appliedChatModelID is the model the sandbox chat was last given.
func appliedChatModelID(row *models.SoloSession) string {
	if row == nil {
		return ""
	}
	return modelrouting.AppliedOrInitialModelID(row.AppliedModelSet, row.AppliedModelID, row.InitialModelID)
}
