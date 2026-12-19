package resident

import (
	"context"

	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
	ledgerapi "github.com/cocofhu/grasp/internal/tokenledger/api"
	"github.com/cocofhu/grasp/internal/tokenledger/api/usageinput"
)

// recordTurnUsage ledgers one ACP turn of a platform sandbox chat (Conversation,
// preview visitors). The operation id keeps replays and Codex login
// retries to one report each; a turn without one is still recorded once.
// Failed and stopped turns consumed tokens too.
func recordTurnUsage(ctx context.Context, ledger ledgerapi.Writer, e ledgerapi.Entry, result *sandbox.ChatResult, err error) {
	if result == nil {
		return
	}
	e.ID, e.At = result.OpID, result.EndedAt
	// Only an identified operation can later be replaced by its final report.
	e.Partial = result.OpID != "" && (result.StopReason == sandbox.ACPStopUnset || result.UsagePartial)
	e.Status = ledgerapi.Status(result.UsageStatus(err))
	e.Usage, e.ByModel = usageinput.Measurements(result.Usage, result.UsageByModel)
	if ledger != nil {
		ledger.Record(ctx, e)
	}
	if result.Usage != nil {
		result.Usage.LedgerRecorded = true
	}
}

// Usage is attributed to a conversation even when several share a project.
func sandboxChatUsage(sessionID string, sandboxID uint) ledgerapi.Entry {
	return ledgerapi.Entry{Source: ledgerapi.SourceConversation, Phase: ledgerapi.PhaseChat, SessionID: sessionID, SandboxID: sandboxID}
}
