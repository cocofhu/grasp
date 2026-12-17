package resident

import (
	"errors"
	"fmt"

	"github.com/cocofhu/grasp/internal/modelrouting"
	"github.com/cocofhu/grasp/internal/models"
	sandboxrecord "github.com/cocofhu/grasp/internal/sandbox/record"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
)

func (s *Service) prepareRecoveryInputs(row *sandboxrecord.Resident) (sandbox.Spec, error) {
	if row.Purpose != models.SandboxPurposeSolo {
		return sandbox.Spec{}, fmt.Errorf("unknown sandbox purpose %q", row.Purpose)
	}
	if s.skills == nil {
		return sandbox.Spec{}, errors.New("agent configuration service is unavailable")
	}
	agent, ok := s.skills.Get(row.Profile)
	if !ok {
		return sandbox.Spec{}, fmt.Errorf("recovery agent %q is unavailable", row.Profile)
	}
	agent = s.effectiveAgent(agent)
	session, err := s.soloResident.records.RecoverSandboxSession(row.ThreadID, row.ID)
	if err != nil {
		return sandbox.Spec{}, fmt.Errorf("load recovery session: %w", err)
	}
	if session.Status == models.SoloStatusClosed {
		return sandbox.Spec{}, errors.New("session has been cancelled")
	}
	agent, err = s.soloResident.appliedAgent(row, nil, agent)
	if err != nil {
		return sandbox.Spec{}, err
	}
	extra := agentContainerExtra{
		Repos: row.Repos, Recovering: true, Language: session.Language,
		InitialChatModel:           modelrouting.AppliedOrInitialModelID(session.AppliedModelSet, session.AppliedModelID, session.InitialModelID),
		InitialChatReasoningEffort: &session.AppliedReasoningEffort,
		InitialChatServiceTier:     &session.AppliedServiceTier,
	}
	prepared, err := s.prepareAgentContainer(row.Profile, row.ThreadID, row.RunID, row.Token, row.Name, s.soloResident.platformMCP(row), agent, extra)
	if err != nil {
		return sandbox.Spec{}, err
	}
	row.ModelBindingFingerprint = prepared.ModelFingerprint
	row.GitBindingsFingerprint = gitBindingsFingerprint(prepared.Spec.GitCredentials)
	return prepared.Spec, nil
}
