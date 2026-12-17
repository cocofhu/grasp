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

var errMissingRunFilter = errors.New("workflow dispatch requires an owning run filter")

// WorkflowTurns owns the durable queue and result receipts for workflow chat.
type WorkflowTurns struct {
	db               database.Handle
	dispatchableRuns func(context.Context, database.Handle, string) *gorm.DB
}

// WorkflowReceipt is the record exposed by the workflow queue's store.
type WorkflowReceipt models.WorkflowTurn

func (t WorkflowReceipt) Scope() models.WorkflowTurnScope {
	return models.WorkflowTurn(t).Scope()
}

func NewWorkflowTurns(db *gorm.DB) *WorkflowTurns {
	return &WorkflowTurns{db: database.NewHandle(db)}
}

// WithRunFilter guards worker transitions with the owning run's eligibility.
// The receipt store itself does not own the run table.
func (s WorkflowTurns) WithRunFilter(filter func(context.Context, database.Handle, string) *gorm.DB) *WorkflowTurns {
	s.dispatchableRuns = filter
	return &s
}

// CanDispatch checks the same run predicate without claiming a receipt.
func (s *WorkflowTurns) CanDispatch(ctx context.Context, sessionID, runID string) (bool, error) {
	if s.dispatchableRuns == nil {
		return false, errMissingRunFilter
	}
	var count int64
	err := s.dispatchableRuns(ctx, s.db, sessionID).Where("id = ?", runID).Count(&count).Error
	return count != 0, err
}

// Check the run in the same statement as the claim, including retries
// after an ambiguous response. The correlated lookup uses the run's key.
func (s *WorkflowTurns) guardDispatch(ctx context.Context, sessionID string, query *gorm.DB) *gorm.DB {
	if s.dispatchableRuns == nil {
		_ = query.AddError(errMissingRunFilter)
		return query
	}
	eligible := s.dispatchableRuns(ctx, s.db, sessionID).Where("id = ?", clause.Column{Table: "workflow_turns", Name: "run_id"})
	return query.Where("EXISTS (?)", eligible)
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

// CanSupplement serializes a new input with settlement and user stop. The
// run transaction already holds the writer lock on SQLite.
func (s *WorkflowTurns) CanSupplement(ctx context.Context, sessionID string, target models.WorkflowTurnScope) (bool, error) {
	var row models.WorkflowTurn
	err := s.db.For(ctx).Clauses(clause.Locking{Strength: "UPDATE"}).
		Select("status", "result").
		Take(&row, "id = ? AND session_id = ? AND run_id = ? AND state_run_id = ? AND node_id = ?",
			target.TurnID, sessionID, target.RunID, target.StateRunID, target.NodeID).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return false, nil
	}
	if err != nil || row.Result != nil && row.Result.UserStopped {
		return false, err
	}
	return row.Status == models.WorkflowTurnQueued || row.Status == models.WorkflowTurnPreparing || row.Status == models.WorkflowTurnRunning, nil
}

func (s *WorkflowTurns) Statuses(ctx context.Context, sessionID, runID string, ids []string) ([]WorkflowReceipt, error) {
	var rows []WorkflowReceipt
	if len(ids) == 0 {
		return nil, nil
	}
	err := s.db.For(ctx).Model(&models.WorkflowTurn{}).
		Select("id", "session_id", "run_id", "state_run_id", "node_id", "status", "updated_at").
		Where("session_id = ? AND run_id = ? AND id IN ?", sessionID, runID, ids).Find(&rows).Error
	return rows, err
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
	return unfinishedWorkflowTurns(s.db.For(ctx))
}

func (s *WorkflowTurns) UnfinishedSession(ctx context.Context, id string) ([]WorkflowReceipt, error) {
	return unfinishedWorkflowTurns(s.db.For(ctx).Where("session_id = ?", id))
}

