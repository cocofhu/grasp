package session

import (
	"context"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
	sandboxrecord "github.com/cocofhu/grasp/internal/sandbox/record"
	"github.com/cocofhu/grasp/internal/solo"
	"github.com/cocofhu/grasp/internal/soloflow"
)

// Interleave a second request at the entry to a real resident operation.
type beforeSoloOperation struct {
	SoloResidents
	beforeCancel func()
	beforeOpen   func()
}

func (r *beforeSoloOperation) CancelSandbox(ctx context.Context, id uint) error {
	if f := r.beforeCancel; f != nil {
		r.beforeCancel = nil
		f()
	}
	return r.SoloResidents.CancelSandbox(ctx, id)
}

func (r *beforeSoloOperation) OpenSoloSandbox(ctx context.Context, opts soloflow.SoloSandboxOptions) (*sandboxrecord.Resident, error) {
	if f := r.beforeOpen; f != nil {
		r.beforeOpen = nil
		f()
	}
	return r.SoloResidents.OpenSoloSandbox(ctx, opts)
}

func confirmManualStop(t *testing.T, s *SoloService, id uint) {
	t.Helper()
	confirm, err := s.PrepareManualSandboxStop(t.Context(), id)
	if err != nil || confirm == nil || !confirm() {
		t.Fatalf("failed to confirm manual stop for sandbox %d: %v", id, err)
	}
}

func TestSoloResumeWinsBeforeRelease(t *testing.T) {
	for _, op := range []string{"delete", "restart"} {
		t.Run(op, func(t *testing.T) {
			s, residents, gateway, _, row, box := stoppedSolo(t)
			ctx := t.Context()
			s.sbx = &beforeSoloOperation{SoloResidents: s.sbx, beforeCancel: func() {
				if _, err := s.Resume(ctx, row.ID, row.UserID); err != nil {
					t.Fatal(err)
				}
				waitFor(t, "resume finished", func() bool {
					current, err := s.Load(row.ID)
					return err == nil && current.Status == models.SoloStatusRunning && current.SandboxID == box.ID
				})
			}}
			var err error
			if op == "delete" {
				err = s.Delete(ctx, row.ID, row.UserID)
			} else {
				_, err = s.Restart(ctx, row.ID, row.UserID)
			}
			requireLifecycleConflict(t, err)
			residents.RetryRecoveryCleanup(ctx)
			current, err := s.Load(row.ID)
			if err != nil || current.Status != models.SoloStatusRunning || current.SandboxID != box.ID || current.Restarts != row.Restarts {
				t.Fatalf("lost the resumed session: %+v, %v", current, err)
			}
			live, err := residents.Get(box.ID)
			if err != nil || live.CleanupPending || !gateway.Has(box.Name) {
				t.Fatalf("resumed sandbox was cancelled: %+v, %v", live, err)
			}
		})
	}
}

func TestSoloStaleReleaseAfterAnotherStop(t *testing.T) {
	s, residents, gateway, db, row, box := stoppedSolo(t)
	ctx := t.Context()
	tick := time.Now().Truncate(time.Millisecond)
	if err := db.Model(&row).Update("last_active_at", tick).Error; err != nil {
		t.Fatal(err)
	}
	s.sbx = &beforeSoloOperation{SoloResidents: s.sbx, beforeCancel: func() {
		// Resume and save again within the same database clock tick.
		if ok, err := s.MarkSoloStarting(&row, tick); err != nil || !ok {
			t.Fatalf("resume: %v, %v", ok, err)
		}
		if !s.MarkResidentReady(&row) {
			t.Fatal("resume did not reach running")
		}
		confirmManualStop(t, s, box.ID)
	}}
	requireLifecycleConflict(t, s.Delete(ctx, row.ID, row.UserID))
	residents.RetryRecoveryCleanup(ctx)
	current, err := s.Load(row.ID)
	if err != nil || current.Status != models.SoloStatusStopped || current.LastActiveAt == nil || !current.LastActiveAt.After(tick) {
		t.Fatalf("lost newer stop: %+v, %v", current, err)
	}
	live, err := residents.Get(box.ID)
	if err != nil || live.CleanupPending || !gateway.Has(box.Name) {
		t.Fatalf("new snapshot was released: %+v, %v", live, err)
	}
	if err := s.Delete(ctx, row.ID, row.UserID); err != nil {
		t.Fatalf("fresh delete: %v", err)
	}
}

