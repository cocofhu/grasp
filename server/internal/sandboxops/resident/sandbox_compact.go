package resident

import (
	"context"
	"time"

	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
)

// CompactSolo shares the resident lock, turn cancellation and usage ledger.
// A lost socket or control-plane restart is reconciled by reading the original
// operation, never by dispatching the command again.
func (s *Service) CompactSolo(ctx context.Context, id uint, threadID, opID string, replayOnly bool) (*sandbox.ChatResult, bool, error) {
	var result *sandbox.ChatResult
	var attempted bool
	var runErr error
	_, _, err := s.runSoloChat(ctx, id, 0, nil, soloClaim{threadID: threadID, replay: replayOnly}, func(ctx context.Context, live *liveSandbox) (*sandbox.ChatResult, error) {
		// The account manager may call a normal chat closure twice on refresh.
		if attempted {
			return result, runErr
		}
		if replayOnly {
			attempted = true
			reader := sandbox.NewEventLogReader(live.sb.Host, live.sb.Port, live.sb.Password)
			result, runErr = live.acp.RecoverWorkflowTurn(ctx, opID, reader, nil)
		} else {
			result, attempted, runErr = live.acp.Compact(ctx, opID)
		}
		return result, runErr
	})
	if !replayOnly && attempted && ctx.Err() == nil && (result == nil || result.Interrupted || result.StopReason == sandbox.ACPStopUnset) {
		recovery, cancel := context.WithTimeout(ctx, 10*time.Minute)
		defer cancel()
		recovered, _, recoverErr := s.CompactSolo(recovery, id, threadID, opID, true)
		if recovered != nil {
			return recovered, true, recoverErr
		}
	}
	return result, attempted, err
}
