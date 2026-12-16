package store

import (
	"context"
	"errors"
	"reflect"
	"strings"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/database"
	"github.com/cocofhu/grasp/internal/models"
)

// SessionExecution owns changes to a session-run cursor and its visit.
type SessionExecution struct{ db database.Handle }

func NewSessionExecution(db *gorm.DB) *SessionExecution {
	return &SessionExecution{db: database.NewHandle(db)}
}

func (s *SessionExecution) Read(ctx context.Context, id string) (models.Run, models.StateRun, error) {
	return readSessionExecution(s.db.For(ctx), id)
}

func readSessionExecution(db *gorm.DB, id string) (models.Run, models.StateRun, error) {
	var run models.Run
	var visit models.StateRun
	if err := db.Take(&run, "id = ? AND execution_version = ?", id, models.RunExecutionSession).Error; err != nil {
		return run, visit, err
	}
	if run.SessionFlow == nil {
		return run, visit, errors.New("session run is missing its execution cursor")
	}
	if id := run.SessionFlow.VisitID; id != 0 {
		if err := db.Take(&visit, "id = ? AND run_id = ?", id, run.ID).Error; err != nil {
			return run, visit, err
		}
	}
	return run, visit, nil
}

// Edit serializes a pure state change with cancellation, replies and other
// drivers. The lock is acquired before any read, including on SQLite.
func (s *SessionExecution) Edit(ctx context.Context, id string, apply func(context.Context, *models.Run, *models.StateRun) (bool, error)) (models.Run, bool, error) {
	var run models.Run
	changed := false
	err := s.db.For(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&models.Run{}).Where("id = ? AND execution_version = ?", id, models.RunExecutionSession).
			UpdateColumn("id", gorm.Expr("id")).Error; err != nil {
			return err
		}
		var visit models.StateRun
		var err error
		run, visit, err = readSessionExecution(tx, id)
		if err != nil {
			return err
		}
		hadOpening := run.FirstMessage != nil
		if changed, err = apply(database.WithTx(ctx, tx), &run, &visit); err != nil || !changed {
			return err
		}
		if err := saveSessionVisit(tx, &run, &visit); err != nil {
			return err
		}
		fields := []string{"SessionID", "SessionFlow", "Branch", "Trace", "Status", "Progress", "DurationSec", "LastActivityAt", "FirstMessageDeliveredAt", "Attempt"}
		// Discard a rejected opening atomically with its failure. Other edits
		// must not rewrite the frozen message and its attachments.
		if hadOpening && run.FirstMessage == nil {
			fields = append(fields, "FirstMessage")
		}
		return tx.Model(&models.Run{ID: id}).Select(fields).Updates(&run).Error
	})
	return run, changed && err == nil, err
}

func saveSessionVisit(tx *gorm.DB, run *models.Run, visit *models.StateRun) error {
	if strings.TrimSpace(visit.NodeID) == "" {
		// Cancellation and other run-only edits may precede the first visit.
		if reflect.ValueOf(visit).Elem().IsZero() {
			return nil
		}
		return errors.New("cannot persist a session visit without a node ID")
	}
	if visit.ID == 0 {
		if err := tx.Model(&models.StateRun{}).Where("run_id = ? AND node_id = ?", run.ID, visit.NodeID).
			Select("COALESCE(MAX(iteration), 0)").Scan(&visit.Iteration).Error; err != nil {
			return err
		}
		visit.Iteration++
		if err := tx.Create(visit).Error; err != nil {
			return err
		}
		run.SessionFlow.VisitID = visit.ID
		for i := len(run.Trace) - 1; i >= 0; i-- {
			if run.Trace[i].Event == models.TraceEventEnter && run.Trace[i].NodeID == visit.NodeID {
				run.Trace[i].Iteration = visit.Iteration
				break
			}
		}
		return nil
	}
	return tx.Model(&models.StateRun{ID: visit.ID}).
		Select("Status", "StartedAt", "SandboxReadyAt", "OutputMd", "Outputs", "Error", "DurationSec", "Usage", "UsageByModel", "McpCalls").
		Updates(visit).Error
}

// VisitHandoff reads the exact upstream execution selected by the run trace.
func (s *SessionExecution) VisitHandoff(ctx context.Context, runID, nodeID string, iteration int) (string, string, error) {
	var visit models.StateRun
	db := s.db.For(ctx).Select("outputs", "error").Where("run_id = ? AND node_id = ?", runID, nodeID)
	if iteration > 0 {
		db = db.Where("iteration = ?", iteration)
	}
	err := db.Order("iteration DESC").Take(&visit).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return "", "", nil
	}
	return models.VisitHandoff(visit.Outputs), visit.Error, err
}

// RequeueInterrupted makes the dispatcher take over runs left in flight.
func (s *SessionExecution) RequeueInterrupted(ctx context.Context) error {
	return s.db.For(ctx).Model(&models.Run{}).
		Where("execution_version = ? AND status = ?", models.RunExecutionSession, models.RunStatusRunning).
		Update("status", models.RunStatusQueued).Error
}

// PendingCloses reads cancelled runs with a session cleanup still owed.
func (s *SessionExecution) PendingCloses(ctx context.Context) ([]models.Run, error) {
	var runs []models.Run
	err := s.db.For(ctx).Select("id", "session_id", "session_flow").
		Where("execution_version = ? AND status = ?", models.RunExecutionSession, models.RunStatusCancelled).
		Find(&runs).Error
	return runs, err
}