func TestSoloLateCallbacksDuringRestart(t *testing.T) {
	s, _, _, _, row, _ := stoppedSolo(t)
	ctx := t.Context()
	s.sbx = &beforeSoloOperation{SoloResidents: s.sbx, beforeOpen: func() {
		// The restart is committed, but it has no sandbox yet.
		s.RecordResumeFailure(&row, "late failure")
		s.CompleteResume(&row, true)
		s.CompleteStop(&row)
		s.SaveOpeningEnvironment(row.ID, row.Restarts, map[string]string{"OLD": "stale"})
		current, err := s.Load(row.ID)
		if err != nil || current.Status != models.SoloStatusStarting || current.SandboxID != 0 ||
			current.Restarts != 1 || current.ResumeContextPending || current.Error != "" || len(current.EnvSources) != 0 {
			t.Fatalf("old callback changed the new attempt: %+v, %v", current, err)
		}
	}}
	if _, err := s.Restart(ctx, row.ID, row.UserID); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "replacement after late callbacks", func() bool {
		current, err := s.Load(row.ID)
		return err == nil && current.Status == models.SoloStatusRunning && current.SandboxID != 0
	})
}

func failedRestartDuringOutage(t *testing.T) (*SoloService, models.SoloSession) {
	t.Helper()
	s, _, _, db, row, _ := stoppedSolo(t)
	ctx := t.Context()
	s.sbx = &beforeSoloOperation{SoloResidents: s.sbx, beforeOpen: func() {
		// Lose both binding and the attempt to record its failure.
		s.RestoreQueuedTurns()
		if err := db.Exec("CREATE TRIGGER offline BEFORE UPDATE ON solo_sessions BEGIN SELECT RAISE(ABORT, 'offline'); END").Error; err != nil {
			t.Fatal(err)
		}
	}}
	if _, err := s.Restart(ctx, row.ID, row.UserID); err == nil {
		t.Fatal("unbound restart succeeded")
	}
	s.RestoreQueuedTurns()
	if err := db.Exec("DROP TRIGGER offline").Error; err != nil {
		t.Fatal(err)
	}
	current, err := s.Load(row.ID)
	if err != nil || current.Status != models.SoloStatusStarting || current.SandboxID != 0 {
		t.Fatalf("unexpected interrupted restart: %+v, %v", current, err)
	}
	return s, row
}

func TestSoloRestartAfterTemporaryWriteOutage(t *testing.T) {
	for _, mode := range []string{"periodic", "immediate"} {
		t.Run(mode, func(t *testing.T) {
			s, row := failedRestartDuringOutage(t)
			if mode == "periodic" {
				s.RestoreQueuedTurns()
				if current, err := s.Load(row.ID); err != nil || current.Status != models.SoloStatusError || current.Error == "" {
					t.Fatalf("failure was not retried: %+v, %v", current, err)
				}
			}
			if _, err := s.Restart(t.Context(), row.ID, row.UserID); err != nil {
				t.Fatal(err)
			}
			waitFor(t, "restart after write outage", func() bool {
				current, err := s.Load(row.ID)
				return err == nil && current.Status == models.SoloStatusRunning && current.SandboxID != 0 && current.Restarts == 2
			})
		})
	}
}

func TestSoloRestartFailureRetryPreservesClose(t *testing.T) {
	s, row := failedRestartDuringOutage(t)
	if _, err := s.Close(t.Context(), row.ID, row.UserID); err != nil {
		t.Fatal(err)
	}
	s.RestoreQueuedTurns()
	if current, err := s.Load(row.ID); err != nil || current.Status != models.SoloStatusClosed {
		t.Fatalf("late retry overwrote close: %+v, %v", current, err)
	}
}

