package soloflow

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"

	"github.com/rs/zerolog/log"
	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/chatsession"
	"github.com/cocofhu/grasp/internal/models"
)

var errAcceptanceUnknown = errors.New("workflow queue commit could not be verified")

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
		if err != nil {
			// COMMIT can succeed even when its acknowledgement is lost. The
			// queue lock still protects this slot, so complete admission in place.
			saved, readErr := turns.Find(context.Background(), sessionID, q.ID)
			if readErr != nil {
				return errors.Join(errAcceptanceUnknown, err, readErr)
			}
			if saved == nil {
				return err
			}
			if saved.Scope() != *scope || saved.Status != models.WorkflowTurnQueued {
				return ErrWorkflowTurnAccepted
			}
			if !bytes.Equal(saved.Payload, payload) {
				return errors.Join(errAcceptanceUnknown, err)
			}
			return nil
		}
		if !accepted {
			return ErrWorkflowTurnAccepted
		}
		return nil
	}
	cfg.Drop = func(items []*Turn, reason chatsession.DropReason) error {
		if reason == chatsession.DropWithdrawal {
			return turns.WithdrawPending(context.Background(), sessionID, items[0].ID)
		}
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

func steerWorkflowTurn(ctx context.Context, hooks QueueHooks, sessionID string, active, q *Turn, deliver func() chatsession.SteerResult) chatsession.SteerResult {
	if active.Workflow == nil || q.Workflow == nil || active.Workflow.StateRunID != q.Workflow.StateRunID {
		return chatsession.SteerDeferred
	}
	store := hooks.Workflow
	ctx = context.WithoutCancel(ctx)
	claim := rand.Text()
	started, err := store.BeginSteer(ctx, sessionID, q.ID, claim)
	if err == nil && !started {
		return chatsession.SteerDeferred
	}
	outcome := chatsession.SteerDeferred
	if err == nil {
		outcome = deliver()
	}
	if outcome != chatsession.SteerJoined {
		if releaseErr := store.ReleaseSteer(ctx, sessionID, q.ID, claim); releaseErr != nil {
			hooks.DeferSteer(sessionID, q.ID, SteerRecovery{ReleaseClaim: claim})
			log.Error().Err(errors.Join(err, releaseErr)).Str("turn", q.ID).Msg("defer undelivered workflow turn")
		}
		return outcome
	}
	if err := store.Settle(ctx, sessionID, q.ID, models.WorkflowTurnJoined, models.WorkflowTurnResult{JoinedTurnID: active.ID}); err != nil {
		// Keep the target for online retry even while all writes fail.
		rememberErr := store.RememberJoin(ctx, sessionID, q.ID, active.ID)
		hooks.DeferSteer(sessionID, q.ID, SteerRecovery{JoinedTo: active.ID})
		log.Error().Err(errors.Join(err, rememberErr)).Str("turn", q.ID).Msg("defer joined workflow turn")
	}
	return chatsession.SteerJoined
}
