package main

import (
	"fmt"
	"sync/atomic"
	"testing"

	"gorm.io/gorm"

	engineapi "github.com/cocofhu/grasp/internal/engine/api"
	"github.com/cocofhu/grasp/internal/models"
	solosession "github.com/cocofhu/grasp/internal/soloflow/session"
)

func TestWorkflowLookupAndBatchReads(t *testing.T) {
	db := persistenceDB(t)
	if err := db.AutoMigrate(&models.WorkflowTurn{}); err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	runID, sessionID := "poll", "resident"
	port := workflowSessions{solo: solosession.NewSoloService(db, nil, nil, nil)}
	if found, err := port.ByRun(ctx, runID); err != nil || found != nil {
		t.Fatalf("lookup created a session: %v, %v", found, err)
	}
	if err := db.Create(&models.SoloSession{ID: sessionID, RunID: &runID, UserID: "owner"}).Error; err != nil {
		t.Fatal(err)
	}
	session, err := port.ByRun(ctx, runID)
	if err != nil || session == nil || session.ID() != sessionID {
		t.Fatalf("missing session: %v", err)
	}
	ids := seedPollingReceipts(t, db, runID, sessionID)
	var reads atomic.Int32
	if err := db.Callback().Query().Before("gorm:query").Register("measure-poll", func(tx *gorm.DB) {
		if tx.Statement.Table == "workflow_turns" {
			reads.Add(1)
		}
	}); err != nil {
		t.Fatal(err)
	}
	for range 8 {
		rows, err := session.(engineapi.StatusSession).TurnStatuses(ctx, ids)
		if err != nil || len(rows) != 16 || rows[ids[0]] == nil || rows[ids[0]].StartedAt.IsZero() || rows[ids[0]].Reply != nil || rows[ids[1]] == nil || rows[ids[1]].Scope.StateRunID != 2 || !rows[ids[1]].StartedAt.IsZero() {
			t.Fatalf("incorrect status projection: %v, %v", rows, err)
		}
	}
	if reads.Load() != 8 {
		t.Fatalf("16 messages x 8 polls used %d status queries", reads.Load())
	}
	t.Logf("16 pending receipts x 8 polls = %d scoped queries", reads.Load())
}

func seedPollingReceipts(t *testing.T, db *gorm.DB, runID, sessionID string) []string {
	t.Helper()
	var ids []string
	for i := range 18 {
		id := fmt.Sprintf("turn-%02d", i)
		row := models.WorkflowTurn{ID: id, RunID: runID, SessionID: sessionID, NodeID: "clarify", StateRunID: 2, Status: models.WorkflowTurnQueued}
		switch i {
		case 0:
			row.Status = models.WorkflowTurnRunning
			row.Result = &models.WorkflowTurnResult{Text: "private"}
		case 16:
			row.RunID = "other-run"
		case 17:
			row.SessionID = "other-session"
		}
		if err := db.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	return ids
}
