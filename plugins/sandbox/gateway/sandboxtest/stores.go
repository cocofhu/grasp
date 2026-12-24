package sandboxtest

import (
	"gorm.io/gorm"

	conversationrecords "github.com/cocofhu/grasp/plugins/conversation/records/api/storage"
	"github.com/cocofhu/grasp/plugins/identity/installation/api/capacity"
	sandboxops "github.com/cocofhu/grasp/plugins/sandbox/manager"
)

// ResidentStores builds the same installation-scoped ports as the plugin graph.
func ResidentStores(db *gorm.DB) sandboxops.ResidentStores {
	return sandboxops.ResidentStores{DB: db, Sessions: conversationrecords.ProjectSessions(db), Capacity: capacity.NewLock(db)}
}
