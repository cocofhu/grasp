package chatsession

import (
	"context"
	"errors"
	"slices"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/cocofhu/grasp/internal/database"
	"github.com/cocofhu/grasp/internal/models"
)

// WorkflowTurns owns the durable queue and result receipts for workflow chat.
type WorkflowTurns struct {
	db database.Handle
}

// WorkflowReceipt is the record exposed by the workflow queue's store.
type WorkflowReceipt models.WorkflowTurn

func (t WorkflowReceipt) Scope() models.WorkflowTurnScope {
	return models.WorkflowTurn(t).Scope()
}

func NewWorkflowTurns(db *gorm.DB) *WorkflowTurns {
	return &WorkflowTurns{db: database.NewHandle(db)}
}

// DeleteForRuns removes the run-scoped receipts inside the caller's transaction.
func (s *WorkflowTurns) DeleteForRuns(ctx context.Context, runIDs []string) error {
	return s.db.For(ctx).Where("run_id IN ?", runIDs).Delete(&models.WorkflowTurn{}).Error
}

// Accept stores the request before the session's pump can see it. A duplicate
// request keeps the original input and its place in the queue.
func (s *WorkflowTurns) Accept(ctx context.Context, receipt WorkflowReceipt) (bool, error) {
	turn := models.WorkflowTurn(receipt)
	turn.Status = models.WorkflowTurnQueued
	accepted := false
	err := s.db.For(ctx).Transaction(func(tx *gorm.DB) error {
		var tail int
		if err := tx.Model(&models.WorkflowTurn{}).Where("session_id = ? AND status IN ?", turn.SessionID,
			[]models.WorkflowTurnStatus{models.WorkflowTurnQueued, models.WorkflowTurnSteering}).
			Select("COALESCE(MAX(position), -1)").Scan(&tail).Error; err != nil {
			return err
		}
		turn.Position = tail + 1
		result := tx.Clauses(clause.OnConflict{
			Columns: []clause.Column{{Name: "id"}}, DoNothing: true,
		}).Create(&turn)
		accepted = result.RowsAffected != 0
		return result.Error
	})
	return accepted && err == nil, err
}

func (s *WorkflowTurns) Find(ctx context.Context, sessionID, id string) (*WorkflowReceipt, error) {
	var row models.WorkflowTurn
	err := s.db.For(ctx).Take(&row, "id = ? AND session_id = ?", id, sessionID).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return (*WorkflowReceipt)(&row), nil
}

func (s *WorkflowTurns) Unfinished(ctx context.Context) ([]WorkflowReceipt, error) {
	var rows []models.WorkflowTurn
	err := s.db.For(ctx).Where("status IN ?", []models.WorkflowTurnStatus{
		models.WorkflowTurnQueued, models.WorkflowTurnSteering, models.WorkflowTurnPreparing, models.WorkflowTurnRunning,
	}).Order("session_id, position, created_at, id").Find(&rows).Error
	if err != nil {
		return nil, err
	}
	out := make([]WorkflowReceipt, len(rows))
	for i, row := range rows {
		out[i] = WorkflowReceipt(row)
	}
	return out, nil
}

func (s *WorkflowTurns) HasUnfinished(ctx context.Context, sessionID string) (bool, error) {
	var count int64
	err := s.db.For(ctx).Model(&models.WorkflowTurn{}).Where("session_id = ? AND status IN ?", sessionID, []models.WorkflowTurnStatus{
		models.WorkflowTurnQueued, models.WorkflowTurnSteering, models.WorkflowTurnPreparing, models.WorkflowTurnRunning,
	}).Count(&count).Error
	return count != 0, err
}

func (s *WorkflowTurns) HasOtherVisit(ctx context.Context, sessionID string, stateRunID uint) (bool, error) {
	var count int64
	err := s.db.For(ctx).Model(&models.WorkflowTurn{}).
		Where("session_id = ? AND state_run_id <> ? AND status IN ?", sessionID, stateRunID, []models.WorkflowTurnStatus{
			models.WorkflowTurnQueued, models.WorkflowTurnSteering, models.WorkflowTurnPreparing, models.WorkflowTurnRunning,
		}).Count(&count).Error
	return count != 0, err
}

