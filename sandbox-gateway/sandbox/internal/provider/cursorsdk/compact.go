package cursorsdk

import (
	"context"
	"errors"

	"backend/internal/provider"
)

// Compact runs the local SDK operation without consuming uncheckpointed input
// saved for the next ordinary prompt.
func (s *session) Compact(ctx context.Context) provider.Compaction {
	s.turnMu.Lock()
	defer s.turnMu.Unlock()
	if !s.canCompact {
		return provider.Compaction{State: provider.CompactUnsupported}
	}
	if ctx.Err() != nil {
		return provider.Compaction{State: provider.CompactCancelled}
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	t := &activeTurn{done: make(chan struct{}), cancel: cancel}
	s.mu.Lock()
	s.turn = t
	s.mu.Unlock()
	defer s.endTurn()
	res := provider.Compaction{State: provider.CompactUnknown}
	_, err := s.proc.call(ctx, map[string]any{"type": "compact"})
	if err != nil && ctx.Err() == nil {
		if !errors.Is(err, errExited) {
			res.State = provider.CompactFailed
		}
		return res
	}
	select {
	case <-t.done:
	case <-ctx.Done():
		s.cancelRun(t)
	case <-s.proc.done:
		return res
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if t.end.Usage != nil {
		res.Usage = map[string]provider.TokenUsage{s.model.ID: t.end.Usage.tokens()}
		provider.AddUsage(s.cumUsage, res.Usage)
	}
	switch {
	case t.end.Status == "cancelled":
		res.State = provider.CompactCancelled
	case t.end.Status == "error" || t.end.Summary == "error":
		res.State = provider.CompactFailed
	case t.end.Status == "finished" && t.end.Summary == "completed":
		res.State, res.Trimmed = provider.CompactCompleted, t.end.Trimmed
	}
	return res
}
