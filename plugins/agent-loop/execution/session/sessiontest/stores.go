// Package sessiontest builds test-only session inputs on one database.
package sessiontest

import (
	"gorm.io/gorm"

	conversationops "github.com/cocofhu/grasp/plugins/agent-loop/execution"
	"github.com/cocofhu/grasp/plugins/agent-loop/execution/references"
	"github.com/cocofhu/grasp/plugins/agent-loop/history"
	turnqueue "github.com/cocofhu/grasp/plugins/conversation/queue"
	repositoryapi "github.com/cocofhu/grasp/plugins/projects/repositories/api"
	sandboxrecords "github.com/cocofhu/grasp/plugins/sandbox/records/api/storage"
)

func Stores(db *gorm.DB, repos repositoryapi.Repositories) conversationops.SessionStores {
	turns := turnqueue.NewExecutionRecords(db)
	return conversationops.SessionStores{
		References: references.New(turns.Active, repos, history.ReferenceInstructions), Repositories: repos,
		DB: db, Queues: turnqueue.NewPendingStore(db),
		Turns: turns, Residents: sandboxrecords.NewRecords(db),
	}
}
