package session

import (
	"context"
	"encoding/json"
	"time"

	"github.com/cocofhu/grasp/internal/models"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
	"github.com/cocofhu/grasp/internal/solo"
	soloapi "github.com/cocofhu/grasp/internal/solo/api"
)

type soloCompactor interface {
	CompactSolo(context.Context, uint, string, string, bool) (*sandbox.ChatResult, bool, error)
}

func (c *soloChat) compact(ctx context.Context, turn *soloTurn, started time.Time) error {
	row, dispatch, err := c.svc.BeginCompaction(ctx, c.id, soloapi.ContextChange{TurnID: turn.ID, Text: turn.Text}, started)
	if err != nil || !dispatch {
		return err
	}
	c.publish("compaction", map[string]any{"userMsgId": turn.ID})
	// Persist outcomes even on user cancellation, before releasing the FIFO.
	return c.svc.FinishCompaction(c.id, turn.ID, c.svc.compactResult(ctx, row, turn.ID, false))
}

func (s *SoloService) compactResult(ctx context.Context, row *models.SoloSession, id string, replay bool) solo.Compaction {
	tool, ok := s.sbx.(soloCompactor)
	if !ok || row.SandboxID == 0 || !replay && (row.ContextResetPending != "" || row.NeedsPreamble || row.ModelContextPending ||
		row.ResumeContextPending || row.SessionContextPending || chatModelID(row) != appliedChatModelID(row) ||
		chatConfigurationID(row) != appliedChatConfigurationID(row) || row.CurrentReasoningEffort != row.AppliedReasoningEffort || row.CurrentServiceTier != row.AppliedServiceTier) {
		if replay {
			return solo.Compaction{State: solo.CompactUnknown}
		}
		return solo.Compaction{State: solo.CompactUnsupported}
	}
	result, sent, err := tool.CompactSolo(ctx, row.SandboxID, row.ID, id, replay)
	if result != nil {
		if ev, ok := compactEvidence(id, result.RawEvents); ok {
			return ev
		}
	}
	if !replay && !sent {
		if ctx.Err() != nil {
			return solo.Compaction{State: solo.CompactCancelled}
		}
		if err != nil {
			return solo.Compaction{State: solo.CompactFailed}
		}
		return solo.Compaction{State: solo.CompactUnsupported}
	}
	// Losing a receipt does not mean that the tool declined the operation.
	return solo.Compaction{State: solo.CompactUnknown}
}

const contextCommandEvent = "context_command"

func compactEvidence(id string, events []json.RawMessage) (solo.Compaction, bool) {
	for _, raw := range events {
		var e struct {
			Type    string          `json:"type"`
			Command string          `json:"command"`
			OpID    string          `json:"opId"`
			Result  solo.Compaction `json:"compaction"`
		}
		if json.Unmarshal(raw, &e) != nil || e.Type != contextCommandEvent || e.OpID != id || e.Command != "/compact" {
			continue
		}
		if e.Result.NativeOutcome() {
			return e.Result, true
		}
	}
	return solo.Compaction{}, false
}

// A process restart may have lost a result between dispatch and commit.
// Reattach to that exact operation only. Never re-enqueue a stored marker.
func (s *SoloService) settleSoloTurn(sessionID, turnID string) (bool, error) {
	running, err := s.RunningCompaction(sessionID, turnID)
	if err != nil {
		return false, err
	}
	if !running {
		return s.SettleInterruptedTurn(sessionID, turnID)
	}
	row, err := s.Load(sessionID)
	if err != nil {
		return false, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	return true, s.FinishCompaction(sessionID, turnID, s.compactResult(ctx, row, turnID, true))
}
