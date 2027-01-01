package gateway

import (
	"context"
	"errors"
	"time"

	"github.com/rs/zerolog/log"

	"github.com/cocofhu/grasp/link"
)

// The server can fail before reaching Gateway. A missing handshake does
// not establish whether the remote service has already received the request.
func recordDial(ctx context.Context, service link.Service, operation string, started time.Time, err error) {
	if err == nil {
		return
	}
	outcome, reason := "failed", "transport"
	switch {
	case errors.Is(err, link.ErrOutcomeUnknown):
		outcome, reason = "unknown", "confirmation_missing"
	case errors.Is(err, link.ErrOffline):
		reason = "offline"
	case errors.Is(err, link.ErrService):
		reason = "invalid_service"
	case errors.Is(err, context.DeadlineExceeded):
		reason = "deadline"
	case errors.Is(err, context.Canceled):
		outcome, reason = "canceled", "canceled"
	}
	ev := log.Ctx(ctx).Warn().Str("event", "gateway.dial").Str("outcome", outcome).Str("reason", reason).
		Uint8("service_kind", uint8(service)).Int64("cost_ms", time.Since(started).Milliseconds())
	if link.IsTurnOperation(operation) {
		ev.Str("operation_id", operation)
	}
	ev.Msg("gateway dial failed")
}