func TestSoloLateStopAfterSecondStop(t *testing.T) {
	s, _, _, _, row, _ := stoppedSolo(t)
	tick := time.Now()
	startStop := func(stopped models.SoloSession) *models.SoloSession {
		t.Helper()
		ok, err := s.MarkSoloStarting(&stopped, tick)
		if err != nil || !ok || !s.MarkResidentReady(&stopped) {
			t.Fatalf("resume: %v, %v", ok, err)
		}
		running, err := s.Load(stopped.ID)
		if err != nil {
			t.Fatal(err)
		}
		if ok, err := s.MarkSoloStopping(running); err != nil || !ok {
			t.Fatalf("stop: %v, %v", ok, err)
		}
		return running
	}
	first := startStop(row)
	// Reclaim publishes stopped before the first worker returns.
	confirmManualStop(t, s, first.SandboxID)
	stopped, err := s.Load(first.ID)
	if err != nil {
		t.Fatal(err)
	}
	second := startStop(*stopped)
	if _, err := s.SaveUserMessage(row.ID, solo.UserTurn{ID: "queued", Text: "queued"}, tick.Add(time.Second), nil); err != nil {
		t.Fatal(err)
	}
	s.CompleteStop(first)
	s.RecordStopFailure(first, models.SoloStatusRunning, "obsolete")
	if current, err := s.Load(row.ID); err != nil || current.Status != models.SoloStatusStopping || current.Error != "" {
		t.Fatalf("old callback overwrote pending stop: %+v, %v", current, err)
	}
	s.RecordStopFailure(second, models.SoloStatusRunning, "guest busy")
	if current, err := s.Load(row.ID); err != nil || current.Status != models.SoloStatusRunning || current.Error != "guest busy" {
		t.Fatalf("missed second failure: %+v, %v", current, err)
	}
}

func TestSoloLateStopNoticeAfterDelete(t *testing.T) {
	s, _, _, db, row, _ := stoppedSolo(t)
	s.AppendSystem(row.ID, prompts.StatusResumed, nil)
	if messages, err := s.Messages(row.ID, row.UserID); err != nil || len(messages) != 1 {
		t.Fatalf("missing notice before delete: %+v, %v", messages, err)
	}
	if err := s.Delete(t.Context(), row.ID, row.UserID); err != nil {
		t.Fatal(err)
	}
	s.CompleteStop(&row)
	s.AppendSystem(row.ID, prompts.StatusStoppedSaved, nil)
	var count int64
	if err := db.Model(&models.SoloMessage{}).Where("session_id = ?", row.ID).Count(&count).Error; err != nil || count != 0 {
		t.Fatalf("found %d messages after deletion: %v", count, err)
	}
}

func TestSoloInterruptedRestartIsRetryable(t *testing.T) {
	s, residents, _, db, row, _ := stoppedSolo(t)
	ctx := t.Context()
	if err := s.releaseInactive(ctx, &row); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveSoloRestart(ctx, &row, false, time.Now()); err != nil {
		t.Fatal(err)
	}
	// Lose the process before any reservation or startup callback exists.
	recovered := NewSoloService(db, s.sbx, s.agents, s.projects)
	residents.ReconcileOnStartup(ctx, nil)
	recovered.ReconcileSandboxReferences()
	current, err := recovered.Load(row.ID)
	if err != nil || current.Status != models.SoloStatusError || current.SandboxID != 0 || current.Error == "" {
		t.Fatalf("interrupted restart was not settled: %+v, %v", current, err)
	}
	if _, err := recovered.Restart(ctx, row.ID, row.UserID); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "replacement after interrupted restart", func() bool {
		current, err := recovered.Load(row.ID)
		return err == nil && current.Status == models.SoloStatusRunning && current.Restarts == 2 && current.SandboxID != 0
	})
}

