package runtime

import (
	"github.com/cocofhu/grasp/internal/chatsession"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"

	"github.com/rs/zerolog/log"
)

// SteerResult maps a bridge steer answer onto the chatsession contract: a
// delivered input joined the turn, a turn that already ended needs no
// interrupt, an agent that cannot take input mid-turn is interrupted, and an
// input the agent handed back or that failed to arrive waits for the turn to
// finish: the turn's work is worth more than the head start.
func SteerResult(status sandbox.SteerStatus, err error) chatsession.SteerResult {
	switch {
	case err == nil && status == sandbox.SteerDelivered:
		return chatsession.SteerJoined
	case err == nil && status == sandbox.SteerNoTurn:
		return chatsession.SteerDeferred
	case err == nil && status == sandbox.SteerUnsupported:
		return chatsession.SteerRejected
	case err != nil:
		log.Warn().Err(err).Str("status", string(status)).Msg("steer: native delivery failed; the input runs after the turn")
	}
	return chatsession.SteerDeclined
}
