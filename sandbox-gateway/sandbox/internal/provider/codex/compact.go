package codex

import (
	"context"
	"errors"
	"time"

	"backend/internal/acp"
	"backend/internal/provider"
)

// Compact installs the listener before dispatch: notifications may arrive
// before the RPC receipt. Never start a prompt or replay a lost receipt.
func (s *session) Compact(ctx context.Context) provider.Compaction {
	s.turnMu.Lock()
	defer s.turnMu.Unlock()
	if ctx.Err() != nil {
		return provider.Compaction{State: provider.CompactCancelled}
	}
	t := &activeTurn{compact: true, done: make(chan turnEnd, 1)}
	s.mu.Lock()
	s.turn = t
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.turn = nil
		s.mu.Unlock()
	}()
	call, cancel := context.WithTimeout(ctx, rpcTimeout)
	_, err := s.conn.Call(call, "thread/compact/start", map[string]any{"threadId": s.threadID})
	cancel()
	if err != nil {
		var rpc *acp.RPCError
		if errors.As(err, &rpc) {
			if rpc.Code == -32601 {
				return provider.Compaction{State: provider.CompactUnsupported}
			}
			return provider.Compaction{State: provider.CompactFailed}
		}
		_ = s.conn.Close()
		return provider.Compaction{State: provider.CompactUnknown}
	}

	var end turnEnd
	select {
	case end = <-t.done:
	case <-ctx.Done():
		_ = s.Cancel()
		select {
		case end = <-t.done:
		case <-time.After(provider.InterruptGrace):
			_ = s.conn.Close()
			return provider.Compaction{State: provider.CompactUnknown}
		case <-s.conn.Done():
			return provider.Compaction{State: provider.CompactUnknown}
		}
	case <-s.conn.Done():
		return provider.Compaction{State: provider.CompactUnknown}
	}
	s.mu.Lock()
	samples := t.usage
	s.mu.Unlock()
	usage, partial := s.settleUsage(samples)
	s.mu.Lock()
	defer s.mu.Unlock()
	result := provider.Compaction{State: provider.CompactUnknown, Usage: usage, UsagePartial: partial}
	provider.AddUsage(s.cumUsage, result.Usage)
	switch end.status {
	case "completed":
		if t.compacted && end.errText == "" && t.errText == "" {
			result.State = provider.CompactCompleted
		}
	case "interrupted":
		result.State = provider.CompactCancelled
	case "failed":
		result.State = provider.CompactFailed
	}
	return result
}
