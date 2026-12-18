package app

import (
	"strings"

	agentapi "github.com/cocofhu/grasp/internal/agentcatalog/api"
	"github.com/cocofhu/grasp/internal/envauth"

	"github.com/cocofhu/grasp/internal/agentcatalog"
	"github.com/cocofhu/grasp/internal/lang"
)

// EngineerDisplayName builds "{prefix}{roleLabel}".
func EngineerDisplayName(prefix, roleLabelZH string) string {
	return strings.TrimSpace(prefix) + strings.TrimSpace(roleLabelZH)
}

func onboardingTemplateAgent(role agentapi.TeamRoleTemplate, l lang.Tag) (agentapi.Agent, error) {
	tmpl, err := agentcatalog.LoadTeamAgentTemplate(role.EmbedName, l)
	if err != nil {
		return agentapi.Agent{}, err
	}
	tmpl.Language = string(l)
	tmpl.Env = envauth.StripTemplateSecrets(tmpl.Env)
	return tmpl, nil
}
