package session

import (
	"context"
	"errors"
	"time"

	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"

	turnqueue "github.com/cocofhu/grasp/plugins/conversation/queue"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
)

// Only the server-assigned message ID crosses from admission into the FIFO.
// The client key, claim, worker binding, content and reply are never logged.
func recordAdmission(ctx context.Context, id string, replay bool, err error) {
	outcome := "accepted"
	if replay {
		outcome = "replayed"
	}
	turnResult(ctx, id, outcome, 0, err).Str("event", "turn.admission").Msg("turn admission")
}

func recordExecution(ctx context.Context, id, stage, outcome string, epoch int64, elapsed time.Duration, err error) {
	turnResult(ctx, id, outcome, epoch, err).Str("event", "turn.execution").
		Str("stage", stage).Int64("cost_ms", elapsed.Milliseconds()).Msg("turn execution")
}

func recordDelivery(ctx context.Context, id, stage, outcome string, epoch int64, err error) {
	turnResult(ctx, id, outcome, epoch, err).Str("event", "turn.delivery").
		Str("stage", stage).Msg("turn delivery")
}

func turnResult(ctx context.Context, id, outcome string, epoch int64, err error) *zerolog.Event {
	level, reason := zerolog.InfoLevel, "ok"
	switch {
	case errors.Is(err, turnqueue.ErrQueueReplaced):
		level, outcome, reason = zerolog.WarnLevel, "superseded", "ownership_lost"
	case errors.Is(err, gateway.ErrResumePending):
		level, outcome, reason = zerolog.WarnLevel, "pending", "resume_pending"
	case err != nil:
		level, outcome, reason = failureClass(err)
	}
	ev := log.Ctx(ctx).WithLevel(level).Str("outcome", outcome).Str("reason", reason)
	if id != "" {
		ev.Str("turn_id", id).Str("operation_id", gateway.TurnOperation(id))
	}
	if epoch > 0 {
		ev.Int64("epoch", epoch)
	}
	return ev
}
