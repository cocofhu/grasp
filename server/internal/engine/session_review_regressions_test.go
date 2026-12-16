package engine

import (
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/codexoauth"
	"github.com/cocofhu/grasp/internal/engine/api"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/mcp"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
)

func TestSessionImplementMustFinishPlan(t *testing.T) {
	for _, tc := range []struct {
		state string
		want  models.RunStatus
		calls int
	}{
		{"pending", models.RunStatusFailed, 2}, {"done", models.RunStatusCompleted, 1},
	} {
		t.Run(tc.state, func(t *testing.T) {
			graph := defaultWorkflowGraph(t)
			graph.FindNode("implement").Config["nudgeRetries"] = 1
			e, db := setupEngineGraph(t, graph)
			s := newSessionExecutionFixture()
			e.Sessions = s
			write := defaultSessionProducts(e.store, graph, s, 0)
			s.complete = func(in api.Turn, out *api.TurnResult) error {
				if in.NodeID == "implement" {
					body := `{"goals":[{"id":"g1","title":"ship","status":"` + tc.state + `"}]}`
					if _, err := e.store.Save(in.RunID, in.NodeID, mcp.PlanArtifactName, "json", body); err != nil {
						return err
					}
				}
				return write(in, out)
			}
			run := startAndConfirmSessionWorkflow(t, e, db)
			waitRunStatus(t, db, run.ID, string(tc.want))
			waitAdmissionUntil(t, func() bool { return e.ActiveDrivers() == 0 }, waitPollTimeout)
			assertPlanDeliveries(t, s, tc.state, tc.calls)
		})
	}
}

func assertPlanDeliveries(t *testing.T, s *sessionExecutionFixture, state string, want int) {
	t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	calls := 0
	for _, d := range s.deliveries {
		if d.NodeID == "implement" {
			calls++
			if calls > 1 && !strings.Contains(d.Message.Text, "g1") {
				t.Fatalf("nudge missing pending goal: %s", d.Message.Text)
			}
		}
		if state == "pending" && (d.NodeID == "test_review" || d.NodeID == "deliver") {
			t.Fatal("advanced with pending plan")
		}
	}
	if calls != want {
		t.Fatalf("implementation calls=%d want %d", calls, want)
	}
}

func TestSessionClarifyIncludesPrivateVariableImages(t *testing.T) {
	for _, template := range []string{"Review design", "Review {{vars.design}} {{vars.design}}"} {
		t.Run(template, func(t *testing.T) {
			db, run, s := sessionRecoveryFixture(t, models.InteractionClarify)
			run.Graph.FindNode("agent").Config["prompt"] = template
			requireStep(t, db.Select("Graph").Updates(run).Error)
			value := models.CompositeText{Text: "launch design", Images: []models.PromptImage{{Ref: "blob:design", MimeType: "image/png"}}}
			requireStep(t, db.Create(&models.RunVariable{RunID: run.ID, Name: "design", Value: value}).Error)
			driveRecoveredRun(t, recoveringEngine(db, s), run.ID)
			if len(s.deliveries) != 1 {
				t.Fatalf("deliveries=%d", len(s.deliveries))
			}
			first := s.deliveries[0]
			if len(first.Message.Images) != 0 || len(first.InstructionImages) != 1 || first.InstructionImages[0].Ref != "blob:design" || !strings.Contains(first.Instruction, "launch design") {
				t.Fatalf("opening instruction: %+v", first)
			}
		})
	}
}

func TestSessionLoginRejectionSkipsRetry(t *testing.T) {
	for _, tc := range []struct {
		name, reason string
		calls        int
	}{
		{"login", prompts.Message(lang.EN, codexoauth.ErrLoginRejected) + ": agent chat: 401 Unauthorized", 1},
		{"transport", "connection reset", 4},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db, run, s := sessionRecoveryFixture(t, models.InteractionAuto)
			e := recoveringEngine(db, s)
			e.SetAutoRetryMax(3)
			s.complete = func(in api.Turn, out *api.TurnResult) error {
				out.Status, out.Completion = string(models.WorkflowTurnFailed), nil
				out.Reply = &api.TurnReply{Error: tc.reason}
				return nil
			}
			driveRecoveredRun(t, e, run.ID)
			saved, visit, err := e.SessionRecords.Read(t.Context(), run.ID)
			requireStep(t, err)
			if saved.Status != models.RunStatusFailed || len(s.deliveries) != tc.calls || visit.Error != tc.reason {
				t.Fatalf("status=%s deliveries=%d error=%q", saved.Status, len(s.deliveries), visit.Error)
			}
		})
	}
}

