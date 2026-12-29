package service

import (
	"context"
	"os"
	"strings"
	"time"

	"backend/internal/provider"
)

func nativeCompactor(p provider.Session) (provider.Compactor, bool) {
	c, ok := p.(provider.Compactor)
	if !ok || !p.Capabilities().Compact {
		return nil, false
	}
	for name := range strings.SplitSeq(os.Getenv("GRASP_DISABLE_NATIVE_COMPACTION"), ",") {
		if v := strings.TrimSpace(name); v == "*" || v != "" && v == p.Info().Name {
			return nil, false
		}
	}
	return c, true
}

// runCompact returns false only to the console, which owns its own transcript
// fallback. For a control frame only the platform may choose the fallback.
func (b *Bridge) runCompact(ctx context.Context, p provider.Session, item queuedPrompt, id string) bool {
	result := b.compactNative(ctx, p, item)
	if result.State == provider.CompactUnsupported && item.CompactGeneration == 0 {
		return false
	}
	b.Broadcast(eventEnvelope(map[string]any{"type": "context_command", "command": "/compact", "opId": id, "compaction": result}, id))
	stop := "end_turn"
	switch result.State {
	case provider.CompactCancelled:
		stop = "cancelled"
	case provider.CompactUnknown, provider.CompactFailed:
		stop = "failed"
	}
	done := provider.PromptDoneFrame(p.SessionID(), stop, result.Usage, result.UsagePartial || stop != "end_turn")
	done["opId"] = id
	b.Broadcast(eventEnvelope(done, id))
	return true
}

func (b *Bridge) compactNative(ctx context.Context, p provider.Session, item queuedPrompt) provider.Compaction {
	b.mu.Lock()
	match := b.sess == p && (item.CompactGeneration == 0 || item.CompactGeneration == b.agentGeneration)
	history := b.sessHistory
	b.mu.Unlock()
	if ctx.Err() != nil {
		return provider.Compaction{State: provider.CompactCancelled}
	}
	c, ok := nativeCompactor(p)
	if !match || !history && item.CompactGeneration != 0 {
		return provider.Compaction{State: provider.CompactUnsupported}
	}
	if !history {
		return provider.Compaction{State: provider.CompactSkipped}
	}
	if !ok {
		return provider.Compaction{State: provider.CompactUnsupported}
	}
	// There are no visible assistant tokens during a summary. Enforce the
	// turn budget but never invoke the stalled-prompt continuation.
	_, limit := b.turnLimits(item)
	if limit <= 0 {
		limit = 10 * time.Minute
	}
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	return c.Compact(ctx)
}
