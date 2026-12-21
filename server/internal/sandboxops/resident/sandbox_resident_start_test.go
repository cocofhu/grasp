package resident

import (
	"context"
	"testing"
	"time"

	agentapi "github.com/cocofhu/grasp/internal/agentcatalog/api"
	"github.com/cocofhu/grasp/internal/models"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
)

type cancelAfterCreate struct {
	agentLauncher
	cancel func()
}

func (l cancelAfterCreate) CreateResident(ctx context.Context, spec sandbox.Spec, mcp []sandbox.MCPServerSpec, init func(context.Context, *sandbox.Sandbox)) (*sandbox.Sandbox, *sandbox.ACPClient, error) {
	sb, acp, err := l.agentLauncher.CreateResident(ctx, spec, mcp, init)
	if err == nil {
		l.cancel()
	}
	return sb, acp, err
}

func reserveSoloLaunch(t *testing.T) (*Service, *dockerState, models.Sandbox) {
	t.Helper()
	acp, port := fakeACPServer(t)
	t.Cleanup(acp.Close)
	ds := &dockerState{acpPort: port}
	s := newSandboxService(t, newTestDB(t), ds)
	row := models.Sandbox{
		Name: "reserved", Profile: "agentA", Purpose: models.SandboxPurposeSolo,
		ThreadID: "cancel-launch", Status: models.SandboxStatusCreating, Token: "test-password",
	}
	if err := s.db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	return s, ds, row
}

func TestSoloLaunchCancellationDuringPreparation(t *testing.T) {
	s, ds, row := reserveSoloLaunch(t)
	agent, _ := s.skills.Get(row.Profile)
	var failed error
	s.startAgentContainer(row.ID, row.Name, row.Profile, row.ThreadID, "solo-run", row.Token, nil, agent, agentContainerExtra{
		Resident: true,
		OnFail:   func(err error) { failed = err },
		OnEnv: func(map[string]string) {
			if err := s.CancelSandbox(t.Context(), row.ID); err != nil {
				t.Fatal(err)
			}
			// A late create could no longer rely on a compensating delete.
			ds.fg.FailDelete = true
		},
	})
	if failed == nil || len(ds.fg.LastCreateEnv()) != 0 {
		t.Fatalf("expected cancellation before create, got %v", failed)
	}
	if guests, err := ds.fg.Client().List(t.Context()); err != nil || len(guests) != 0 {
		t.Fatalf("gateway after cancellation: guests=%d, err=%v", len(guests), err)
	}
}

func TestSoloLaunchCancellationBeforeSavingProviderID(t *testing.T) {
	s, ds, row := reserveSoloLaunch(t)
	agent, _ := s.skills.Get(row.Profile)
	ctx := t.Context()
	s.launcher = cancelAfterCreate{s.launcher, func() {
		if err := s.CancelSandbox(ctx, row.ID); err == nil {
			t.Fatal("removed the reservation before saving the provider ID")
		}
	}}
	s.startAgentContainer(row.ID, row.Name, row.Profile, row.ThreadID, "solo-run", row.Token, nil, agent, agentContainerExtra{Resident: true})
	saved, err := s.Get(row.ID)
	if err != nil || !saved.CleanupPending || saved.Name == row.Name || !ds.fg.Has(saved.Name) {
		t.Fatalf("lost cleanup intent or provider ID: %+v, %v", saved, err)
	}
	s.RetryRecoveryCleanup(ctx)
	if ds.fg.Has(saved.Name) {
		t.Fatal("gateway guest retained after cleanup")
	}
	if _, err := s.Get(row.ID); err == nil {
		t.Fatal("reservation retained after cleanup")
	}
}

