package session

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/mcp"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/sandboxgw/sandboxtest"
)

func TestWorkflowToolsGenerationFollowsVisitAndCompletionPermission(t *testing.T) {
	q := &soloTurn{Workflow: &models.WorkflowTurnScope{StateRunID: 23, TurnID: "ask"}}
	before := workflowToolsGeneration(q)
	q.Workflow.TurnID = "reply"
	if before == 0 || workflowToolsGeneration(q) != before {
		t.Fatal("ordinary replies must reuse the visit's tool list")
	}
	q.AllowCompletion = true
	confirm := workflowToolsGeneration(q)
	if confirm == before {
		t.Fatal("confirmation must expose node_complete to startup-only tool loaders")
	}
	q.AllowCompletion = false
	if workflowToolsGeneration(q) != before {
		t.Fatal("a failed confirmation must return to the restricted tool list")
	}
	q.Workflow.StateRunID++
	q.AllowCompletion = true
	if workflowToolsGeneration(q) == confirm {
		t.Fatal("a new visit must not reuse the previous visit's tools")
	}
}

func TestWorkflowConfirmationRefreshesResidentACPTools(t *testing.T) {
	const runID = "workflow-tool-refresh"
	type observed struct {
		ID         string `json:"opId"`
		Generation uint   `json:"mcpToolsGeneration"`
		allowed    bool
	}
	frames := make(chan observed, 5)
	var host *mcp.Host
	ready := make(chan struct{})
	bridge, port := sandboxtest.ACPServerFramesOnChat(t, func(raw []byte) {
		<-ready
		var frame observed
		if err := json.Unmarshal(raw, &frame); err != nil {
			t.Error(err)
		}
		frame.allowed = host.OutcomeAllowed(runID)
		frames <- frame
	}, map[string]any{"type": "prompt_done"})
	defer bridge.Close()
	solo, _, _, _, tools := newSoloFixtureWithHost(t, port, 3)
	host = tools
	close(ready)
	solo.SetWorkflowTools(workflowHost{host})
	row := openReadyWorkflow(t, solo, runID)
	for _, tc := range []struct {
		request    string
		visit      uint
		complete   bool
		generation uint
	}{
		{"clarify", 1, false, 2}, {"answer", 1, false, 2}, {"confirm", 1, true, 3}, {"retry", 1, false, 2}, {"next", 2, true, 5},
	} {
		in := workflowMessage(row, tc.request)
		in.AllowCompletion = tc.complete
		in.StateRunID = tc.visit
		id := submitWorkflowTestTurn(t, solo, row.ID, in)
		waitForWorkflowStatus(t, solo, row.ID, id, models.WorkflowTurnSucceeded)
		select {
		case got := <-frames:
			if got.ID != id || got.Generation != tc.generation || got.allowed != tc.complete {
				t.Fatalf("delivery %q: got %+v, want %s, generation %d, node_complete %t", tc.request, got, id, tc.generation, tc.complete)
			}
		default:
			t.Fatalf("missing ACP chat for %s", id)
		}
	}
}

func TestWorkflowAgentHandoffDelegatesToTheAttachedResident(t *testing.T) {
	acp, port := fakeACPServer(t)
	defer acp.Close()
	solo, _, _, _ := newSoloFixture(t, port, 3)
	var row models.SoloSession
	denied := errors.New("replacement Agent failed to connect")
	var calls []string
	solo.sbx = workflowHandoffResident{
		SoloResidents: solo.sbx,
		handoff: func(id uint, agent string, language lang.Tag) (bool, error) {
			if language != lang.EN {
				t.Errorf("handoff language = %s", language)
			}
			if id != row.SandboxID {
				t.Errorf("handoff used resident %d, want %d", id, row.SandboxID)
			}
			calls = append(calls, agent)
			if len(calls) == 1 {
				return false, denied
			}
			return true, nil
		},
	}
	row = openReadyWorkflow(t, solo, "workflow-handoff")
	if err := solo.UseWorkflowAgent(t.Context(), row.ID, row.AgentName, row.Language()); err != nil || len(calls) != 0 {
		t.Fatalf("request for current Agent: %v, handoffs %q", err, calls)
	}
	if err := solo.UseWorkflowAgent(t.Context(), row.ID, "agentB", lang.EN); !errors.Is(err, denied) {
		t.Fatalf("replacement failure: %v", err)
	}
	if err := solo.UseWorkflowAgent(t.Context(), row.ID, "agentB", lang.EN); err != nil {
		t.Fatalf("replacement retry: %v", err)
	}
	if !slices.Equal(calls, []string{"agentB", "agentB"}) {
		t.Fatalf("delegated handoffs: %q", calls)
	}
}

