package session

import (
	"context"

	grantsapi "github.com/cocofhu/grasp/plugins/agent/api/grants"
	turnqueue "github.com/cocofhu/grasp/plugins/conversation/queue"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
)

// Preparation may outlive the controller. Commit the selected process along
// with the dispatch checkpoint and check ownership again at the actual write.
func (c *conversationChat) prepareDispatch(ctx context.Context, q *conversationTurn, prep conversationTurnPrep) (context.Context, error) {
	if c.svc.env != nil && !gateway.IsCompaction(ctx) {
		if client := c.svc.env.SessionClient(c.id); client != nil {
			q.WorkerGeneration = client.WorkerGeneration()
			q.WorkerChatID, q.RuntimeBinding = client.ChatID(), client.RuntimeBinding()
		}
	}
	var caps *grantsapi.AgentCapabilities
	if c.svc.platform != nil && q.WorkerGeneration != "" && !gateway.IsCompaction(ctx) {
		agent, err := c.svc.selection.Agent(prep.row)
		if err != nil {
			return ctx, err
		}
		caps = agent.Capabilities
		if !q.Embedded {
			caps, err = c.svc.chatCapabilities(ctx, prep.row, caps)
			if err != nil {
				return ctx, err
			}
		}
	}
	caps = dispatchCapabilities(q, caps)
	dispatch := q.Dispatched()
	dispatch.Execution = prep.execution
	check := func() error {
		if err := c.svc.authorize(ctx, prep.row.UserID); err != nil {
			return err
		}
		if err := c.svc.checkSender(ctx, c.id, q); err != nil {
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
	identity = gateway.WithTurnOrigin(identity, q.WorkerChatID, q.RuntimeBinding, q.WorkerGeneration)
	if caps != nil && len(caps.Tools) > 0 {
		issued, err := c.svc.platform.Issue(ctx, turnqueue.PlatformTurn{SessionID: c.id, TurnID: q.ID, Claim: q.Claim, Epoch: epoch, WorkerGeneration: q.WorkerGeneration}, caps.Tools)
		if err != nil {
			return ctx, err
		}
		identity = gateway.WithPlatformToken(identity, issued)
	}
	recordExecution(ctx, q.ID, "dispatch", "prepared", epoch, 0, nil)
	return gateway.WithDispatchCheck(identity, check), nil
}

// Keep the checkpoint used for steering in sync with the issued tool scope.
func dispatchCapabilities(q *conversationTurn, caps *grantsapi.AgentCapabilities) *grantsapi.AgentCapabilities {
	if q.Embedded {
		caps = caps.SessionTools(false, false)
	}
	q.HandoffDiscovery = caps.HasSessionTools()
	return caps
}
