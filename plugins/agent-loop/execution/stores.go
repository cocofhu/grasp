package conversationops

import (
	"gorm.io/gorm"

	turnqueue "github.com/cocofhu/grasp/plugins/conversation/queue"
	sandboxrecords "github.com/cocofhu/grasp/plugins/sandbox/records/api/storage"
)

// SessionStores carries the installed owners' handles for one project.
// DB is used for cross-owner transactions and model selection.
type SessionStores struct {
	DB        *gorm.DB
	Queues    *turnqueue.PendingStore
	Turns     *turnqueue.ExecutionRecords
	Residents sandboxrecords.ExecutionResidents
}
