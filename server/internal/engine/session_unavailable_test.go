package engine

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/engine/api"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
)

func TestSessionFailureReleasesSingleDispatcherSlot(t *testing.T) {
	db, run, s := sessionRecoveryFixture(t, models.InteractionAuto)
	e := recoveringEngine(db, s)
	e.SetMaxConcurrent(1)
	e.SetAutoRetryMax(0)
	requireStep(t, db.Model(run).Update("status", models.RunStatusQueued).Error)
	next := &models.Run{
		ID: "next", McpToken: "second-token", Status: models.RunStatusQueued,
		Graph: run.Graph, CreatedAt: run.CreatedAt.Add(time.Second),
		ExecutionVersion: models.RunExecutionSession, SessionFlow: &models.RunSessionFlow{Owner: "alice", NodeID: "agent"},
	}
	requireStep(t, db.Create(next).Error)
	s.complete = func(in api.Turn, _ *api.TurnResult) error {
		if in.RunID == run.ID {
			return apperr.New(http.StatusConflict, apperr.SessionError, "resident gone", nil)
		}
		return nil
	}
	e.Start()
	defer e.Close()
	waitRunStatus(t, db, run.ID, string(models.RunStatusFailed))
	waitRunStatus(t, db, next.ID, string(models.RunStatusCompleted))
	_, visit, err := e.SessionRecords.Read(t.Context(), run.ID)
	requireStep(t, err)
	if visit.Error != prompts.Text("en", prompts.SessionFlowUnavailable, nil) {
		t.Fatalf("unexpected recovery guidance %q", visit.Error)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.reopens != 0 || len(s.deliveries) != 2 || s.deliveries[0].RunID != run.ID || s.deliveries[1].RunID != next.ID {
		t.Fatalf("reopens=%d attempts=%d, expected one attempt per run in order", s.reopens, len(s.deliveries))
	}
}

func TestSessionReopenBoundedAcrossSubmissions(t *testing.T) {
	for _, code := range []apperr.Code{apperr.SessionError, apperr.SessionStopped, apperr.SessionClosed} {
		t.Run(string(code), func(t *testing.T) {
			db, run, s := sessionRecoveryFixture(t, models.InteractionAuto)
			e := recoveringEngine(db, s)
			e.SetAutoRetryMax(1)
			s.complete = func(api.Turn, *api.TurnResult) error {
				if code == apperr.SessionError || s.reopens == 0 {
					return apperr.New(http.StatusConflict, code, "unavailable", nil)
				}
				return nil
			}
			driveRecoveredRun(t, e, run.ID)
			if s.reopens != 1 || len(s.deliveries) != 2 || s.deliveries[0].RequestID != s.deliveries[1].RequestID {
				t.Fatalf("reopens=%d attempts=%d, expected one retry with the same id", s.reopens, len(s.deliveries))
			}
			if code == apperr.SessionError {
				waitRunStatus(t, db, run.ID, string(models.RunStatusFailed))
				s.complete = nil
				requireStep(t, e.ResumeFrom(run.ID, "agent"))
				requireStep(t, db.Model(run).Update("status", models.RunStatusRunning).Error)
				driveRecoveredRun(t, recoveringEngine(db, s), run.ID)
				if s.reopens != 2 || len(s.deliveries) != 3 || s.deliveries[2].StateRunID == s.deliveries[1].StateRunID {
					t.Fatal("manual retry did not reopen the session for a new visit")
				}
			}
			waitRunStatus(t, db, run.ID, string(models.RunStatusCompleted))
			if len(s.receipts) != 1 {
				t.Fatalf("got %d receipts", len(s.receipts))
			}
		})
	}
}

func TestSessionRejectedOpeningClearedBeforeResume(t *testing.T) {
	db, run, s := sessionRecoveryFixture(t, models.InteractionClarify)
	run.FirstMessage.Text = "/skill"
	requireStep(t, db.Select("FirstMessage").Updates(run).Error)
	s.complete = func(in api.Turn, _ *api.TurnResult) error { return invalidSkill("", in) }
	e := recoveringEngine(db, s)
	driveRecoveredRun(t, e, run.ID)
	stored, _, err := e.SessionRecords.Read(t.Context(), run.ID)
	requireStep(t, err)
	if stored.FirstMessage != nil || stored.FirstMessageDeliveredAt != nil ||
		len(stored.SessionFlow.Turns) != 1 || stored.SessionFlow.Turns[0].Failure == "" {
		t.Fatal("rejection must discard the input without recording a delivery")
	}
	requireStep(t, e.Cancel(run.ID))
	requireStep(t, e.ResumeFrom(run.ID, "agent"))
	e = recoveringEngine(db, s)
	requireStep(t, db.Model(run).Update("status", models.RunStatusRunning).Error)
	driveRecoveredRun(t, e, run.ID)
	waitRunStatus(t, db, run.ID, string(models.RunStatusWaitingHuman))
	requireStep(t, e.Reply(run.ID, "agent", "valid", "new message", nil, nil, nil, false, false))
	requireStep(t, db.Model(run).Update("status", models.RunStatusRunning).Error)
	driveRecoveredRun(t, e, run.ID)
	if len(s.deliveries) != 2 || s.deliveries[0].Message.Text != "/skill" ||
		s.deliveries[1].Message.Text != "new message" || !strings.Contains(s.deliveries[1].Instruction, "Finish the plan") {
		t.Fatal("resumed clarification repeated the rejected opening or lost the instruction")
	}
}
