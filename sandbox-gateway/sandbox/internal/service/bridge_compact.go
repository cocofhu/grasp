package service

import (
	"context"
	"log"
	"os"
	"strings"
	"time"

	"backend/internal/provider"
)

// Compact enqueues a control operation. Neither the action nor the text of a
// normal chat frame can opt in to this path.
func (b *Bridge) Compact(id, generation string) error {
	return b.enqueuePrompt(queuedPrompt{Text: "/compact", Action: "compact", OpID: id, CompactGeneration: generation})
}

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
// fallback. For a control frame only the Solo service may choose the fallback.
func (b *Bridge) runCompact(ctx context.Context, p provider.Session, item queuedPrompt, id string) bool {
	result, seen := b.compactResults[id]
	if !seen {
		started := time.Now()
		result = b.compactNative(ctx, p, item)
		if result.State == provider.CompactUnsupported && item.CompactGeneration == "" {
			return false
		}
		if b.compactResults == nil {
			b.compactResults = map[string]provider.Compaction{}
		}
		b.compactResults[id] = result
		log.Printf("compact oid=%s tool=%s state=%s duration=%s", id, p.Info().Name, result.State, time.Since(started))
	}
	if seen {
		result.Usage = nil
	}
	b.Broadcast(eventEnvelope(map[string]any{"type": "context_command", "command": "/compact", "opId": id, "compaction": result}, id))
	stop := "end_turn"
	switch result.State {
	case provider.CompactCancelled:
		stop = "cancelled"
	case provider.CompactUnknown, provider.CompactFailed:
		stop = "failed"
	}
	done := provider.PromptDoneFrame(p.SessionID(), stop, result.Usage, stop != "end_turn")
	done["opId"] = id
	b.Broadcast(eventEnvelope(done, id))
	return true
}

func (b *Bridge) compactNative(ctx context.Context, p provider.Session, item queuedPrompt) provider.Compaction {
	b.mu.Lock()
	match := b.sess == p && (item.CompactGeneration == "" || item.CompactGeneration == b.compactGeneration)
	history := b.sessHistory
	b.mu.Unlock()
	if ctx.Err() != nil {
		return provider.Compaction{State: provider.CompactCancelled}
	}
	c, ok := nativeCompactor(p)
	if !match || !ok || !history && item.CompactGeneration != "" {
		return provider.Compaction{State: provider.CompactUnsupported}
	}
	if !history {
		return provider.Compaction{State: provider.CompactSkipped}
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
