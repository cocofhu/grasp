package session

import (
	"context"
	"encoding/json"

	folderapi "github.com/cocofhu/grasp/internal/folders/api"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/solo"
)

// ProposalEdits permits an explicitly empty prompt. The server retains the
// proposal kind, origin, tool grants and idempotency key.
type ProposalEdits struct {
	AgentName              *string               `json:"agentName"`
	Prompt                 *string               `json:"prompt"`
	SpaceID                *string               `json:"spaceId"`
	Workspace              *folderapi.SpaceInput `json:"workspace"`
	InitialModelID         string                `json:"initialModelId"`
	InitialConfigurationID string                `json:"initialConfigurationId"`
	ReasoningEffort        string                `json:"reasoningEffort"`
	ServiceTier            string                `json:"serviceTier"`
}

func (e ProposalEdits) apply(p *Proposal, source *models.SoloSession) error {
	if e.AgentName != nil {
		p.AgentName = *e.AgentName
	}
	if e.Prompt != nil {
		p.Prompt = *e.Prompt
	}
	if e.Workspace != nil {
		p.SpaceID = ""
		ws := *e.Workspace
		ws.ParentID = source.SpaceID
		ws.RequestID = p.ID
		if p.WorkspaceProposalID != "" {
			ws.RequestID = p.WorkspaceProposalID
		}
		p.Workspace = &ws
	} else if e.SpaceID != nil && *e.SpaceID != "" {
		if p.Kind == models.ProposalWorkspace {
			return invalidProposal()
		}
		p.SpaceID = *e.SpaceID
		p.Workspace, p.WorkspaceProposalID = nil, ""
	}
	p.InitialModelID, p.InitialConfigurationID = e.InitialModelID, e.InitialConfigurationID
	p.ReasoningEffort, p.ServiceTier = e.ReasoningEffort, e.ServiceTier
	return nil
}

// ConfirmProposal prepares directories and creates at most one empty target.
// There is deliberately no call to QueueTurn here, including after a retry.
func (s *SoloService) ConfirmProposal(ctx context.Context, user, id, key string, edits ProposalEdits) (Proposal, error) {
	source, err := s.Require(id, user)
	if err != nil {
		return Proposal{}, err
	}
	row, err := s.Proposal(ctx, id, key)
	if err != nil {
		return Proposal{}, err
	}
	p, err := proposalView(row)
	if err != nil {
		return Proposal{}, err
	}
	if p.State == models.ProposalAccepted {
		return p, nil
	}
	if p.State != models.ProposalPending || source.ChatID != row.ChatID {
		return Proposal{}, proposalConflict()
	}
	if row.Claim == "" {
		if err := edits.apply(&p, source); err != nil {
			return Proposal{}, err
		}
	}
	if err := s.checkProposal(source, p.ProposalInput, row.FromAgent); err != nil {
		return Proposal{}, err
	}
	if row.Claim == "" {
		if err := s.claimProposal(ctx, source, &row, p); err != nil {
			return Proposal{}, err
		}
		if row.State == models.ProposalAccepted {
			return proposalView(row)
		}
	}
	return s.prepareProposal(ctx, source, row, p)
}

func (s *SoloService) prepareProposal(ctx context.Context, source *models.SoloSession, row solo.ProposalRecord, p Proposal) (Proposal, error) {
	if p.Workspace != nil {
		space, ready, err := s.prepareWorkspace(ctx, source, p)
		if err != nil {
			return Proposal{}, err
		}
		row.SpaceID = space
		if !ready {
			return s.finishProposal(ctx, &row)
		}
	} else {
		row.SpaceID = p.SpaceID
	}
	if row.Kind == models.ProposalHandoff {
		// A Git operation may have taken several minutes. Recheck permissions
		// against the current chat incarnation before starting the next step.
		current, err := s.Require(source.ID, source.UserID)
		if err != nil {
			return Proposal{}, err
		}
		if current.ChatID != row.ChatID {
			return Proposal{}, proposalConflict()
		}
		if err := s.checkProposal(current, p.ProposalInput, row.FromAgent); err != nil {
			return Proposal{}, err
		}
		target, err := s.Create(ctx, source.UserID, SoloCreateInput{
			RequestID: "handoff/" + row.ID, FolderID: source.FolderID, SpaceID: row.SpaceID, SourceSessionID: source.ID,
			AgentName: p.AgentName, InitialModelID: p.InitialModelID, InitialConfigurationID: p.InitialConfigurationID,
			ReasoningEffort: p.ReasoningEffort, ServiceTier: p.ServiceTier,
		})
		if err != nil {
			return Proposal{}, err
		}
		row.TargetSessionID = target.ID
	}
	row.State = models.ProposalAccepted
	return s.finishProposal(ctx, &row)
}

func (s *SoloService) prepareWorkspace(ctx context.Context, source *models.SoloSession, p Proposal) (string, bool, error) {
	if p.WorkspaceProposalID != "" {
		// Only a workspace proposal from this session can be linked. No nested
		// handoff is accepted, and the independent create grant is checked again.
		linked, err := s.Proposal(ctx, source.ID, p.WorkspaceProposalID)
		if err != nil || linked.Kind != models.ProposalWorkspace || !linked.FromAgent || linked.ChatID != source.ChatID {
			return "", false, deniedProposal()
		}
		prepared, err := s.ConfirmProposal(ctx, source.UserID, source.ID, linked.ID, ProposalEdits{Workspace: p.Workspace})
		if err != nil {
			return "", false, err
		}
		return prepared.SpaceID, prepared.State == models.ProposalAccepted, nil
	}
	ws := *p.Workspace
	ws.RequestID, ws.ParentID = p.ID, source.SpaceID
	space, err := s.folders.CreateSpace(ctx, source.UserID, source.FolderID, ws)
	return space.ID, space.Ready, err
}

// claimProposal freezes the reviewed inputs before doing work outside the
// database. Concurrent confirmations may only resume the same decision.
func (s *SoloService) claimProposal(ctx context.Context, source *models.SoloSession, row *solo.ProposalRecord, p Proposal) error {
	if p.Workspace == nil {
		loc, err := s.folders.Resolve(ctx, source.UserID, source.FolderID, p.SpaceID)
		if err != nil {
			return err
		}
		if !loc.Ready {
			return proposalConflict()
		}
	}
	data, err := json.Marshal(p.ProposalInput)
	if err != nil {
		return err
	}
	row.Claim = string(data)
	saved, err := s.AdvanceProposal(ctx, row)
	if err != nil || saved {
		return err
	}
	current, err := s.Proposal(ctx, source.ID, row.ID)
	if err != nil {
		return err
	}
	if current.Claim != row.Claim || (current.State != models.ProposalAccepted && current.State != models.ProposalPending) {
		return proposalConflict()
	}
	*row = current
	return nil
}
