package services

import (
	"errors"
	"github.com/cocofhu/grasp/internal/visitmodel"

	"github.com/cocofhu/grasp/internal/sandboxops"
)

// RunRecoveryAgent resolves the applied configuration using the current Agent.
func (s *SandboxService) RunRecoveryAgent(profile, configurationID string) (sandboxops.RunRecoveryAgent, error) {
	if s.skills == nil {
		return sandboxops.RunRecoveryAgent{}, errors.New("workflow recovery agent service is unavailable")
	}
	agent, ok := s.skills.Get(profile)
	if !ok {
		return sandboxops.RunRecoveryAgent{}, errors.New("workflow recovery agent is unavailable")
	}
	selected, err := visitmodel.SelectConfiguration(s.db, s.effectiveAgent(agent), configurationID)
	if err != nil {
		return sandboxops.RunRecoveryAgent{}, err
	}
	return sandboxops.RunRecoveryAgent{
		Backend: selected.AcpBackend, ConfigurationID: selected.ModelBinding.ConfigurationID,
	}, nil
}
