package selection

import (
	"strings"

	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
)

func ConfigurationID(row *conversationapi.Session) string {
	return strings.TrimSpace(row.CurrentConfigurationID)
}

func AppliedConfigurationID(row *conversationapi.Session) string {
	return strings.TrimSpace(row.AppliedConfigurationID)
}

// ModelID selects the next turn's model. Empty selects the primary model.
func ModelID(row *conversationapi.Session) string {
	if row == nil {
		return ""
	}
	return strings.TrimSpace(row.CurrentModelID)
}

// AppliedModelID is the model the sandbox chat was last given.
func AppliedModelID(row *conversationapi.Session) string {
	if row == nil {
		return ""
	}
	return strings.TrimSpace(row.AppliedModelID)
}