func closedWorkflowForRestart(t *testing.T) (*SoloService, *SandboxService, models.SoloSession) {
	t.Helper()
	acp, port := fakeACPServer(t)
	t.Cleanup(acp.Close)
	s, residents, _, _ := newSoloFixture(t, port, 1)
	row := openReadyWorkflow(t, s, "workflow-restart")
	if _, err := s.Close(t.Context(), row.ID, row.UserID); err != nil {
		t.Fatal(err)
	}
	return s, residents, row
}

func TestWorkflowRestartRequiresBindingBeforeLaunch(t *testing.T) {
	t.Run("closed", func(t *testing.T) {
		s, residents, row := closedWorkflowForRestart(t)
		ctx := t.Context()
		s.sbx = &beforeSoloOperation{SoloResidents: s.sbx, beforeOpen: func() {
			if _, err := s.Close(ctx, row.ID, row.UserID); err != nil {
				t.Fatal(err)
			}
		}}
		_, err := s.Restart(ctx, row.ID, row.UserID)
		requireLifecycleConflict(t, err)
		checkWorkflowRestartRetry(t, s, residents, row, models.SoloStatusClosed)
	})

	t.Run("write failure", func(t *testing.T) {
		s, residents, row := closedWorkflowForRestart(t)
		if err := s.db.Exec("CREATE TRIGGER reject_binding BEFORE UPDATE OF sandbox_id ON solo_sessions WHEN NEW.sandbox_id <> 0 BEGIN SELECT RAISE(ABORT, 'offline'); END").Error; err != nil {
			t.Fatal(err)
		}
		if _, err := s.Restart(t.Context(), row.ID, row.UserID); err == nil {
			t.Fatal("unbound restart succeeded")
		}
		if err := s.db.Exec("DROP TRIGGER reject_binding").Error; err != nil {
			t.Fatal(err)
		}
		checkWorkflowRestartRetry(t, s, residents, row, models.SoloStatusError)
	})
}

func checkWorkflowRestartRetry(t *testing.T, s *SoloService, residents *SandboxService, row models.SoloSession, want models.SoloStatus) {
	t.Helper()
	ctx := t.Context()
	current, err := s.Load(row.ID)
	if err != nil || current.Status != want || current.SandboxID != 0 || current.Restarts != 1 {
		t.Fatalf("unexpected restart state: %+v, %v", current, err)
	}
	if list, err := residents.List(ctx); err != nil || len(list) != 0 {
		t.Fatalf("failed binding retained a reservation: %+v, %v", list, err)
	}
	if _, err := s.Restart(ctx, row.ID, row.UserID); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "retry after binding failure", func() bool {
		current, err := s.Load(row.ID)
		return err == nil && current.Status == models.SoloStatusRunning && current.SandboxID != 0
	})
}

func TestWorkflowConcurrentOpenerOnlyAdoptsSameGeneration(t *testing.T) {
	acp, port := fakeACPServer(t)
	t.Cleanup(acp.Close)
	s, residents, gateway, _ := newSoloFixture(t, port, 1)
	ctx := t.Context()
	row := openReadyWorkflow(t, s, "workflow-adoption")
	// A second opener read the original unbound row before the first one
	// claimed the last slot. It may adopt the same running sandbox.
	unbound := row
	unbound.SandboxID, unbound.Status = 0, models.SoloStatusStarting
	other := unbound
	if err := s.openSandbox(ctx, &other); err != nil || other.SandboxID != row.SandboxID {
		t.Fatalf("same-generation opener: sandbox=%d, err=%v", other.SandboxID, err)
	}
	if _, err := s.Close(ctx, row.ID, row.UserID); err != nil {
		t.Fatal(err)
	}
	next, err := s.Restart(ctx, row.ID, row.UserID)
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "new workflow generation", func() bool {
		current, err := s.Load(row.ID)
		return err == nil && current.Status == models.SoloStatusRunning && current.SandboxID == next.SandboxID
	})
	requireLifecycleConflict(t, s.openSandbox(ctx, &unbound))
	live, err := residents.Get(next.SandboxID)
	if err != nil || live.CleanupPending || !gateway.Has(live.Name) {
		t.Fatalf("stale opener released replacement: %+v, %v", live, err)
	}
}
