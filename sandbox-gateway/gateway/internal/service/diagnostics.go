package service

import (
	"context"
	"sync"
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

// Each sandbox has a FIFO of writes. Both pending observations and concurrent
// driver/database calls are bounded. Idle sandboxes retain no worker or state.
type diagnosticWriter struct {
	mu             sync.Mutex
	tails          map[string]chan struct{}
	slots, workers chan struct{}
}

func (w *diagnosticWriter) tail(id string) chan struct{} {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.tails[id]
}

func (s *SandboxService) DiagnosticEvents(ctx context.Context, id string, after uint64, limit int) (store.DiagnosticPage, error) {
	if tail := s.diagnostics.tail(id); tail != nil {
		select {
		case <-tail:
		case <-ctx.Done():
			return store.DiagnosticPage{}, ctx.Err()
		}
	}
	return s.store.DiagnosticEvents(ctx, id, after, limit)
}

func (s *SandboxService) recordDiagnostic(ctx context.Context, id, kind, from, to string) {
	requestID, _ := ctx.Value(requestIDKey{}).(string)
	event := models.DiagnosticEvent{
		SandboxID: id, At: time.Now().UTC(), Kind: kind, RequestID: requestID, From: from, To: to,
	}
	w := &s.diagnostics
	select {
	case w.slots <- struct{}{}:
	default:
		log.Warn().Str("sandbox_id", id).Msg("sandbox diagnostic queue full")
		return
	}
	done := make(chan struct{})
	w.mu.Lock()
	previous := w.tails[id]
	w.tails[id] = done
	w.mu.Unlock()
	identifier, _ := s.drv.(driver.InstanceIdentifier)
	go func() {
		if previous != nil {
			<-previous
		}
		w.workers <- struct{}{}
		s.writeDiagnostic(event, done, identifier)
		<-w.workers
		w.mu.Lock()
		if w.tails[id] == done {
			delete(w.tails, id)
		}
		close(done)
		w.mu.Unlock()
		<-w.slots
	}()
}

func (s *SandboxService) writeDiagnostic(event models.DiagnosticEvent, current chan struct{}, identifier driver.InstanceIdentifier) {
	// Only attribute an identity while this observation is still current. A
	// slow inspect must not attach a replacement to an earlier running event.
	if identifier != nil && event.To == models.StatusRunning && s.diagnostics.tail(event.SandboxID) == current {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		instance, err := identifier.InstanceID(ctx, event.SandboxID)
		cancel()
		if err == nil && s.diagnostics.tail(event.SandboxID) == current {
			event.Instance = instance
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := s.store.AppendDiagnosticEvent(ctx, event); err != nil {
		log.Warn().Err(err).Str("sandbox_id", event.SandboxID).Msg("write sandbox diagnostic event")
	}
}

func (s *SandboxService) diagnosticResult(ctx context.Context, id, operation, success, next string, err error) {
	if err != nil {
		s.recordDiagnostic(ctx, id, operation+".failed", "", models.StatusError)
		return
	}
	s.recordDiagnostic(ctx, id, operation+"."+success, "", next)
}
