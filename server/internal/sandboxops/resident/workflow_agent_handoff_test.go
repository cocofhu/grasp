package resident

import (
	"context"
	"maps"
	"testing"

	"github.com/cocofhu/grasp/internal/models"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
)

type agentReprimeFixture struct {
	*fakeSoloRouteRuntime
	reprimes int
}

func (f *agentReprimeFixture) Reprime(ctx context.Context, sb *sandbox.Sandbox, spec sandbox.Spec, previous []string) error {
	f.reprimes++
	return f.fakeSoloRouteRuntime.SwitchTool(ctx, sb, spec, previous)
}

func useAgentFixture(t *testing.T) (*Service, *models.Sandbox, string, *agentReprimeFixture) {
	t.Helper()
	s, row, agent, _, runtime := soloRouteFixture(t)
	agent.Name = "workflow-agent-b"
	agent.Env = maps.Clone(agent.Env)
	if agent.Env == nil {
		agent.Env = make(map[string]string)
	}
	agent.Env["WORKFLOW_PROFILE_MARKER"] = "new-profile"
	if err := s.skills.Save(agent); err != nil {
		t.Fatal(err)
	}
	fixture := &agentReprimeFixture{fakeSoloRouteRuntime: runtime}
	s.soloRouteRuntime = fixture
	return s, row, agent.Name, fixture
}

func assertResidentAgent(t *testing.T, s *Service, row *models.Sandbox, name string) models.SoloSession {
	t.Helper()
	var resident models.Sandbox
	if err := s.db.First(&resident, row.ID).Error; err != nil {
		t.Fatal(err)
	}
	var session models.SoloSession
	if err := s.db.Take(&session, "id = ?", row.ThreadID).Error; err != nil {
		t.Fatal(err)
	}
	if resident.Profile != name || session.AgentName != name || resident.ThreadID != session.ID ||
		resident.Name != row.Name || resident.RunID != row.RunID || session.SandboxID != row.ID {
		t.Fatalf("persisted resident/session = %s/%s on %s/%d, want %s on the original resident", resident.Profile, session.AgentName, resident.Name, session.SandboxID, name)
	}
	return session
}

func TestUseSoloAgentRollsBackAndRetriesInSameResident(t *testing.T) {
	s, row, target, runtime := useAgentFixture(t)
	guest := s.live[row.ID].sb
	if changed, err := s.UseSoloAgent(context.Background(), row.ID, row.Profile); err != nil || changed || runtime.reprimes != 0 {
		t.Fatalf("same Agent must leave the bridge running: changed=%v err=%v", changed, err)
	}

	runtime.failConnect = 1
	if changed, err := s.UseSoloAgent(context.Background(), row.ID, target); err == nil || changed {
		t.Fatalf("failed connection must roll back: changed=%v err=%v", changed, err)
	}
	assertResidentAgent(t, s, row, row.Profile)
	if runtime.reprimes != 2 || runtime.containers[0] != guest || runtime.containers[1] != guest ||
		runtime.specs[0].Env["WORKFLOW_PROFILE_MARKER"] != "new-profile" || runtime.specs[1].Env["WORKFLOW_PROFILE_MARKER"] != "" {
		t.Fatal("switch and rollback did not apply the two profiles to the original resident")
	}

	if changed, err := s.UseSoloAgent(context.Background(), row.ID, target); err != nil || !changed || runtime.reprimes != 3 || runtime.containers[2] != guest {
		t.Fatalf("retry did not install the Agent on the original resident: changed=%v err=%v", changed, err)
	}
	updated := assertResidentAgent(t, s, row, target)
	if !updated.ModelContextPending || updated.InitialConfigurationID != "" || updated.CurrentModelSet || updated.AppliedModelSet {
		t.Fatal("Agent handoff retained the previous profile's model selection or lost the context handoff")
	}
	if changed, err := s.UseSoloAgent(context.Background(), row.ID, target); err != nil || changed || runtime.reprimes != 3 {
		t.Fatalf("repeating the successful handoff restarted the same Agent: changed=%v err=%v", changed, err)
	}
}

func TestUseSoloAgentSaveFailureRestoresBothRecords(t *testing.T) {
	s, row, target, runtime := useAgentFixture(t)
	if err := s.db.Exec(`CREATE TRIGGER reject_agent_change BEFORE UPDATE OF agent_name ON solo_sessions
		BEGIN SELECT RAISE(ABORT, 'test rejected the session update'); END`).Error; err != nil {
		t.Fatal(err)
	}
	if changed, err := s.UseSoloAgent(context.Background(), row.ID, target); err == nil || changed || runtime.reprimes != 2 {
		t.Fatalf("failed save must roll back the live route: changed=%v err=%v reprimes=%d", changed, err, runtime.reprimes)
	}
	assertResidentAgent(t, s, row, row.Profile)
}