func TestSoloLaunchFailureAllowsImmediateCleanup(t *testing.T) {
	acp, port := fakeACPServer(t)
	t.Cleanup(acp.Close)
	ds := &dockerState{acpPort: port}
	s := newSandboxService(t, newTestDB(t), ds)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	// Lose the name write and the compensating delete. Retry inside the
	// callback so the worker cannot release any locks after notifying us.
	if err := s.db.Exec("CREATE TRIGGER reject_name BEFORE UPDATE OF name ON sandboxes WHEN NEW.cleanup_pending = 0 BEGIN SELECT RAISE(ABORT,'offline'); END").Error; err != nil {
		t.Fatal(err)
	}
	ds.fg.FailDelete = true
	result := make(chan error, 1)
	row, err := s.OpenSoloSandbox(ctx, SoloSandboxOpts{
		Profile: "agentA", SessionID: "cleanup-on-failure",
		OnFail: func(id uint, _ error) {
			ds.fg.FailDelete = false
			result <- s.CancelSandbox(ctx, id)
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-result:
		if err != nil {
			t.Fatal(err)
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if _, err := s.Get(row.ID); err == nil {
		t.Fatal("reservation retained after the failure callback")
	}
	if guests, err := ds.fg.Client().List(ctx); err != nil || len(guests) != 0 {
		t.Fatalf("gateway after cleanup: guests=%d, err=%v", len(guests), err)
	}
}

func TestSoloCleanupRequiresUniqueOwnedGuest(t *testing.T) {
	s, ds, row := reserveSoloLaunch(t)
	ctx := t.Context()
	if err := s.db.Model(&row).Updates(map[string]any{
		"recovery_phase": models.SandboxRecoveryPhaseLaunching, "cleanup_pending": true,
	}).Error; err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"first", "second", "peer"} {
		ds.fg.Seed(id)
		ds.fg.SetLabel(id, sandbox.CorrelationNameKey(), row.Name)
	}
	ds.fg.SetLabel("peer", "grasp.managed", "another-installation")
	s.RetryRecoveryCleanup(ctx)
	if _, err := s.Get(row.ID); err != nil || !ds.fg.Has("first") || !ds.fg.Has("second") || !ds.fg.Has("peer") {
		t.Fatal("ambiguous correlation discarded a guest or its reservation")
	}
	ds.fg.SetStatus("second", "")
	s.RetryRecoveryCleanup(ctx)
	if _, err := s.Get(row.ID); err == nil || ds.fg.Has("first") || !ds.fg.Has("peer") {
		t.Fatal("cleanup did not target exactly the owned guest")
	}
}

func TestSoloLegacyRemovalPinsGuestForRetry(t *testing.T) {
	s, ds, row := reserveSoloLaunch(t)
	ctx := t.Context()
	gw := ds.fg
	gw.Seed("original")
	gw.SetLabel("original", sandbox.CorrelationNameKey(), row.Name)
	gw.FailList = true
	if err := s.CancelSandbox(ctx, row.ID); err == nil {
		t.Fatal("an unavailable list authorized cleanup")
	}
	gw.FailList = false
	gw.Seed("other")
	gw.SetLabel("other", sandbox.CorrelationNameKey(), row.Name)
	s.RetryRecoveryCleanup(ctx)
	if current, err := s.Get(row.ID); err != nil || !current.CleanupPending || current.Name != row.Name || !gw.Has("original") || !gw.Has("other") {
		t.Fatal("ambiguous legacy reservation was removed")
	}
	gw.SetLabel("other", "grasp.managed", "another-installation")
	gw.FailDelete = true
	s.RetryRecoveryCleanup(ctx)
	if current, err := s.Get(row.ID); err != nil || !current.CleanupPending || current.Name != "original" || !gw.Has("original") {
		t.Fatal("failed deletion lost the resolved ID")
	}
	gw.FailDelete, gw.FailList = false, true
	s.RetryRecoveryCleanup(ctx)
	if _, err := s.Get(row.ID); err == nil || gw.Has("original") || !gw.Has("other") {
		t.Fatal("retry did not release exactly the original guest")
	}
}

func TestSoloLegacyRemovalWithSavedID(t *testing.T) {
	s, ds, row := reserveSoloLaunch(t)
	ds.fg.Seed(row.Name)
	if err := s.CancelSandbox(t.Context(), row.ID); err != nil || ds.fg.Has(row.Name) {
		t.Fatalf("saved gateway ID was not released: %v", err)
	}
}

func TestSoloInterruptedLaunchRetriesAdoption(t *testing.T) {
	s, ds, row := reserveSoloLaunch(t)
	ctx := t.Context()
	if err := s.db.Model(&row).Update("recovery_phase", models.SandboxRecoveryPhaseLaunching).Error; err != nil {
		t.Fatal(err)
	}
	ds.fg.Seed("owned")
	ds.fg.SetLabel("owned", sandbox.CorrelationNameKey(), row.Name)
	ds.fg.FailList = true
	s.ReconcileOnStartup(ctx, nil)
	if current, err := s.Get(row.ID); err != nil || current.CleanupPending || current.Name != row.Name {
		t.Fatalf("lost reservation during outage: %+v, %v", current, err)
	}
	ds.fg.FailList = false
	s.RecoverSoloSandboxes(ctx)
	current, err := s.Get(row.ID)
	if err != nil || current.Name != "owned" || current.RecoveryPhase != models.SandboxRecoveryPhaseUnset || current.Status != models.SandboxStatusRunning {
		t.Fatalf("did not recover the original guest: %+v, %v", current, err)
	}
}

func (s *Service) startAgentContainer(id uint, name, profile, threadID, runID, sharedToken string, platformSpecs []sandbox.MCPServerSpec, agent agentapi.Agent, extra agentContainerExtra) {
	s.startOwnedContainer(context.Background(), id, name, profile, threadID, runID, sharedToken, platformSpecs, agent, extra)
}

// Losing the final conditional write to an adopter is not an instruction
// to destroy the provider resource. Simulate the handoff inside Create.
func TestSoloStartCommitAfterAdoption(t *testing.T) {
	s, ds, row := reserveSoloLaunch(t)
	agent, _ := s.skills.Get(row.Profile)
	var guest string
	s.launcher = cancelAfterCreate{s.launcher, func() {
		guests, err := ds.fg.Client().List(t.Context())
		if err != nil || len(guests) != 1 {
			t.Fatalf("gateway guests: %v, %v", guests, err)
		}
		guest = guests[0].ID
		if err := s.db.Model(&row).Updates(map[string]any{"name": guest, "recovery_phase": models.SandboxRecoveryPhaseAdopted}).Error; err != nil {
			t.Fatal(err)
		}
	}}
	unexpected := func() { t.Error("stale callback published a launch result") }
	s.startAgentContainer(row.ID, row.Name, row.Profile, row.ThreadID, "solo-run", row.Token, nil, agent, agentContainerExtra{
		Resident: true, OnReady: unexpected, OnFail: func(error) { unexpected() },
	})
	got, err := s.Get(row.ID)
	if err != nil || got.Name != guest || !ds.fg.Has(guest) || got.RecoveryPhase != models.SandboxRecoveryPhaseAdopted || got.CleanupPending {
		t.Fatalf("adopted guest lost: %+v, %v", got, err)
	}
}
