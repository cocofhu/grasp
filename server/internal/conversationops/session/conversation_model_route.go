package session

import (
	"strings"

	conversationapi "github.com/cocofhu/grasp/internal/conversation/api"
)

func chatConfigurationID(row *conversationapi.Session) string {
	return strings.TrimSpace(row.CurrentConfigurationID)
}

func appliedChatConfigurationID(row *conversationapi.Session) string {
	return strings.TrimSpace(row.AppliedConfigurationID)
}

// chatModelID selects the next turn's model. Empty selects the primary model.
func chatModelID(row *conversationapi.Session) string {
	if row == nil {
		return ""
	}
	return strings.TrimSpace(row.CurrentModelID)
}

// appliedChatModelID is the model the sandbox chat was last given.
func appliedChatModelID(row *conversationapi.Session) string {
	if row == nil {
		return ""
	}
	return strings.TrimSpace(row.AppliedModelID)
}
