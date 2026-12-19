package session

import (
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/chatcmd"
)

func TestOnlyExplicitCommandsMayChangePrompt(t *testing.T) {
	s, source := readySource(t)
	original := "   visible code\n"
	prep := soloTurnPrep{row: source}
	turn := &soloTurn{ID: "message", Text: original}
	if in := s.buildTurnInput(source.ID, turn, nil, prep); in.Err != nil || in.Prompt != original || in.ResetContext {
		t.Fatalf("unexpected input %+v", in)
	}
	for _, text := range []string{"/skill", "/skill unknown", "/skill ../other"} {
		if err := s.prepareSoloCommand(source.AgentName, &soloTurn{Text: text}, false); err == nil {
			t.Fatalf("accepted %s", text)
		}
	}
	if s.prepareSoloCommand(source.AgentName, &soloTurn{Text: "/compact"}, true) == nil {
		t.Fatal("discarded reference")
	}
	if s.prepareSoloCommand(source.AgentName, &soloTurn{Text: "/new", PreviewShared: true}, false) == nil {
		t.Fatal("reset shared conversation")
	}
	turn.Command = chatcmd.Command{Name: chatcmd.Skill, Skill: "review", Prompt: original}
	input := s.buildTurnInput(source.ID, turn, nil, prep)
	if input.Err != nil || !strings.Contains(input.Prompt, "review") || !strings.Contains(input.Prompt, "visible code") {
		t.Fatalf("missing explicit skill %v", input)
	}
	source.AgentName = "missing"
	if in := s.buildTurnInput(source.ID, turn, nil, prep); in.Err == nil {
		t.Fatal("unknown agent's skill accepted")
	}
}
