package resident

import (
	"context"
	"errors"
	"testing"

	"github.com/cocofhu/grasp/internal/models"
	sandboxapi "github.com/cocofhu/grasp/internal/sandbox/api"
)

func TestSandboxResumeKeepsInterruptedSaveOnTheOriginalGuest(t *testing.T) {
	f := newStopFixture(t)
	f.stop(t)
	row := f.recovery(t)
	f.fg.SetStatus(row.Name, string(models.SandboxObservationRunning))
	if err := f.db.Model(row).Updates(map[string]any{
		"status": models.SandboxStatusSaving, "recovery_phase": models.SandboxRecoveryPhaseArchiving,
		"error": "interrupted archive",
	}).Error; err != nil {
		t.Fatal(err)
	}
	guest, warm, err := f.sbx.EnsureRunning(context.Background(), row.ID)
	if err != nil || !warm || guest == nil || guest.Password != row.Token {
		t.Fatalf("original guest not restored: attached=%t warm=%t err=%v", guest != nil, warm, err)
	}
	saved := f.recovery(t)
	if saved.Status != models.SandboxStatusRunning || saved.Error != "" || saved.RecoveryPhase != models.SandboxRecoveryPhaseArchiving {
		t.Fatalf("unexpected row after reattaching: status=%q phase=%q error=%q", saved.Status, saved.RecoveryPhase, saved.Error)
	}
	if len(saved.RecoveryPoints) != 1 || saved.RecoveryPoints[0].Key != row.RecoveryPoints[0].Key || len(f.exec.restoredArchives()) != 0 {
		t.Fatal("reconnecting replaced the original guest or its recorded backup")
	}
}

func TestSandboxResumeReportsGoneWithoutStartingOrChangingTheRow(t *testing.T) {
	f := newStopFixture(t)
	row := f.recovery(t)
	f.fg.SetStatus(row.Name, string(models.SandboxObservationNotFound))
	guest, warm, err := f.sbx.EnsureRunning(context.Background(), row.ID)
	if !errors.Is(err, sandboxapi.ErrConversationSandboxGone) || warm || guest != nil {
		t.Fatalf("missing guest result: attached=%t warm=%t err=%v", guest != nil, warm, err)
	}
	saved := f.recovery(t)
	if saved.Status != row.Status || saved.RecoveryPhase != row.RecoveryPhase || saved.Error != row.Error {
		t.Fatalf("missing guest changed the row: status=%q phase=%q error=%q", saved.Status, saved.RecoveryPhase, saved.Error)
	}
	if observed, err := f.sbx.Manager().ProbeStatus(context.Background(), row.Name); err != nil || observed != string(models.SandboxObservationNotFound) {
		t.Fatalf("missing guest was started: observed=%q err=%v", observed, err)
	}
}
