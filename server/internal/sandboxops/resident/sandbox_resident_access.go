package resident

import (
	"context"

	agentapi "github.com/cocofhu/grasp/internal/agentcatalog/api"
	"github.com/cocofhu/grasp/internal/envauth"
	"github.com/cocofhu/grasp/internal/models"
	sandboxrecord "github.com/cocofhu/grasp/internal/sandbox/record"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
	"github.com/cocofhu/grasp/internal/workspacechanges"
)

// EffectiveAgent applies the current shared settings to an execution snapshot.
func (s *Service) EffectiveAgent(agent agentapi.Agent) agentapi.Agent {
	return s.effectiveAgent(agent)
}

// LockRecovery serializes Solo admission with resident recovery or release.
func (s *Service) LockRecovery(ctx context.Context, id uint) (func(), error) {
	return s.lockSoloRecovery(ctx, id)
}

// AttachResident returns the existing live guest without waking it.
func (s *Service) AttachResident(ctx context.Context, id uint) (*sandbox.Sandbox, error) {
	return s.soloHandle(ctx, id)
}

// RestartSoloAgent restarts the coding session within its current resident.
func (s *Service) RestartSoloAgent(ctx context.Context, id uint) error {
	return s.restartSoloAgent(ctx, id)
}

func (s *Service) CachedRecoveryKind(row *sandboxrecord.Resident) (models.SandboxRecoveryKind, bool) {
	return s.cachedRecoveryKind(row)
}

func (s *Service) KnownIdleReclaimExempt(row *sandboxrecord.Resident) bool {
	return s.knownIdleReclaimExempt(row)
}

func (s *Service) WorkspaceCaptureBinder() workspacechanges.BindCapture {
	return s.changes
}

func (s *Service) GitCredentialResolver() envauth.GitCredentialFunc {
	return s.gitCredential
}

func (s *Service) ProjectCommitLookup() func(id string) (name, email, credentialID string, ok bool) {
	return s.project
}

func (s *Service) SoloAskNamespace(id uint) string {
	if s.soloScope == nil || id == 0 {
		return ""
	}
	row, err := s.Get(id)
	if err != nil {
		return ""
	}
	return row.RunID
}

func (s *Service) TakeSandboxAsks(runID string) ([]models.ReactQuestion, []models.ReactForm) {
	return s.soloScope.TakeSoloAsks(runID)
}

func (s *Service) SetSoloBusyLookup(lookup func(uint) bool) {
	s.soloBusy = lookup
}
