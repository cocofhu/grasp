package session

import (
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/chatcmd"
	folderapi "github.com/cocofhu/grasp/internal/folders/api"
	"github.com/cocofhu/grasp/internal/models"
)

func TestDraftDecisionsBelongToOriginAndCanBeCleared(t *testing.T) {
	s, source := readySource(t)
	ctx := t.Context()
	in := ProposalInput{RequestID: "draft", Kind: models.ProposalHandoff, AgentName: "agentA", Prompt: "private"}
	propose := func(owner string) (Proposal, error) { return s.Propose(ctx, owner, source.ID, in) }
	p, err := propose("alice")
	if err != nil {
		t.Fatal(err)
	}
	if duplicate, err := propose("alice"); err != nil || p.ID != duplicate.ID {
		t.Fatalf("duplicate: %+v %v", duplicate, err)
	}
	if _, err := propose("bob"); err == nil {
		t.Fatal("created for foreign conversation")
	}
	in.Prompt = "different"
	if _, err := propose("alice"); err == nil {
		t.Fatal("request id rebound")
	}
	if _, err := s.ListProposals(ctx, "bob", source.ID); err == nil {
		t.Fatal("read foreign proposal")
	}
	if _, err := s.CancelProposal(ctx, "bob", source.ID, p.ID); err == nil {
		t.Fatal("cancelled foreign proposal")
	}
	proposals, err := s.ListProposals(ctx, "alice", source.ID)
	if err != nil || len(proposals) != 1 || proposals[0].Prompt != "private" {
		t.Fatalf("list: %v %v", proposals, err)
	}
	clear, agent := "", "agentA"
	got, err := s.ConfirmProposal(ctx, "alice", source.ID, p.ID, ProposalEdits{Prompt: &clear, AgentName: &agent, SpaceID: &source.SpaceID})
	if err != nil || got.Prompt != "" || got.TargetSessionID == "" {
		t.Fatalf("cleared draft %+v %v", got, err)
	}
	if _, err := s.CancelProposal(ctx, "alice", source.ID, p.ID); err == nil {
		t.Fatal("cancelled completed proposal")
	}
}

func TestInvalidProposalHasNoEffects(t *testing.T) {
	s, source := readySource(t)
	ctx := t.Context()
	ws := &folderapi.SpaceInput{Name: "new"}
	for _, in := range []ProposalInput{
		{},
		{Kind: models.ProposalWorkspace, Workspace: ws, Prompt: "hidden"},
		{Kind: models.ProposalWorkspace, Workspace: &folderapi.SpaceInput{Name: " "}},
		{Kind: models.ProposalWorkspace, Workspace: ws, SpaceID: source.SpaceID},
		{Kind: models.ProposalHandoff, WorkspaceProposalID: "missing", AgentName: "agentA"},
		{Kind: models.ProposalHandoff, SpaceID: "foreign", AgentName: "agentA"},
		{Kind: models.ProposalHandoff, AgentName: " "},
		{Kind: models.ProposalHandoff, AgentName: "unconfigured"},
		{Kind: models.ProposalHandoff, AgentName: "agentA", RequestID: strings.Repeat("a", 129)},
	} {
		if _, err := s.Propose(ctx, "alice", source.ID, in); err == nil {
			t.Fatalf("accepted %+v", in)
		}
	}
	for _, args := range []map[string]any{{"name": "x", "parentId": "foreign"}, {"unknown": true}, {"name": make(chan int)}} {
		if _, err := s.ProposeTool(ctx, source.ID, source.ToolToken, "workspace_create", args); err == nil {
			t.Fatal("accepted untrusted fields")
		}
	}
	if _, err := s.ProposeTool(ctx, source.ID, source.ToolToken, "auto_send", nil); err == nil {
		t.Fatal("unknown operation accepted")
	}
	list, err := s.ListProposals(ctx, "alice", source.ID)
	if err != nil || len(list) != 0 {
		t.Fatalf("unexpected effects %v %v", list, err)
	}
}

func TestWorkspaceConfirmationPinnedToSource(t *testing.T) {
	s, source := readySource(t)
	ctx := t.Context()
	f := &partialSpace{Service: s.folders, source: source, calls: map[string]folderapi.SpaceInput{}, ready: true}
	s.folders = f
	p, err := s.Propose(ctx, "alice", source.ID, ProposalInput{Kind: models.ProposalWorkspace, Workspace: &folderapi.SpaceInput{Name: "initial"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.ConfirmProposal(ctx, "alice", source.ID, p.ID, ProposalEdits{SpaceID: &source.SpaceID}); err == nil {
		t.Fatal("workspace converted to handoff")
	}
	ws := &folderapi.SpaceInput{Name: "reviewed", ParentID: "foreign", RequestID: "fake"}
	got, err := s.ConfirmProposal(ctx, "alice", source.ID, p.ID, ProposalEdits{Workspace: ws})
	if err != nil || got.TargetSessionID != "" || got.SpaceID != "child" || got.State != models.ProposalAccepted {
		t.Fatalf("workspace %+v %v", got, err)
	}
	if in := f.calls[p.ID]; in.Name != "reviewed" || in.ParentID != source.SpaceID || in.RequestID != p.ID {
		t.Fatalf("invalid checkout %+v", in)
	}
	if rows, err := s.List(ctx, "alice", ""); err != nil || len(rows) != 1 {
		t.Fatal("created a chat with the directory")
	}
}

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
