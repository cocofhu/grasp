package service

import (
	"context"
	"errors"
	"net"
	"net/http"
	"time"

	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"

	"github.com/cocofhu/grasp/link"
)

// This observer lives on one synchronous stream request. Only validated
// operation IDs reach the callback. Binding and peer headers never do.
type streamLog struct {
	ctx             context.Context
	start, upgraded time.Time
	hop             string
	forward         bool
	target          link.OpenRequest
}

func newStreamLog(ctx context.Context, hop string) *streamLog {
	return &streamLog{ctx: ctx, hop: hop, start: time.Now()}
}

func (s *streamLog) serve(lifetime context.Context, w http.ResponseWriter, r *http.Request, token string, dispatch func(link.OpenRequest) (net.Conn, error)) bool {
	err := link.ServeObservedStream(lifetime, w, r, token, func(t link.OpenRequest) (net.Conn, error) {
		s.target = t
		return dispatch(t)
	}, func() { s.upgraded = time.Now(); s.open(nil) })
	if s.upgraded.IsZero() {
		s.open(err)
		return false
	}
	if err != nil {
		reason := "relay_failed"
		if errors.Is(err, context.Canceled) {
			reason = "canceled"
		}
		log.Ctx(s.ctx).Warn().Str("event", "gateway.stream.close").Str("hop", s.hop).
			Str("operation_id", s.target.Operation).Str("reason", reason).Str("outcome", "interrupted").
			Int64("cost_ms", time.Since(s.upgraded).Milliseconds()).Msg("gateway stream interrupted")
	}
	return true
}

func (s *streamLog) open(err error) {
	level, outcome, reason := zerolog.InfoLevel, "upgraded", "ok"
	if err != nil {
		level, outcome = zerolog.WarnLevel, "rejected"
		switch {
		case errors.Is(err, link.ErrOffline):
			reason = "offline"
		case errors.Is(err, link.ErrService):
			reason = "invalid_service"
		case errors.Is(err, link.ErrRelocate):
			reason = "relocate"
		default:
			outcome, reason = "unknown", "confirmation_missing"
		}
	}
	ev := log.Ctx(s.ctx).WithLevel(level).Str("event", "gateway.stream.open").
		Str("hop", s.hop).Bool("forward", s.forward).Str("outcome", outcome).
		Str("reason", reason).Int64("open_ms", time.Since(s.start).Milliseconds())
	if s.target.Operation != "" {
		ev.Str("operation_id", s.target.Operation).Uint8("service_kind", uint8(s.target.Service))
	}
	ev.Msg("gateway stream open")
}

func recordProvider(ctx context.Context, operation string, start time.Time, err error) {
	level, outcome, reason := zerolog.InfoLevel, "completed", "ok"
	if err != nil {
		level, outcome, reason = zerolog.WarnLevel, "failed", "provider_error"
	}
	log.Ctx(ctx).WithLevel(level).Str("event", "provider.call").Str("operation", operation).
		Str("outcome", outcome).Str("reason", reason).Int64("cost_ms", time.Since(start).Milliseconds()).Msg("provider call")
}
