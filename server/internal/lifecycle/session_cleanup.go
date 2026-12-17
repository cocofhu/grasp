package lifecycle

import (
	"context"

	"github.com/rs/zerolog/log"
	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/sandbox"
	sandboxapi "github.com/cocofhu/grasp/internal/sandbox/api"
)

// RunCleanup binds the session and resident services at the entry point.
type RunCleanup func(*runCleanup)

type runCleanup struct {
	boxes                       sandboxapi.RunDeletion
	removeTurns, removeSessions func(context.Context, []string) error
	cancel                      func(context.Context, uint) error
}

func WithSessionCleanup(removeTurns, removeSessions func(context.Context, []string) error, cancel func(context.Context, uint) error) RunCleanup {
	return func(c *runCleanup) {
		c.removeTurns, c.removeSessions, c.cancel = removeTurns, removeSessions, cancel
	}
}

func newRunCleanup(db *gorm.DB, options []RunCleanup) runCleanup {
	c := runCleanup{boxes: sandbox.NewRunDeletion(db)}
	for _, opt := range options {
		opt(&c)
	}
	return c
}

// prepare runs in the deletion transaction. A resident keeps its gateway
// identity and recovery points until the existing cleanup worker releases it.
func (c runCleanup) prepare(ctx context.Context, ids []string) ([]uint, error) {
	if c.cancel == nil {
		return nil, nil
	}
	pending, err := c.boxes.QueueWorkflowResidents(ctx, ids)
	if err != nil {
		return nil, err
	}
	if err := c.removeTurns(ctx, ids); err != nil {
		return nil, err
	}
	return pending, c.removeSessions(ctx, ids)
}

// release runs only after commit. A failed release remains durable and must
// not report the already committed database deletion as rolled back.
func (c runCleanup) release(ctx context.Context, pending []uint) {
	for _, id := range pending {
		if err := c.cancel(ctx, id); err != nil {
			log.Warn().Err(err).Uint("sandbox", id).Msg("workflow sandbox cleanup pending")
		}
	}
}
