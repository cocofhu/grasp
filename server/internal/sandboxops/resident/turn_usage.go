package resident

import (
	"context"

	"github.com/cocofhu/grasp/internal/models"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
	ledgerapi "github.com/cocofhu/grasp/internal/tokenledger/api"
	"github.com/cocofhu/grasp/internal/tokenledger/usageinput"
)

// recordTurnUsage ledgers one ACP turn of a platform sandbox chat (Solo,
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

// sandboxChatUsage attributes workflow turns to the run and personal turns
// to the Solo thread. The ledger retains the snapshot after session deletion.
func sandboxChatUsage(ctx context.Context, threadID string, sandboxID uint) ledgerapi.Entry {
	if scope := models.WorkflowTurnScopeFromContext(ctx); scope.RunID != "" && scope.TurnID != "" {
		// The ledger resolves the workflow and title from the frozen run ID.
		return ledgerapi.Entry{
			Source: ledgerapi.SourceWorkflow, Phase: ledgerapi.PhaseProduction,
			RunID: scope.RunID, NodeID: scope.NodeID, NodeType: string(models.NodeTypeAgent),
			ThreadID: threadID, SandboxID: sandboxID,
		}
	}
	return ledgerapi.Entry{Source: ledgerapi.SourceSolo, Phase: ledgerapi.PhaseChat, ThreadID: threadID, SandboxID: sandboxID}
}
