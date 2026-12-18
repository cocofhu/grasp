package session

import (
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/cocofhu/grasp/internal/apperr"
	folderapi "github.com/cocofhu/grasp/internal/folders/api"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/solo"
	"github.com/cocofhu/grasp/internal/soloflow"
)

// ProposalInput carries only visible fields. The server derives the owner,
// sandbox and parent directory exclusively from the authenticated source.
type ProposalInput struct {
	RequestID              string                `json:"requestId,omitempty"`
	Kind                   models.ProposalKind   `json:"kind,omitempty"`
	AgentName              string                `json:"agentName,omitempty"`
	Prompt                 string                `json:"prompt,omitempty"`
	SpaceID                string                `json:"spaceId,omitempty"`
	Workspace              *folderapi.SpaceInput `json:"workspace,omitempty"`
	WorkspaceProposalID    string                `json:"workspaceProposalId,omitempty"`
	InitialModelID         string                `json:"initialModelId,omitempty"`
	InitialConfigurationID string                `json:"initialConfigurationId,omitempty"`
	ReasoningEffort        string                `json:"reasoningEffort,omitempty"`
	ServiceTier            string                `json:"serviceTier,omitempty"`
}

type Proposal struct {
	ProposalInput
	ID              string               `json:"id"`
	SessionID       string               `json:"sessionId"`
	State           models.ProposalState `json:"state"`
	FromAgent       bool                 `json:"fromAgent"`
	Claimed         bool                 `json:"claimed"`
	TargetSessionID string               `json:"targetSessionId,omitempty"`
	CreatedAt       time.Time            `json:"createdAt"`
}

func proposalView(row solo.ProposalRecord) (Proposal, error) {
	p := Proposal{Claimed: row.Claim != "", ID: row.ID, SessionID: row.SessionID, State: row.State, TargetSessionID: row.TargetSessionID, CreatedAt: row.CreatedAt, FromAgent: row.FromAgent}
	payload := row.Payload
	if row.Claim != "" {
		payload = row.Claim
	}
	if err := json.Unmarshal([]byte(payload), &p.ProposalInput); err != nil {
		return p, err
	}
	if row.SpaceID != "" {
		p.SpaceID = row.SpaceID
	}
	if row.State == models.ProposalPending && row.Claim == "" && !time.Now().Before(row.ExpiresAt) {
		p.State = models.ProposalExpired
	}
	return p, nil
}

func invalidProposal() error {
	return soloErr(http.StatusBadRequest, apperr.InvalidRequestBody, "invalid proposal")
}
func proposalConflict() error {
	return soloErr(http.StatusConflict, apperr.RequestConflict, "proposal changed or expired")
}
func deniedProposal() error {
	return soloErr(http.StatusForbidden, apperr.AccessDenied, "proposal permission denied")
}

func (s *SoloService) ListProposals(ctx context.Context, user, id string) ([]Proposal, error) {
	if _, err := s.Require(id, user); err != nil {
		return nil, err
	}
	rows, err := s.SessionProposals(ctx, id)
	if err != nil {
		return nil, err
	}
	list := make([]Proposal, 0, len(rows))
	for _, row := range rows {
		p, err := proposalView(row)
		if err != nil {
			return nil, err
		}
		list = append(list, p)
	}
	return list, nil
}

func (s *SoloService) Propose(ctx context.Context, user, id string, in ProposalInput) (Proposal, error) {
	row, err := s.Require(id, user)
	if err != nil {
		return Proposal{}, err
	}
	return s.newProposal(ctx, row, in, false)
}

// ProposeTool accepts no confirmation, ownership or execution fields.
func (s *SoloService) ProposeTool(ctx context.Context, id, token, kind string, args map[string]any) (string, error) {
	source, err := s.Load(id)
	if err != nil || token == "" || subtle.ConstantTimeCompare([]byte(source.ToolToken), []byte(token)) != 1 {
		return "", deniedProposal()
	}
	data, err := json.Marshal(args)
	if err != nil {
		return "", err
	}
	var in ProposalInput
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	switch models.ProposalKind(kind) {
	case models.ProposalWorkspace:
		var ws folderapi.SpaceInput
		if decoder.Decode(&ws) != nil || ws.ParentID != "" {
			return "", invalidProposal()
		}
		in.Workspace = &ws
		in.RequestID = ws.RequestID
	case models.ProposalHandoff:
		if decoder.Decode(&in) != nil || in.Workspace != nil || in.Kind != models.ProposalUnspecified || in.InitialModelID != "" || in.InitialConfigurationID != "" || in.ReasoningEffort != "" || in.ServiceTier != "" {
			return "", invalidProposal()
		}
	default:
		return "", invalidProposal()
	}
	in.Kind = models.ProposalKind(kind)
	proposal, err := s.newProposal(ctx, source, in, true)
	if err != nil {
		return "", err
	}
	out, err := json.Marshal(map[string]any{"id": proposal.ID, "state": proposal.State})
	return string(out), err
}

