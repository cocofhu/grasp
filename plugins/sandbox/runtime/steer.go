package runtime

import (
	"github.com/rs/zerolog/log"

	turnqueue "github.com/cocofhu/grasp/plugins/conversation/queue"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
)

// SteerResult maps a bridge steer answer onto the turnqueue contract: a
// delivered input joined the turn, a turn that already ended needs no
// interrupt, an agent that cannot take input mid-turn is interrupted, and an
// input the agent handed back or that failed to arrive waits for the turn to
// finish: the turn's work is worth more than the head start.
func SteerResult(status gateway.SteerStatus, err error) turnqueue.SteerResult {
	switch {
	case err == nil && status == gateway.SteerDelivered:
		return turnqueue.SteerJoined
	case err == nil && status == gateway.SteerNoTurn:
		return turnqueue.SteerDeferred
	case err == nil && status == gateway.SteerUnsupported:
		return turnqueue.SteerRejected
	case status != gateway.SteerFailed && status != gateway.SteerDeclined:
		return turnqueue.SteerUnconfirmed
	case err != nil:
		log.Warn().Err(err).Str("status", string(status)).Msg("steer: native delivery failed; the input runs after the turn")
	}
	return turnqueue.SteerDeclined
}