// Claim reserves the worker while the sandbox and model are prepared.
// No Agent invocation or execution time is implied by this state.
func (s *WorkflowTurns) Claim(ctx context.Context, sessionID string, scope models.WorkflowTurnScope) (bool, error) {
	result := s.db.For(ctx).Model(&models.WorkflowTurn{}).
		Where("session_id = ? AND id = ? AND run_id = ? AND state_run_id = ? AND node_id = ? AND status = ?",
			sessionID, scope.TurnID, scope.RunID, scope.StateRunID, scope.NodeID, models.WorkflowTurnQueued).
		Updates(map[string]any{"status": models.WorkflowTurnPreparing, "active_session": sessionID})
	return result.RowsAffected != 0, result.Error
}

// FailUndispatched retires only a reservation the worker could have made.
// A different visit, a concurrent claim, steering or a terminal result wins.
func (s *WorkflowTurns) FailUndispatched(ctx context.Context, sessionID string, scope models.WorkflowTurnScope, message string, allowed ...models.WorkflowTurnStatus) error {
	return s.settle(ctx, sessionID, scope.TurnID, models.WorkflowTurnFailed, models.WorkflowTurnResult{Error: message}, func(row *models.WorkflowTurn) bool {
		return row.Scope() == scope && slices.Contains(allowed, row.Status)
	})
}

// Start persists the Agent dispatch boundary. A worker with no preparation
// may start directly from the queue. No running turn can be started twice.
func (s *WorkflowTurns) Start(ctx context.Context, sessionID, id string) (bool, error) {
	result := s.db.For(ctx).Model(&models.WorkflowTurn{}).
		Where("id = ? AND session_id = ? AND status IN ?", id, sessionID,
			[]models.WorkflowTurnStatus{models.WorkflowTurnPreparing, models.WorkflowTurnQueued}).
		Updates(map[string]any{"status": models.WorkflowTurnRunning, "active_session": sessionID})
	return result.RowsAffected != 0, result.Error
}

// BeginSteer records delivery before it leaves the platform. An interrupted
// process must settle this request rather than send the input a second time.
func (s *WorkflowTurns) BeginSteer(ctx context.Context, sessionID, id string) (bool, error) {
	result := s.db.For(ctx).Model(&models.WorkflowTurn{}).
		Where("id = ? AND session_id = ? AND status = ?", id, sessionID, models.WorkflowTurnQueued).
		Update("status", models.WorkflowTurnSteering)
	return result.RowsAffected != 0, result.Error
}

func (s *WorkflowTurns) ReleaseSteer(ctx context.Context, sessionID, id string) error {
	return s.db.For(ctx).Model(&models.WorkflowTurn{}).
		Where("id = ? AND session_id = ? AND status = ?", id, sessionID, models.WorkflowTurnSteering).
		Update("status", models.WorkflowTurnQueued).Error
}

// Transcript only reads the lightweight identifiers needed to group dialogue.
func (s *WorkflowTurns) Transcript(ctx context.Context, runID, sessionID string) ([]models.WorkflowTurnScope, error) {
	var scopes []models.WorkflowTurnScope
	err := s.db.For(ctx).Model(&models.WorkflowTurn{}).
		Select("run_id, state_run_id, node_id, id AS turn_id").
		Where("run_id = ? AND session_id = ?", runID, sessionID).
		Order("state_run_id, created_at, id").Scan(&scopes).Error
	return scopes, err
}

// ActiveScope returns the receipt that authorizes the current Agent's writes.
func (s *WorkflowTurns) ActiveScope(ctx context.Context, runID string) (models.WorkflowTurnScope, bool, error) {
	var row models.WorkflowTurn
	err := s.db.For(ctx).Omit("Payload", "Result").
		Take(&row, "run_id = ? AND status = ?", runID, models.WorkflowTurnRunning).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return models.WorkflowTurnScope{}, false, nil
	}
	if err != nil {
		return models.WorkflowTurnScope{}, false, err
	}
	return row.Scope(), true, nil
}

// ActivePayload also serves tool discovery during model preparation.
// Artifact writes still require a running turn in ActiveScope.
func (s *WorkflowTurns) ActivePayload(ctx context.Context, runID string) ([]byte, error) {
	var row models.WorkflowTurn
	err := s.db.For(ctx).Select("payload").Take(&row, "run_id = ? AND status IN ?", runID,
		[]models.WorkflowTurnStatus{models.WorkflowTurnPreparing, models.WorkflowTurnRunning}).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return row.Payload, err
}

