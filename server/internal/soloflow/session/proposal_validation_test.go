package session

import (
	"context"
	"errors"
	"testing"

	folderapi "github.com/cocofhu/grasp/internal/folders/api"
	"github.com/cocofhu/grasp/internal/models"
	projectapi "github.com/cocofhu/grasp/internal/project/api"
)

func TestInvalidWorkspaceDoesNotFreezeHandoff(t *testing.T) {
	s, source := readySource(t)
	ctx := t.Context()
	repo, err := s.projects.Create(projectapi.Input{Name: "App", RepoURL: "https://example.invalid/app.git"}, source.UserID)
	if err != nil {
		t.Fatal(err)
	}
	in := ProposalInput{Kind: models.ProposalHandoff, AgentName: source.AgentName,
		Workspace: &folderapi.SpaceInput{Name: "Fix", Branch: "feature", Repos: []folderapi.Pick{{ProjectID: repo.ID}}}}
	p, err := s.Propose(ctx, source.UserID, source.ID, in)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.projects.Delete(ctx, repo.ID, source.UserID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ConfirmProposal(ctx, source.UserID, source.ID, p.ID, ProposalEdits{}); err == nil {
		t.Fatal("accepted deleted project")
	}
	row, err := s.Proposal(ctx, source.ID, p.ID)
	if err != nil || row.Claim != "" || row.Version != 0 {
		t.Fatalf("invalid checkout claimed before validation: %v %+v", err, row)
	}
	current := ProposalEdits{SpaceID: &source.SpaceID}
	got, err := s.ConfirmProposal(ctx, source.UserID, source.ID, p.ID, current)
	if err != nil || got.State != models.ProposalAccepted || got.SpaceID != source.SpaceID || got.Workspace != nil {
		t.Fatalf("could not redirect to the current workspace: %+v %v", got, err)
	}
}

type rejectedSpace struct {
	folderapi.Service
	beforeFailure func()
}

func (f rejectedSpace) CreateSpace(context.Context, string, string, folderapi.SpaceInput) (folderapi.Space, error) {
	if f.beforeFailure != nil {
		f.beforeFailure()
	}
	return folderapi.Space{}, &folderapi.SpaceRejected{Cause: errors.New("catalog changed after approval")}
}

func TestReleaseOnlyUnpublishedProposalVersion(t *testing.T) {
	s, source := readySource(t)
	ctx := t.Context()
	setGrants(t, s, "agent_handoff", "workspace_create")
	propose := func(in ProposalInput) Proposal {
		t.Helper()
		p, err := s.newProposal(ctx, source, in, true)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	ws := ProposalInput{Kind: models.ProposalWorkspace, Workspace: &folderapi.SpaceInput{Name: "Development"}}
	workspace := propose(ws)
	handoff := propose(ProposalInput{Kind: models.ProposalHandoff, AgentName: source.AgentName, WorkspaceProposalID: workspace.ID})
	f := rejectedSpace{Service: s.folders}
	s.folders = f
	if _, err := s.ConfirmProposal(ctx, source.UserID, source.ID, handoff.ID, ProposalEdits{}); err == nil {
		t.Fatal("expected a rejected catalog update")
	}
	for _, p := range []Proposal{workspace, handoff} {
		if _, err := s.CancelProposal(ctx, source.UserID, source.ID, p.ID); err != nil {
			t.Fatalf("claim survived a rejected checkout: %v", err)
		}
	}

	stale := propose(ws)
	f.beforeFailure = func() {
		other, err := s.Proposal(ctx, source.ID, stale.ID)
		if err != nil || other.Claim == "" {
			t.Fatalf("expected reserved workspace: %+v %v", other, err)
		}
		other.SpaceID = "partial"
		if saved, err := s.AdvanceProposal(ctx, &other); err != nil || !saved {
			t.Fatalf("concurrent checkpoint: %v", err)
		}
	}
	s.folders = f
	if _, err := s.ConfirmProposal(ctx, source.UserID, source.ID, stale.ID, ProposalEdits{}); err == nil {
		t.Fatal("expected stale checkout error")
	}
	saved, err := s.Proposal(ctx, source.ID, stale.ID)
	if err != nil || saved.Claim == "" || saved.SpaceID != "partial" {
		t.Fatalf("lost a concurrent checkpoint: %+v %v", saved, err)
	}
}
