package conversationops

import (
	"gorm.io/gorm"

	"github.com/cocofhu/grasp/plugins/agent-loop/execution/references"
	turnqueue "github.com/cocofhu/grasp/plugins/conversation/queue"
	"github.com/cocofhu/grasp/plugins/identity/usage/api/usageinput"
	repositoryapi "github.com/cocofhu/grasp/plugins/projects/repositories/api"
	sandboxrecords "github.com/cocofhu/grasp/plugins/sandbox/records/api/storage"
)

// SessionStores carries the installed owners' handles for one project.
// DB is used for cross-owner transactions and model selection.
type SessionStores struct {
	References   *references.Service
	Repositories repositoryapi.Repositories
	DB           *gorm.DB
	Queues       *turnqueue.PendingStore
	Turns        *turnqueue.ExecutionRecords
	Residents    sandboxrecords.ExecutionResidents
	Usage        usageinput.Reporter
}
