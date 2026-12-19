package session

import (
	"strings"

	soloapi "github.com/cocofhu/grasp/internal/solo/api"
)

func chatConfigurationID(row *soloapi.Session) string {
	return strings.TrimSpace(row.CurrentConfigurationID)
}

func appliedChatConfigurationID(row *soloapi.Session) string {
	return strings.TrimSpace(row.AppliedConfigurationID)
}

// chatModelID selects the next turn's model. Empty selects the primary model.
func chatModelID(row *soloapi.Session) string {
	if row == nil {
		return ""
	}
	return strings.TrimSpace(row.CurrentModelID)
}

// appliedChatModelID is the model the sandbox chat was last given.
func appliedChatModelID(row *soloapi.Session) string {
	if row == nil {
		return ""
	}
	return strings.TrimSpace(row.AppliedModelID)
}
