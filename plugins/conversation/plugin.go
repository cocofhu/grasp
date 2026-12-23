package conversation

import (
	"context"

	"github.com/cocofhu/grasp/internal/config"
	"github.com/cocofhu/grasp/kernel/registry"
	"github.com/cocofhu/grasp/plugins/conversation/notification"
	turnqueue "github.com/cocofhu/grasp/plugins/conversation/queue"
	"github.com/cocofhu/grasp/plugins/conversation/records/api"
	records "github.com/cocofhu/grasp/plugins/conversation/records/api/storage"
	"github.com/cocofhu/grasp/plugins/conversation/reporting"
)

type Inputs struct {
	Context context.Context
	Config  *config.Config
	Storage Storage           `cap:"storage"`
	Wakeups turnqueue.Wakeups `cap:"queue.wakeups" optional:"true"`
}

type Outputs struct {
	Reporting     *reporting.Service
	Dashboard     *reporting.Dashboard
	Queues        *turnqueue.PendingStore
	Records       records.Records
	Notifications *notification.Service               `cap:"conversation.notifications"`
	LockSession   func(context.Context, string) error `cap:"conversation.lock-session"`
	Conversations api.ReferenceIndex
}

func Register(_ registry.Env, in Inputs) (Outputs, error) {
	s, err := New(in.Context, in.Config, in.Storage, in.Wakeups)
	if err != nil {
		return Outputs{}, err
	}
	db := in.Storage.Database()
	return Outputs{
		Reporting: reporting.New(db), Dashboard: reporting.NewDashboard(db, true), Queues: s.Queues, Records: s.Records, Notifications: s.Notifications,
		LockSession: s.Records.LockSession, Conversations: records.ReferenceIndex(s.Records),
	}, nil
}
