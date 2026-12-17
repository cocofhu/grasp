package engine

import (
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/engine/api"
	"github.com/cocofhu/grasp/internal/models"
)

func TestOpeningRecipientOnRollback(t *testing.T) {
	for _, name := range []string{"success", "rollback"} {
		t.Run(name, func(t *testing.T) {
			checkOpeningRecipient(t, name == "rollback")
		})
	}
}

func checkOpeningRecipient(t *testing.T, rollback bool) {
	t.Helper()
	g := launchModelGraph()
	g.FindNode("predev").Caps = &models.AgentCapabilities{Interaction: models.InteractionAuto}
	g.Nodes = append(g.Nodes, models.Node{ID: "repair", Type: "agent", Caps: capsClarify, Config: map[string]any{"agent_profile": "repair-agent"}})
	g.Edges = append(g.Edges,
		models.Edge{ID: "back", Source: "predev", Target: "repair", Kind: models.EdgeRollback, MaxAttempts: 1},
		models.Edge{ID: "return", Source: "repair", Target: "predev"},
	)
	requireStep(t, g.Validate())
	e, db := setupEngineGraph(t, g)
	s := newSessionExecutionFixture()
	e.Sessions = s
	const opening = "initial request for next"
	var checked string
	s.validate = func(agent string, in api.Turn) error {
		if in.Message.Text == opening {
			checked = agent
		}
		return nil
	}
	failed := false
	s.complete = func(in api.Turn, out *api.TurnResult) error {
		if rollback && in.NodeID == "predev" && !failed {
			failed = true
			out.Completion = []byte(`{"status":"failed","error":"needs repair","handoff":"fix this"}`)
		}
		if in.NodeID == "repair" && in.AllowCompletion {
			return saveSessionFixtureProducts(e.store, g.FindNode("repair"), s, in, out, false)
		}
		if !in.AllowCompletion {
			out.Completion = nil
		}
		return nil
	}
	run, err := e.StartRunFromPublishedWithFirstMessage("wf", nil, "manual", "", nil, nil, "", &models.CompositeText{Text: opening}, LaunchChoice{Owner: "alice"})
	requireStep(t, err)
	waitRunStatus(t, db, run.ID, string(models.RunStatusWaitingHuman))
	waitAdmissionUntil(t, func() bool { return e.ActiveDrivers() == 0 }, waitPollTimeout)
	if rollback {
		pending, visit, err := e.SessionRecords.Read(t.Context(), run.ID)
		requireStep(t, err)
		if visit.NodeID != "repair" || pending.FirstMessage == nil || pending.FirstMessage.Text != opening || pending.FirstMessageDeliveredAt != nil {
			t.Fatal("expected the opening message to remain pending during repair")
		}
		requireStep(t, e.Reply(run.ID, "repair", "repair-done", "ready", nil, nil, nil, true, false))
		waitRunStatus(t, db, run.ID, string(models.RunStatusWaitingHuman))
		waitAdmissionUntil(t, func() bool { return e.ActiveDrivers() == 0 }, waitPollTimeout)
	}
	saved, _, err := e.SessionRecords.Read(t.Context(), run.ID)
	requireStep(t, err)
	if saved.FirstMessageDeliveredAt == nil {
		t.Fatal("opening message was not marked delivered at next")
	}
	checkOpeningDeliveries(t, s, rollback, checked, opening)
}

func checkOpeningDeliveries(t *testing.T, s *sessionExecutionFixture, rollback bool, checked, opening string) {
	t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.deliveries) == 0 || s.deliveries[len(s.deliveries)-1].NodeID != "next" {
		t.Fatal("did not reach next")
	}
	if rollback && (len(s.deliveries) < 2 || s.deliveries[1].NodeID != "repair" || !strings.Contains(s.deliveries[1].Instruction, "fix this")) {
		t.Fatal("repair did not receive the failure handoff")
	}
	var recipients []string
	for _, d := range s.deliveries {
		if d.Message.Text == opening {
			recipients = append(recipients, d.NodeID)
		}
	}
	if checked != "dev" || len(recipients) != 1 || recipients[0] != "next" {
		t.Fatalf("expected validation for dev and delivery only at next, got agent=%q recipients=%v", checked, recipients)
	}
}