// RequestStop records the user's decision before cancelling the named turn.
// Keep UpdatedAt intact because it is also the running turn's budget origin.
func (s *WorkflowTurns) RequestStop(ctx context.Context, sessionID, id string) error {
	return s.db.For(ctx).Model(&models.WorkflowTurn{}).
		Where("session_id = ? AND id = ? AND status IN ?", sessionID, id, []models.WorkflowTurnStatus{
			models.WorkflowTurnQueued, models.WorkflowTurnPreparing, models.WorkflowTurnRunning,
		}).Select("result").UpdateColumns(models.WorkflowTurn{Result: &models.WorkflowTurnResult{UserStopped: true}}).Error
}

// Settle keeps the first result. A late completion cannot replace a cancelled
// delivery and a retry cannot replace the result of the original request.
func (s *WorkflowTurns) Settle(ctx context.Context, sessionID, id string, status models.WorkflowTurnStatus, outcome models.WorkflowTurnResult) error {
	return s.settle(ctx, sessionID, id, status, outcome, nil)
}

func (s *WorkflowTurns) settle(ctx context.Context, sessionID, id string, status models.WorkflowTurnStatus, outcome models.WorkflowTurnResult, undispatched func(*models.WorkflowTurn) bool) error {
	if !status.Terminal() {
		return errors.New("workflow turn result is not terminal")
	}
	db := s.db.For(ctx)
	for {
		var row models.WorkflowTurn
		read := db.Select("id", "run_id", "node_id", "state_run_id", "status", "updated_at", "result").Where("session_id = ? AND id = ?", sessionID, id).Find(&row)
		if read.Error != nil || read.RowsAffected == 0 || row.Status.Terminal() {
			return read.Error
		}
		if undispatched != nil && !undispatched(&row) {
			return nil
		}
		// Start is the only transition into running. Capture its timestamp
		// before the terminal update replaces it. A queued or joined message
		// never owned the worker and has no execution interval.
		outcome.UserStopped = row.Result != nil && row.Result.UserStopped
		outcome.NotDispatched = undispatched != nil || row.Status == models.WorkflowTurnPreparing && status != models.WorkflowTurnSucceeded
		outcome.StartedAt = time.Time{}
		if row.Status == models.WorkflowTurnRunning && !outcome.NotDispatched {
			outcome.StartedAt = row.UpdatedAt
		}
		saved := db.Model(&models.WorkflowTurn{}).
			Where("id = ? AND session_id = ? AND status = ?", id, sessionID, row.Status).
			Select("status", "active_session", "payload", "result").
			Updates(models.WorkflowTurn{Status: status, Result: &outcome})
		if saved.Error != nil || saved.RowsAffected != 0 {
			return saved.Error
		}
		// The worker claimed the request or another caller settled it.
	}
}

// DropPending preserves the receipts of inputs removed without dispatching.
func (s *WorkflowTurns) DropPending(ctx context.Context, sessionID string, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	return s.db.For(ctx).Model(&models.WorkflowTurn{}).
		Where("session_id = ? AND id IN ? AND status = ?", sessionID, ids, models.WorkflowTurnQueued).
		Select("status", "payload").Updates(models.WorkflowTurn{Status: models.WorkflowTurnStopped}).Error
}

func (s *WorkflowTurns) DropQueuedSession(ctx context.Context, sessionID string) error {
	return s.db.For(ctx).Model(&models.WorkflowTurn{}).
		Where("session_id = ? AND status = ?", sessionID, models.WorkflowTurnQueued).
		Select("status", "payload").Updates(models.WorkflowTurn{Status: models.WorkflowTurnStopped}).Error
}

func (s *WorkflowTurns) Reorder(ctx context.Context, sessionID string, ids []string) error {
	return s.db.For(ctx).Transaction(func(tx *gorm.DB) error {
		for i, id := range ids {
			if err := tx.Model(&models.WorkflowTurn{}).
				Where("session_id = ? AND id = ? AND status = ?", sessionID, id, models.WorkflowTurnQueued).
				Update("position", i).Error; err != nil {
				return err
			}
		}
		return nil
	})
}
