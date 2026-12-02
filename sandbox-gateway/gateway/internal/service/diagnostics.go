package service

import (
	"context"
	"time"

	"sandbox-gateway/internal/driver"
	"sandbox-gateway/internal/models"
	"sandbox-gateway/internal/store"

	"github.com/rs/zerolog/log"
)

type requestIDKey struct{}

func WithDiagnosticRequestID(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, requestIDKey{}, id)
}

func (s *SandboxService) DiagnosticEvents(ctx context.Context, id string, after uint64, limit int) (store.DiagnosticPage, error) {
	return s.store.DiagnosticEvents(ctx, id, after, limit)
}

func (s *SandboxService) recordDiagnostic(ctx context.Context, id, kind string, from, to string) {
	requestID, _ := ctx.Value(requestIDKey{}).(string)
	writeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 500*time.Millisecond)
	defer cancel()
	event := models.DiagnosticEvent{
		SandboxID: id, At: time.Now().UTC(), Kind: kind, RequestID: requestID, From: from, To: to,
	}
	if to == models.StatusRunning {
		if identifier, ok := s.drv.(driver.InstanceIdentifier); ok {
			lookupCtx, stop := context.WithTimeout(writeCtx, 250*time.Millisecond)
			instance, err := identifier.InstanceID(lookupCtx, id)
			stop()
			if err == nil {
				event.Instance = instance
			}
		}
	}
	if err := s.store.AppendDiagnosticEvent(writeCtx, event); err != nil {
		log.Warn().Err(err).Msg("write sandbox diagnostic event")
	}
}

func (s *SandboxService) diagnosticResult(ctx context.Context, id, operation, success, next string, err error) {
	if err != nil {
		s.recordDiagnostic(ctx, id, operation+".failed", "", models.StatusError)
		return
	}
	s.recordDiagnostic(ctx, id, operation+"."+success, "", next)
}
