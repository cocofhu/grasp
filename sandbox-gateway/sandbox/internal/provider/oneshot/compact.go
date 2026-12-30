package oneshot

import (
	"context"
	"errors"

	"backend/internal/provider"
)

// Compact deliberately bypasses Prompt's fresh-session recovery and retries.
// Resending a command after a lost result could compact the thread twice.
func (e *engine) Compact(ctx context.Context) provider.Compaction {
	if !e.Capabilities().Compact {
		return provider.Compaction{State: provider.CompactUnsupported}
	}
	sid := e.SessionID()
	if sid == provider.SessionPending {
		return provider.Compaction{State: provider.CompactSkipped}
	}
	if ctx.Err() != nil {
		return provider.Compaction{State: provider.CompactCancelled}
	}
	out, err := e.runOnce(ctx, "/compact", sid, true)
	res := provider.Compaction{State: provider.CompactUnknown}
	switch {
	case errors.Is(err, context.Canceled) || ctx.Err() != nil || out.stopReason == "cancelled":
		res.State = provider.CompactCancelled
	case err != nil || out.stopReason != "end_turn" || len(out.diagnostics) > 0:
		res.State = provider.CompactFailed
	case out.terminal && out.newSessionID == sid && out.compaction != nil:
		res = *out.compaction
	}
	res.Usage, res.UsagePartial = out.usage, out.usagePartial
	return res
}
