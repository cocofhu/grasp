package session

import (
	"context"

	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
)

// Preparation may outlive the controller. Commit the selected process along
// with the dispatch checkpoint and check ownership again at the actual write.
func (c *conversationChat) prepareDispatch(ctx context.Context, q *conversationTurn, prep conversationTurnPrep) (context.Context, error) {
	if c.svc.env != nil {
		if client := c.svc.env.SessionClient(c.id); client != nil {
			q.WorkerGeneration = client.WorkerGeneration()
		}
	}
	dispatch := q.Dispatched()
	dispatch.Execution = prep.execution
	check := func() error {
		if err := c.svc.authorize(ctx, prep.row.UserID); err != nil {
			return err
		}
		return c.sess.CheckpointActive(&dispatch)
	}
	if err := check(); err != nil {
		return ctx, err
	}
	epoch, err := c.svc.runtime.PendingStore().ActiveEpoch(ctx, c.id, q.ID, q.Claim)
	if err != nil {
		return ctx, err
	}
	identity := gateway.WithExecution(ctx, q.ID, epoch)
	identity = gateway.WithWorkerGeneration(identity, q.WorkerGeneration)
	return gateway.WithDispatchCheck(identity, check), nil
}