func (s *SoloService) checkProposal(source *models.SoloSession, in ProposalInput, agent bool) error {
	if source.Status != models.SoloStatusRunning && source.Status != models.SoloStatusStarting {
		return sessionClosed()
	}
	if in.Kind != models.ProposalWorkspace && in.Kind != models.ProposalHandoff {
		return invalidProposal()
	}
	if agent {
		a, ok := s.agents.Get(source.AgentName)
		if !ok || !a.Capabilities.HasTool(string(in.Kind)) {
			return deniedProposal()
		}
		if (in.Workspace != nil || in.WorkspaceProposalID != "") && !a.Capabilities.HasTool(string(models.ProposalWorkspace)) {
			return deniedProposal()
		}
	}
	if in.Kind == models.ProposalHandoff {
		if strings.TrimSpace(in.AgentName) == "" {
			return invalidProposal()
		}
		if _, ok := s.agents.Get(in.AgentName); !ok {
			return agentNotFound(in.AgentName)
		}
	} else if in.Workspace == nil || in.WorkspaceProposalID != "" || in.AgentName != "" || in.Prompt != "" {
		return invalidProposal()
	}
	if in.Workspace != nil && strings.TrimSpace(in.Workspace.Name) == "" {
		return invalidProposal()
	}
	if len(in.Prompt) > 128*1024 || len(in.RequestID) > 128 {
		return invalidProposal()
	}
	return nil
}

func (s *SoloService) newProposal(ctx context.Context, source *models.SoloSession, in ProposalInput, agent bool) (Proposal, error) {
	if err := s.checkProposal(source, in, agent); err != nil {
		return Proposal{}, err
	}
	if (in.Workspace != nil || in.WorkspaceProposalID != "") && in.SpaceID != "" {
		return Proposal{}, invalidProposal()
	}
	if in.WorkspaceProposalID != "" {
		linked, err := s.Proposal(ctx, source.ID, in.WorkspaceProposalID)
		if err != nil || linked.Kind != models.ProposalWorkspace || linked.ChatID != source.ChatID || !linked.FromAgent {
			return Proposal{}, deniedProposal()
		}
		p, err := proposalView(linked)
		if err != nil || p.State != models.ProposalPending {
			return Proposal{}, proposalConflict()
		}
		in.Workspace = p.Workspace
	} else if in.Workspace == nil {
		if in.SpaceID == "" {
			in.SpaceID = source.SpaceID
		}
		if _, err := s.folders.Resolve(ctx, source.UserID, source.FolderID, in.SpaceID); err != nil {
			return Proposal{}, err
		}
	}
	digest, err := soloflow.ContentDigest(in)
	if err != nil {
		return Proposal{}, err
	}
	id := uuid.NewString()
	if in.RequestID != "" {
		namespace := "user/"
		if agent {
			namespace = "agent/"
		}
		id = uuid.NewSHA1(uuid.NameSpaceURL, []byte(namespace+source.ID+"/"+in.RequestID)).String()
	}
	if in.Workspace != nil && in.WorkspaceProposalID == "" {
		workspace := *in.Workspace
		in.Workspace = &workspace
		in.Workspace.ParentID = source.SpaceID
		in.Workspace.RequestID = id
	}
	data, err := json.Marshal(in)
	if err != nil {
		return Proposal{}, err
	}
	row := s.PendingProposal(source, id, in.Kind, agent, string(data), digest, time.Now().Add(24*time.Hour))
	inserted, err := s.InsertProposal(ctx, &row)
	if err != nil {
		return Proposal{}, err
	}
	if !inserted {
		row, err = s.Proposal(ctx, source.ID, id)
		if err != nil {
			return Proposal{}, err
		}
		if row.Digest != digest {
			return Proposal{}, proposalConflict()
		}
	}
	return proposalView(row)
}

func (s *SoloService) CancelProposal(ctx context.Context, user, id, key string) (Proposal, error) {
	if _, err := s.Require(id, user); err != nil {
		return Proposal{}, err
	}
	row, err := s.Proposal(ctx, id, key)
	if err != nil {
		return Proposal{}, err
	}
	if row.State == models.ProposalCancelled {
		return proposalView(row)
	}
	if row.State != models.ProposalPending || row.Claim != "" {
		return Proposal{}, proposalConflict()
	}
	row.State = models.ProposalCancelled
	return s.finishProposal(ctx, &row)
}

func (s *SoloService) finishProposal(ctx context.Context, row *solo.ProposalRecord) (Proposal, error) {
	saved, err := s.AdvanceProposal(ctx, row)
	if err != nil {
		return Proposal{}, err
	}
	if saved {
		return proposalView(*row)
	}
	latest, err := s.Proposal(ctx, row.SessionID, row.ID)
	if err != nil {
		return Proposal{}, err
	}
	if latest.State != row.State || latest.Claim != row.Claim {
		return Proposal{}, proposalConflict()
	}
	return proposalView(latest)
}
