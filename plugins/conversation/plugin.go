package conversation

import (
	"context"

	"github.com/cocofhu/grasp/internal/config"
	"github.com/cocofhu/grasp/kernel/registry"
	"github.com/cocofhu/grasp/plugins/conversation/notification"
	turnqueue "github.com/cocofhu/grasp/plugins/conversation/queue"
	records "github.com/cocofhu/grasp/plugins/conversation/records/api/storage"
)

type Inputs struct {
	Context context.Context
	Config  *config.Config
	Storage Storage           `cap:"storage"`
	Wakeups turnqueue.Wakeups `cap:"queue.wakeups" optional:"true"`
}

type Outputs struct {
	Queues        *turnqueue.PendingStore
	Records       records.Records
	Notifications *notification.Service
}

func Register(_ registry.Env, in Inputs) (Outputs, error) {
	s, err := New(in.Context, in.Config, in.Storage, in.Wakeups)
	if err != nil {
		return Outputs{}, err
	}
	return Outputs{Queues: s.Queues, Records: s.Records, Notifications: s.Notifications}, nil
}
