package soloflow

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/rs/zerolog/log"
	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/chatsession"
	"github.com/cocofhu/grasp/internal/models"
)

var ErrWorkflowTurnAccepted = errors.New("workflow turn has already been accepted")

// WorkflowTurnDeletion binds the session receipt store to a run removal transaction.
func WorkflowTurnDeletion(db *gorm.DB) func(context.Context, []string) error {
	return chatsession.NewWorkflowTurns(db).DeleteForRuns
}

// WorkflowArtifactScope resolves the turn that is currently authorized to
// write to the run's MCP artifact store.
func WorkflowArtifactScope(db *gorm.DB) func(context.Context, string) (models.WorkflowTurnScope, bool, error) {
	return chatsession.NewWorkflowTurns(db).ActiveScope
}

// WorkflowCompletionIntent binds corrections to the active receipt.
func WorkflowCompletionIntent(db *gorm.DB) func(context.Context, models.WorkflowTurnScope, string) error {
	return chatsession.NewWorkflowTurns(db).ExpectCompletion
}

// WorkflowCompletionPermission resolves the persisted permission of the
// current delivery, including requests accepted by a different process.
func WorkflowCompletionPermission(db *gorm.DB) func(context.Context, string) (bool, bool, error) {
	turns := chatsession.NewWorkflowTurns(db)
	return func(ctx context.Context, runID string) (allowed, active bool, err error) {
		payload, err := turns.ActivePayload(ctx, runID)
		if err != nil || payload == nil {
			return false, false, err
		}
		var q Turn
		if err := json.Unmarshal(payload, &q); err != nil {
			return false, true, err
		}
		return q.AllowCompletion, true, nil
	}
}

func bindWorkflowQueue(sessionID string, turns *chatsession.WorkflowTurns, cfg *chatsession.Config[*Turn]) {
	cfg.Persist = nil
	cfg.Accept = func(q *Turn) error {
		scope := q.Workflow
		if scope == nil || scope.TurnID != q.ID {
			return errors.New("workflow turn is missing its delivery scope")
		}
		payload, err := json.Marshal(q)
		if err != nil {
			return err
		}
		accepted, err := turns.Accept(context.Background(), chatsession.WorkflowReceipt{
			ID: q.ID, SessionID: sessionID, RunID: scope.RunID, StateRunID: scope.StateRunID,
			NodeID: scope.NodeID, Payload: payload,
		})
		if err == nil && !accepted {
			return ErrWorkflowTurnAccepted
		}
		return err
	}
	cfg.Drop = func(items []*Turn) error {
		return turns.DropPending(context.Background(), sessionID, workflowTurnIDs(items))
	}
	cfg.Order = func(items []*Turn) error {
		return turns.Reorder(context.Background(), sessionID, workflowTurnIDs(items))
	}
}

func workflowTurnIDs(items []*Turn) []string {
	ids := make([]string, len(items))
	for i, q := range items {
		ids[i] = q.ID
	}
	return ids
}

func steerWorkflowTurn(ctx context.Context, store *chatsession.WorkflowTurns, sessionID string, active, q *Turn, deliver func() chatsession.SteerResult) chatsession.SteerResult {
	if active.Workflow == nil || q.Workflow == nil || active.Workflow.StateRunID != q.Workflow.StateRunID {
		return chatsession.SteerDeferred
	}
	ctx = context.WithoutCancel(ctx)
	started, err := store.BeginSteer(ctx, sessionID, q.ID)
	if err != nil || !started {
		return chatsession.SteerDeferred
	}
	if outcome := deliver(); outcome != chatsession.SteerJoined {
		if err := store.ReleaseSteer(ctx, sessionID, q.ID); err == nil {
			return outcome
		}
		// Keep the durable delivery claim after a storage failure. Recovery
		// can settle it, but must not send the same input a second time.
		return chatsession.SteerJoined
	}
	if err := store.Settle(ctx, sessionID, q.ID, models.WorkflowTurnJoined, models.WorkflowTurnResult{JoinedTurnID: active.ID}); err != nil {
		log.Error().Err(err).Str("turn", q.ID).Msg("save joined workflow turn")
	}
	return chatsession.SteerJoined
}
