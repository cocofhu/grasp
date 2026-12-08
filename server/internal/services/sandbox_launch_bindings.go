package services

import (
	sandboxapi "github.com/cocofhu/grasp/internal/sandbox/api"
	"strings"

	agentapi "github.com/cocofhu/grasp/internal/agentcatalog/api"

	"github.com/cocofhu/grasp/internal/modelrouting"
	"github.com/cocofhu/grasp/internal/models"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
)

func gitBindingsFingerprint(credentials []sandbox.GitCredential) string {
	return sandbox.SpecFingerprint(sandbox.Spec{GitCredentials: credentials})
}

type sandboxBindings struct {
	model, git string
}

func (s *SandboxService) currentBindingFingerprints(agent agentapi.Agent, repos []models.SessionRepo) (model, git string, err error) {
	bindings, err := s.currentSandboxBindings(agent, repos)
	return bindings.model, bindings.git, err
}

func (s *SandboxService) currentSandboxBindings(agent agentapi.Agent, repos []models.SessionRepo) (sandboxBindings, error) {
	if agent.ModelBinding == nil || agent.ModelBinding.Kind != modelrouting.BindingConfiguration || strings.TrimSpace(agent.ModelBinding.ConfigurationID) == "" {
		return sandboxBindings{}, errNoModelConfiguration
	}
	model, git, err := s.launcher.CurrentBindings(agent, repos)
	return sandboxBindings{model: model, git: git}, err
}

func checkAppliedBindings(bindings sandboxBindings, row *sandboxapi.Resident, live *liveSandbox) error {
	appliedModel, appliedGit := "", ""
	if live != nil {
		appliedModel, appliedGit = live.modelBindingFingerprint, live.gitBindingsFingerprint
	}
	if row != nil {
		if row.ModelBindingFingerprint != "" {
			appliedModel = row.ModelBindingFingerprint
		}
		if row.GitBindingsFingerprint != "" {
			appliedGit = row.GitBindingsFingerprint
		}
	}
	if bindings.model != appliedModel {
		return errStaleModelBinding
	}
	if bindings.git != appliedGit {
		return errStaleRepoBinding
	}
	return nil
}
