// Package sessiontest builds test-only session inputs on one database.
package sessiontest

import (
	"gorm.io/gorm"

	conversationops "github.com/cocofhu/grasp/plugins/agent-loop/execution"
	turnqueue "github.com/cocofhu/grasp/plugins/conversation/queue"
	sandboxrecords "github.com/cocofhu/grasp/plugins/sandbox/records/api/storage"
)

func Stores(db *gorm.DB) conversationops.SessionStores {
	return conversationops.SessionStores{
		DB: db, Queues: turnqueue.NewPendingStore(db),
		Turns: turnqueue.NewExecutionRecords(db), Residents: sandboxrecords.NewRecords(db),
	}
}
