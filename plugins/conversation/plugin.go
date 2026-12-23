package conversation

import turnqueue "github.com/cocofhu/grasp/plugins/conversation/queue"

// Inputs contains the additional capabilities requested by the queue.
type Inputs struct {
	Wakeups turnqueue.Wakeups `cap:"queue.wakeups" optional:"true"`
}