func unfinishedWorkflowTurns(db *gorm.DB) ([]WorkflowReceipt, error) {
	var rows []models.WorkflowTurn
	err := db.Where("status IN ?", []models.WorkflowTurnStatus{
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
	result := s.guardDispatch(ctx, sessionID, s.db.For(ctx).Model(&models.WorkflowTurn{})).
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
	result := s.guardDispatch(ctx, sessionID, s.db.For(ctx).Model(&models.WorkflowTurn{})).
		Where("id = ? AND session_id = ? AND status IN ?", id, sessionID,
			[]models.WorkflowTurnStatus{models.WorkflowTurnPreparing, models.WorkflowTurnQueued}).
		Updates(map[string]any{"status": models.WorkflowTurnRunning, "active_session": sessionID})
	return result.RowsAffected != 0, result.Error
}

// BeginSteer reserves an attempt before contacting the bridge. If the commit
// response is lost, the caller can release only its own unattempted delivery.
func (s *WorkflowTurns) BeginSteer(ctx context.Context, sessionID, id, claim string) (bool, error) {
	db := s.db.For(ctx)
	row, err := snapshotTurn(db, id)
	if err != nil || claim == "" || row.SessionID != sessionID || row.Status != models.WorkflowTurnQueued || row.Result != nil {
		return false, err
	}
	result := s.guardDispatch(ctx, sessionID, row.guard(db)).Select("status", "result").Updates(models.WorkflowTurn{
		Status: models.WorkflowTurnSteering, Result: &models.WorkflowTurnResult{SteerClaim: claim},
	})
	return result.RowsAffected != 0, result.Error
}

// ReleaseSteer is idempotent across an ambiguous commit. A later attempt,
// a confirmed join and a user stop all take precedence over this release.
func (s *WorkflowTurns) ReleaseSteer(ctx context.Context, sessionID, id, claim string) error {
	db := s.db.For(ctx)
	var err error
	for range 3 {
		err = releaseSteer(db, sessionID, id, claim)
		if err == nil {
			return nil
		}
	}
	return err
}

func releaseSteer(db *gorm.DB, sessionID, id, claim string) error {
	row, err := snapshotTurn(db, id)
	if err != nil || row.SessionID != sessionID || row.Status != models.WorkflowTurnSteering || row.Result == nil {
		return err
	}
	if claim == "" || row.Result.SteerClaim != claim || row.Result.UserStopped || row.Result.JoinedTurnID != "" {
		return nil
	}
	err = row.guard(db).Select("status", "result").Updates(models.WorkflowTurn{Status: models.WorkflowTurnQueued}).Error
	if err == nil || row.Result.NotDispatched {
		return err
	}
	// A failed transition may have committed. Save the negative delivery
	// evidence for restart only while this exact attempt still owns the row.
	row.Result.NotDispatched = true
	return errors.Join(err, row.guard(db).Select("result").UpdateColumns(models.WorkflowTurn{Result: row.Result}).Error)
}

// RememberJoin preserves positive delivery evidence if final settlement
// could not be saved. A claim alone must never be treated as delivery.
func (s *WorkflowTurns) RememberJoin(ctx context.Context, sessionID, id, activeID string) error {
	return s.db.For(ctx).Model(&models.WorkflowTurn{}).
		Where("session_id = ? AND id = ? AND status = ?", sessionID, id, models.WorkflowTurnSteering).
		Select("result").UpdateColumns(models.WorkflowTurn{Result: &models.WorkflowTurnResult{JoinedTurnID: activeID}}).Error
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

// result is a serialized column. Compare its exact previous value so a stop
// request or a revised completion cannot be overwritten by an earlier read.
type workflowSnapshot struct {
	models.WorkflowTurn
	Previous *string
}

func snapshotTurn(db *gorm.DB, id string) (workflowSnapshot, error) {
	var row workflowSnapshot
	err := db.Model(&models.WorkflowTurn{}).
		Select("id", "session_id", "run_id", "node_id", "state_run_id", "status", "updated_at", "result", "result AS previous").
		Where("id = ?", id).Take(&row).Error
	return row, err
}

func (row workflowSnapshot) guard(db *gorm.DB) *gorm.DB {
	q := db.Model(&models.WorkflowTurn{}).
		Where("id = ? AND session_id = ? AND status = ?", row.ID, row.SessionID, row.Status)
	if row.Previous == nil {
		return q.Where("result IS NULL")
	}
	return q.Where("result = ?", *row.Previous)
}

// RequestStop records the user's decision without changing the dispatch time.
func (s *WorkflowTurns) RequestStop(ctx context.Context, sessionID, id string) error {
	return s.updateActive(ctx, id, func(row *workflowSnapshot) error {
		if row.SessionID == sessionID && (row.Status == models.WorkflowTurnQueued || row.Status == models.WorkflowTurnPreparing || row.Status == models.WorkflowTurnRunning) {
			row.Result.UserStopped = true
		}
		return nil
	})
}

// ExpectCompletion pins the intended mark before writing its versioned artifact.
// A previous success must not authorize a transition after a failed correction.
func (s *WorkflowTurns) ExpectCompletion(ctx context.Context, scope models.WorkflowTurnScope, digest string) error {
	return s.updateActive(ctx, scope.TurnID, func(row *workflowSnapshot) error {
		if row.Status != models.WorkflowTurnRunning || row.Scope() != scope {
			return gorm.ErrRecordNotFound
		}
		row.Result.CompletionDigest = digest
		return nil
	})
}

func (s *WorkflowTurns) updateActive(ctx context.Context, id string, edit func(*workflowSnapshot) error) error {
	db := s.db.For(ctx)
	for {
		row, err := snapshotTurn(db, id)
		if err != nil {
			return err
		}
		if row.Result == nil {
			row.Result = &models.WorkflowTurnResult{}
		}
		before := *row.Result
		if err := edit(&row); err != nil {
			return err
		}
		if before.UserStopped == row.Result.UserStopped && before.CompletionDigest == row.Result.CompletionDigest {
			return nil
		}
		updated := row.guard(db).Select("result").UpdateColumns(models.WorkflowTurn{Result: row.Result})
		if updated.Error != nil || updated.RowsAffected > 0 {
			return updated.Error
		}
	}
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
	// A reply can already be saved when its receipt update loses the
	// connection. Retrying the conditional settlement never invokes an Agent.
	var err error
	for attempt := range 3 {
		if attempt > 0 {
			time.Sleep(time.Duration(attempt) * 25 * time.Millisecond)
		}
		err = s.trySettle(ctx, sessionID, id, status, outcome, undispatched)
		if err == nil || ctx.Err() != nil {
			return err
		}
	}
	return err
}

func (s *WorkflowTurns) trySettle(ctx context.Context, sessionID, id string, status models.WorkflowTurnStatus, outcome models.WorkflowTurnResult, undispatched func(*models.WorkflowTurn) bool) error {
	db := s.db.For(ctx)
	for {
		row, err := snapshotTurn(db, id)
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil
		}
		if err != nil || row.SessionID != sessionID || row.Status.Terminal() {
			return err
		}
		if undispatched != nil && !undispatched(&row.WorkflowTurn) {
			return nil
		}
		// Start is the only transition into running. Capture its timestamp
		// before the terminal update replaces it. A queued or joined message
		// never owned the worker and has no execution interval.
		if row.Result != nil {
			outcome.UserStopped = row.Result.UserStopped
			outcome.CompletionDigest = row.Result.CompletionDigest
		}
		// Queued and preparing inputs have not crossed Start. Steering can
		// bypass Start, so only a confirmed handback is safe to retry.
		outcome.NotDispatched = undispatched != nil || row.Status == models.WorkflowTurnQueued ||
			row.Status == models.WorkflowTurnPreparing || row.declinedSteer()
		outcome.StartedAt = time.Time{}
		if row.Status == models.WorkflowTurnRunning && !outcome.NotDispatched {
			outcome.StartedAt = row.UpdatedAt
		}
		saved := row.guard(db).
			Select("status", "active_session", "payload", "result").
			Updates(models.WorkflowTurn{Status: status, Result: &outcome})
		if saved.Error != nil || saved.RowsAffected != 0 {
			return saved.Error
		}
		// The worker claimed the request or another caller settled it.
	}
}

// WithdrawPending revokes the user's authorization in the same write that
// removes the payload. The transition gate excludes in-flight steering. A
// restored active turn can briefly appear in the queue before reattachment.
func (s *WorkflowTurns) WithdrawPending(ctx context.Context, sessionID, id string) error {
	db := s.db.For(ctx)
	row, err := snapshotTurn(db, id)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if row.SessionID != sessionID {
		return ErrNotFound
	}
	if row.Status != models.WorkflowTurnQueued && row.Status != models.WorkflowTurnSteering {
		return ErrRemoveActive
	}
	err = row.stopPending(db, DropWithdrawal)
	if err == nil || errors.Is(err, ErrRemoveActive) {
		return err
	}
	// A lost commit response must not leave an already withdrawn item
	// in the live queue. Only its exact terminal receipt proves success.
	current, readErr := s.Find(ctx, sessionID, id)
	if readErr != nil || current == nil || current.Status != models.WorkflowTurnStopped ||
		current.Result == nil || !current.Result.UserStopped || !current.Result.NotDispatched {
		return errors.Join(err, readErr)
	}
	return nil
}

// DropPending runs under the transition gate. The pending list can include
// a declined steer awaiting release, never an in-flight or joined input.
func (s *WorkflowTurns) DropPending(ctx context.Context, sessionID string, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	return s.dropPending(ctx, sessionID, ids)
}

func (s *WorkflowTurns) DropQueuedSession(ctx context.Context, sessionID string) error {
	return s.dropPending(ctx, sessionID, nil)
}

func (row workflowSnapshot) declinedSteer() bool {
	return row.Status == models.WorkflowTurnSteering && row.Result != nil && row.Result.NotDispatched && row.Result.JoinedTurnID == ""
}

// A live queue holds the transition gate. During disk-only cleanup the
// receipt itself must prove that the bridge declined a steering attempt.
func (s *WorkflowTurns) dropPending(ctx context.Context, sessionID string, liveIDs []string) error {
	return s.db.For(ctx).Transaction(func(tx *gorm.DB) error {
		q := tx.Model(&models.WorkflowTurn{}).
			Select("id", "session_id", "status", "result", "result AS previous").
			Where("session_id = ? AND status IN ?", sessionID, []models.WorkflowTurnStatus{models.WorkflowTurnQueued, models.WorkflowTurnSteering})
		if liveIDs != nil {
			q = q.Where("id IN ?", liveIDs)
		}
		var pending []workflowSnapshot
		if err := q.Find(&pending).Error; err != nil {
			return err
		}
		for _, row := range pending {
			if row.Status == models.WorkflowTurnSteering && liveIDs == nil && !row.declinedSteer() {
				continue
			}
			if err := row.stopPending(tx, DropCleanup); err != nil {
				return err
			}
		}
		return nil
	})
}

func (row workflowSnapshot) stopPending(tx *gorm.DB, reason DropReason) error {
	if row.Result == nil {
		row.Result = &models.WorkflowTurnResult{}
	}
	if row.Result.JoinedTurnID != "" {
		return ErrRemoveActive
	}
	if reason == DropWithdrawal {
		row.Result.UserStopped = true
	}
	row.Result.NotDispatched = true
	saved := row.guard(tx).Select("status", "payload", "result").Updates(models.WorkflowTurn{
		Status: models.WorkflowTurnStopped, Result: row.Result,
	})
	if saved.Error != nil {
		return saved.Error
	}
	if saved.RowsAffected == 0 {
		return ErrRemoveActive
	}
	return nil
}

func (s *WorkflowTurns) Reorder(ctx context.Context, sessionID string, ids []string) error {
	return s.db.For(ctx).Transaction(func(tx *gorm.DB) error {
		for i, id := range ids {
			if err := tx.Model(&models.WorkflowTurn{}).
				Where("session_id = ? AND id = ? AND status IN ?", sessionID, id, []models.WorkflowTurnStatus{models.WorkflowTurnQueued, models.WorkflowTurnSteering}).
				Update("position", i).Error; err != nil {
				return err
			}
		}
		return nil
	})
}
