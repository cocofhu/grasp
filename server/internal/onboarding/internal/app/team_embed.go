package app

import (
	"fmt"
	"strings"

	agentapi "github.com/cocofhu/grasp/internal/agentcatalog/api"
	"github.com/cocofhu/grasp/internal/envauth"

	"github.com/cocofhu/grasp/internal/agentcatalog"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/models"
)

// EngineerDisplayName builds "{prefix}{roleLabel}".
func EngineerDisplayName(prefix, roleLabelZH string) string {
	return strings.TrimSpace(prefix) + strings.TrimSpace(roleLabelZH)
}

// loadDefaultWorkflowEnvelope reads the built-in default workflow
// Clarification, implementation, review and delivery run in order; a failed review returns to implementation.
func loadDefaultWorkflowEnvelope(validate func([]byte) (models.ExportEnvelope, error)) (models.ExportEnvelope, error) {
	raw, err := agentcatalog.DefaultWorkflowSource()
	if err != nil {
		return models.ExportEnvelope{}, fmt.Errorf("read default workflow embed: %w", err)
	}
	env, err := validate(raw)
	if err != nil {
		return models.ExportEnvelope{}, err
	}
	env.Name = OnboardingWorkflowName
	env.NeedsRepo = true
	return env, nil
}

// onboardingTemplateAgent loads a built-in template as the Agent onboarding
// saves, speaking the wizard's language.
func onboardingTemplateAgent(role agentapi.TeamRoleTemplate, l lang.Tag) (agentapi.Agent, error) {
	tmpl, err := agentcatalog.LoadTeamAgentTemplate(role.EmbedName, l)
	if err != nil {
		return agentapi.Agent{}, err
	}
	tmpl.Language = string(l)
	tmpl.Env = envauth.StripTemplateSecrets(tmpl.Env)
	return tmpl, nil
}
