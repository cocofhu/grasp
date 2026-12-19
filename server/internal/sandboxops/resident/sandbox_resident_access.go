package resident

import (
	"context"

	agentapi "github.com/cocofhu/grasp/internal/agentcatalog/api"
	"github.com/cocofhu/grasp/internal/envauth"
	"github.com/cocofhu/grasp/internal/models"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
	changes "github.com/cocofhu/grasp/internal/workspacechanges/api/capture"
)

// EffectiveAgent applies the current shared settings to an execution snapshot.
func (s *Service) EffectiveAgent(agent agentapi.Agent) agentapi.Agent {
	return s.skills.Effective(agent)
}

// LockRecovery serializes Conversation admission with resident recovery or release.
func (s *Service) LockRecovery(ctx context.Context, id uint) (func(), error) {
	return s.lockSandboxRecovery(ctx, id)
}

// AttachResident returns the existing live guest without waking it.
func (s *Service) AttachResident(ctx context.Context, id uint) (*sandbox.Sandbox, error) {
	return s.conversationHandle(ctx, id)
}

func (s *Service) WorkspaceCaptureBinder() changes.BindCapture {
	return s.changes
}

func (s *Service) GitCredentialResolver() envauth.GitCredentialFunc {
	return s.gitCredential
}

func (s *Service) RepositoryCommitLookup() func(id string) (name, email, credentialID string, ok bool) {
	return s.repository
}

func (s *Service) TakeSandboxAsks(sessionID string) ([]models.ReactQuestion, []models.ReactForm) {
	if s.tools == nil {
		return nil, nil
	}
	return s.tools.TakePendingQuestions(sessionID), s.tools.TakePendingForms(sessionID)
}

func (s *Service) SetConversationBusyLookup(lookup func(uint) bool) {
	s.conversationBusy = lookup
}
