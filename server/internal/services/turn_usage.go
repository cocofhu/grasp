package services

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

// sandboxChatUsage is the ledger owner of a chat in a Solo sandbox. Usage is
// keyed by thread ids and name snapshots, never by live rows, so it survives
// deleting the Solo session.
func sandboxChatUsage(row *models.Sandbox) ledgerapi.Entry {
	return ledgerapi.Entry{Source: ledgerapi.SourceSolo, Phase: ledgerapi.PhaseChat, ThreadID: row.ThreadID, SandboxID: row.ID}
}

// previewGuestUsage attributes an isolated preview visitor's turn to the owner
// of the shared preview: the Solo session, or the workflow node like the
// node's own visitor lanes.
func previewGuestUsage(row *models.Sandbox, runID, nodeID string) ledgerapi.Entry {
	if row.Purpose == models.SandboxPurposeSolo {
		return sandboxChatUsage(row)
	}
	return ledgerapi.Entry{
		Source: ledgerapi.SourceWorkflow, Phase: ledgerapi.PhaseInteractive,
		RunID: runID, NodeID: nodeID, SandboxID: row.ID,
	}
}
