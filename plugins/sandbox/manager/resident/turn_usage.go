package resident

import (
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	"github.com/cocofhu/grasp/plugins/identity/usage/api/tokens"
	"github.com/cocofhu/grasp/plugins/identity/usage/api/usageinput"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
)

// A live attempt and its recovered result share the ACP operation ID, even
// when a different worker observes the final measurement.
func turnUsage(row conversationapi.ChatBinding, result *gateway.ChatResult, err error) usageinput.Report {
	return usageinput.Report{
		ID: result.OpID, At: result.EndedAt,
		Partial: result.OpID != "" && (result.StopReason == gateway.ACPStopUnset || result.UsagePartial),
		Source:  tokens.TokenLedgerSourceConversation, Phase: tokens.TokenLedgerPhaseChat, Status: result.UsageStatus(err),
		SessionID: row.ID, SandboxID: row.SandboxID,
		Usage: result.Usage, ByModel: result.UsageByModel,
	}
}
