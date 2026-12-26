package sandboxops

import (
	"gorm.io/gorm"

	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	installationapi "github.com/cocofhu/grasp/plugins/identity/installation/api"
)

// ResidentStores groups the sandbox database with the capabilities acquired
// from Conversation and Identity for the same installation.
type ResidentStores struct {
	DB       *gorm.DB
	Sessions conversationapi.ProjectSessions
	Capacity installationapi.CapacityPolicy
}