func TestSessionRetryRestoresIncomingHandoff(t *testing.T) {
	for _, target := range []string{"agent", "verify"} {
		t.Run(target, func(t *testing.T) {
			db, run, s := sessionRecoveryFixture(t, models.InteractionAuto)
			next := *run.Graph.FindNode("agent")
			next.ID = "verify"
			run.Graph.Nodes = append(run.Graph.Nodes, next)
			run.Graph.Edges[0].Target = next.ID
			run.Graph.Edges = append(run.Graph.Edges, models.Edge{ID: "finish", Source: next.ID, Target: "output", Kind: models.EdgeSuccess})
			requireStep(t, db.Select("Graph").Updates(run).Error)
			e := recoveringEngine(db, s)
			e.SetAutoRetryMax(0)
			s.complete = func(in api.Turn, out *api.TurnResult) error {
				if in.NodeID == "verify" {
					out.Completion = []byte(`{"status":"failed","error":"verification failed"}`)
					if target == "agent" {
						out.Status, out.Completion = string(models.WorkflowTurnFailed), nil
					}
				}
				return nil
			}
			driveRecoveredRun(t, e, run.ID)
			var upstream models.StateRun
			requireStep(t, db.Where("node_id = ?", "agent").Take(&upstream).Error)
			if upstream.Outputs[models.OutputHandoff] != "check the results" || upstream.Outputs[models.OutputHandoffSource] != "agent" {
				t.Fatalf("upstream outputs: %v", upstream.Outputs)
			}
			requireStep(t, e.sessionDriver().Retry(t.Context(), run.ID, target))
			requireStep(t, db.Model(run).Update("status", models.RunStatusRunning).Error)
			s.complete = nil
			driveRecoveredRun(t, e, run.ID)
			if len(s.deliveries) < 3 {
				t.Fatal("missing retry")
			}
			retry := s.deliveries[2]
			if retry.NodeID != target || strings.Contains(retry.Instruction, "check the results") != (target == "verify") {
				t.Fatalf("handoff for %s: %s", target, retry.Instruction)
			}
		})
	}
}

func TestSessionMcpCallsStayWithVisit(t *testing.T) {
	db, run, s := sessionRecoveryFixture(t, models.InteractionAuto)
	e := recoveringEngine(db, s)
	e.attachHost()
	e.SetAutoRetryMax(0)
	s.complete = func(in api.Turn, out *api.TurnResult) error {
		e.host.SetActiveNode(run.ID, in.NodeID, in.Capabilities, in.Language)
		for range len(s.deliveries) {
			status, reply := e.host.ServeRPC(run.ID, run.McpToken, []byte(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"list_artifacts","arguments":{}}}`))
			if status != 200 || strings.Contains(string(reply), `"isError":true`) {
				t.Fatalf("MCP returned %d %s", status, reply)
			}
		}
		if len(s.deliveries) == 1 {
			out.Status, out.Completion = string(models.WorkflowTurnFailed), nil
		}
		return nil
	}
	driveRecoveredRun(t, e, run.ID)
	requireStep(t, e.sessionDriver().Retry(t.Context(), run.ID, "agent"))
	requireStep(t, db.Model(run).Update("status", models.RunStatusRunning).Error)
	driveRecoveredRun(t, e, run.ID)
	var visits []models.StateRun
	requireStep(t, db.Where("node_id = ?", "agent").Order("iteration").Find(&visits).Error)
	if len(visits) != 2 || len(visits[0].McpCalls) != 1 || len(visits[1].McpCalls) != 2 || len(e.host.PeekMcpCalls(run.ID, "agent")) != 0 {
		t.Fatalf("MCP calls for visits: %+v", visits)
	}
}
