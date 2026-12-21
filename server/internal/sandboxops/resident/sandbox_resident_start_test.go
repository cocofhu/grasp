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
