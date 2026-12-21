package resident

import (
	"context"
	"testing"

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
