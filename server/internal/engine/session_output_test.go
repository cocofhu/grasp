package engine

import (
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/engine/api"
	"github.com/cocofhu/grasp/internal/models"
)

func TestSessionTextOutput(t *testing.T) {
	const source = "{{nodes.agent.outputs.content}}"
	for _, tc := range []struct {
		name                   string
		interaction            models.Interaction
		completion, text, want string
	}{
		{"automatic", models.InteractionAuto, "", "agent **answer**", "agent **answer**"},
		{"confirmed", models.InteractionClarify, "", "approved text", "approved text"},
		{"explicit", models.InteractionAuto, `{"status":"success","outputs":{"content":"chosen"}}`, "reply", "chosen"},
		{"explicit_empty", models.InteractionAuto, `{"status":"success","outputs":{"content":""}}`, "reply", ""},
		{"no_stale_dialogue", models.InteractionClarify, "", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db, r, s := sessionRecoveryFixture(t, tc.interaction)
			e := recoveringEngine(db, s)
			r.Graph.FindNode("output").Config = map[string]any{"results": []any{source}}
			downstream := models.Node{ID: "consumer", Type: models.NodeTypeAgent, Language: "en", Config: map[string]any{"agent_profile": "fixture", "prompt": "consume [" + source + "]"}, Caps: &models.AgentCapabilities{Interaction: models.InteractionAuto}}
			r.Graph.Nodes = append(r.Graph.Nodes, downstream)
			r.Graph.Edges[0].Target = downstream.ID
			r.Graph.Edges = append(r.Graph.Edges, models.Edge{ID: "end", Source: downstream.ID, Target: "output", Kind: models.EdgeSuccess})
			requireStep(t, db.Select("Graph").Updates(r).Error)
			var instruction string
			s.complete = textOutputReply(downstream.ID, tc.completion, tc.text, &instruction)
			driveRecoveredRun(t, e, r.ID)
			if tc.interaction == models.InteractionClarify {
				requireStep(t, e.Reply(r.ID, "agent", "confirm", "", nil, nil, nil, true, false))
				requireStep(t, db.Model(r).Update("status", models.RunStatusRunning).Error)
				driveRecoveredRun(t, e, r.ID)
			}
			assertRecoveredSessionNodes(t, db, r.ID, models.RunStatusCompleted, []string{"agent", "consumer", "output"})
			var result models.StateRun
			requireStep(t, db.Where("run_id = ? AND node_id = ?", r.ID, "output").Take(&result).Error)
			checkTextOutput(t, result, instruction, tc.want)
		})
	}
}

func textOutputReply(consumer, completion, text string, instruction *string) func(api.Turn, *api.TurnResult) error {
	return func(in api.Turn, out *api.TurnResult) error {
		if in.NodeID == consumer {
			*instruction = in.Instruction
			return nil
		}
		if !in.AllowCompletion {
			out.Reply = &api.TurnReply{Text: "earlier dialogue"}
			out.Completion = nil
			return nil
		}
		if completion != "" {
			out.Completion = []byte(completion)
		}
		out.Reply = &api.TurnReply{Text: text}
		return nil
	}
}

func checkTextOutput(t *testing.T, result models.StateRun, instruction, want string) {
	t.Helper()
	cards, ok := result.Outputs["outputCards"].([]any)
	if !ok || len(cards) != 1 {
		t.Fatalf("output cards = %#v", result.Outputs)
	}
	card := cards[0].(map[string]any)
	if want == "" {
		if card["status"] != "failed" || strings.Contains(instruction, "earlier dialogue") {
			t.Errorf("unexpected fallback: %#v, %q", card, instruction)
		}
		return
	}
	if card["status"] != "ok" || card["markdown"] != want {
		t.Errorf("text output = %#v, want %q", card, want)
	}
	if !strings.Contains(instruction, "consume ["+want+"]") {
		t.Errorf("downstream instruction did not interpolate %q: %.125s", want, instruction)
	}
}

func TestSessionConfirmAgainAfterMissingCompletion(t *testing.T) {
	db, r, s := sessionRecoveryFixture(t, models.InteractionClarify)
	e := recoveringEngine(db, s)
	r.Graph.FindNode("agent").Config["nudgeRetries"] = 0
	requireStep(t, db.Select("Graph").Updates(r).Error)
	var confirmations []string
	s.complete = func(in api.Turn, out *api.TurnResult) error {
		if in.AllowCompletion {
			confirmations = append(confirmations, in.RequestID)
			if len(confirmations) == 1 {
				out.Completion = nil
			}
		}
		return nil
	}
	driveRecoveredRun(t, e, r.ID)
	for i := range 2 {
		current, visit, err := e.SessionRecords.Read(t.Context(), r.ID)
		requireStep(t, err)
		if current.Status != models.RunStatusWaitingHuman || visit.NodeID != "agent" || i == 1 && visit.Error == "" {
			t.Fatalf("before confirm %d: run=%s node=%s error=%q", i+1, current.Status, visit.NodeID, visit.Error)
		}
		requireStep(t, e.Reply(r.ID, "agent", "", "", nil, nil, nil, true, false))
		requireStep(t, e.Reply(r.ID, "agent", "", "", nil, nil, nil, true, false))
		requireStep(t, db.Model(r).Update("status", models.RunStatusRunning).Error)
		driveRecoveredRun(t, e, r.ID)
	}
	assertRecoveredSessionNodes(t, db, r.ID, models.RunStatusCompleted, []string{"agent", "output"})
	if len(confirmations) != 2 || confirmations[0] == confirmations[1] {
		t.Fatalf("confirmation attempts = %v", confirmations)
	}
}