type workflowHandoffResident struct {
	SoloResidents
	handoff func(uint, string, lang.Tag) (bool, error)
}

func (r workflowHandoffResident) UseSoloAgent(_ context.Context, id uint, agent string, language lang.Tag) (bool, error) {
	return r.handoff(id, agent, language)
}

func TestWorkflowReplyKeepsQuestionsAndFormsForItsNode(t *testing.T) {
	acp, port := fakeACPServer(t)
	defer acp.Close()
	solo, _, _, _, host := newSoloFixtureWithHost(t, port, 3)
	const runID = "workflow-asks"
	host.SetPendingQuestions(runID, "implement", []models.ReactQuestion{{ID: "other-node"}})
	solo.SetWorkflowTools(workflowHost{host})
	solo.SetChatterForTest(workflowAskChat{Host: host, runID: runID})

	row := openReadyWorkflow(t, solo, runID)
	input := workflowMessage(row, "request-with-asks")
	turn := submitWorkflowTestTurn(t, solo, row.ID, input)
	waitForWorkflowStatus(t, solo, row.ID, turn, models.WorkflowTurnSucceeded)
	reply, err := solo.WorkflowReply(t.Context(), row.ID, turn)
	if err != nil || reply == nil {
		t.Fatalf("load workflow reply: %+v, %v", reply, err)
	}
	if len(reply.Questions) != 1 || reply.Questions[0].ID != "database" {
		t.Fatalf("reply questions: %+v", reply.Questions)
	}
	if len(reply.Forms) != 1 || len(reply.Forms[0].Fields) != 1 || reply.Forms[0].Fields[0].Name != "url" {
		t.Fatalf("reply forms: %+v", reply.Forms)
	}
	if left := host.TakePendingQuestions(input.RunID, "implement"); len(left) != 1 || left[0].ID != "other-node" {
		t.Fatalf("another node's question changed: %+v", left)
	}
}

type workflowHost struct{ *mcp.Host }

func (h workflowHost) BeginWorkflowTurn(runID, nodeID string, caps *models.AgentCapabilities, language lang.Tag, allowCompletion bool) {
	h.SetActiveNode(runID, nodeID, caps, language)
	h.SetOutcomeAllowed(runID, allowCompletion)
}

func (h workflowHost) EndWorkflowTurn(runID string) { h.SetOutcomeAllowed(runID, false) }

type workflowAskChat struct {
	*mcp.Host
	runID string
}

func (c workflowAskChat) ChatWithTimeout(_ context.Context, _ uint, _ string, _ []models.PromptImage, _ time.Duration, _ *models.ChatExecution, onEvent func(json.RawMessage)) (*models.TokenUsage, models.TokenUsageByModel, error) {
	node := c.ActiveNode(c.runID)
	c.SetPendingQuestions(c.runID, node, []models.ReactQuestion{{ID: "database", Prompt: "Which database?"}})
	c.SetPendingForms(c.runID, node, []models.ReactForm{{Fields: []models.ReactFormField{{Name: "url", Label: "URL"}}}})
	onEvent(json.RawMessage(`{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"Choose a database"}}`))
	return nil, nil, nil
}

func (workflowAskChat) Cancel(uint) {}
