package app

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/cocofhu/grasp/internal/agentcatalog"
	agentapi "github.com/cocofhu/grasp/internal/agentcatalog/api"
	"github.com/cocofhu/grasp/internal/envauth"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/modelrouting"
	"github.com/cocofhu/grasp/internal/onboarding/api"
	"github.com/cocofhu/grasp/internal/runtime"
)

const (
	// OnboardingSoloAgentName is the role-free Agent created for Solo sessions.
	OnboardingSoloAgentName = "Solo"
)

// OnboardingRequiredTemplateIDs must all be part of the onboarding team.
var OnboardingRequiredTemplateIDs = []string{"clarify", "implement", "test_review", "deliver"}

// Service configures the built-in team and the role-free Solo Agent.
type Service struct {
	Skills      *agentcatalog.Service
	SharedAgent *agentcatalog.Shared
	models      *ModelSelection
}

// NewService wires dependencies. Model configurations and credentials are resolved by reference.
func NewService(skills *agentcatalog.Service, shared *agentcatalog.Shared, models *ModelSelection) *Service {
	return &Service{Skills: skills, SharedAgent: shared, models: models}
}

func (s *Service) Bootstrap(req api.OnboardingBootstrapRequest) (api.OnboardingBootstrapResult, error) {
	configuration, err := s.models.requireModelConfigurationSet(req.ModelConfigurationID, req.ModelConfigurationIDs)
	if err != nil {
		return api.OnboardingBootstrapResult{}, err
	}
	loc := onboardingLocaleFor(req.Language)
	region := strings.TrimSpace(req.Region)
	team, err := resolveOnboardingTeam(req.Language, req.Agents)
	if err != nil {
		return api.OnboardingBootstrapResult{}, err
	}
	templates := make([]agentapi.Agent, 0, len(team))
	for _, m := range team {
		tmpl, err := onboardingTemplateAgent(m.Role, loc.Language)
		if err != nil {
			return api.OnboardingBootstrapResult{}, err
		}
		tmpl.Name = m.Name
		selected := configuration
		configurationIDs := req.ModelConfigurationIDs
		if m.ModelConfigurationID != "" {
			configurationIDs = m.ModelConfigurationIDs
			selected, err = s.models.requireModelConfigurationSet(m.ModelConfigurationID, configurationIDs)
			if err != nil {
				return api.OnboardingBootstrapResult{}, err
			}
		}
		tmpl.AcpBackend = selected.Backend
		tmpl.InheritModel = false
		tmpl.ModelBinding = &modelrouting.Binding{Kind: modelrouting.BindingConfiguration, ConfigurationID: selected.ID, ConfigurationIDs: append([]string(nil), configurationIDs...)}
		tmpl.Layout.ConfigRoot = agentcatalog.DefaultConfigRootForBackend(tmpl.AcpBackend)
		if strings.TrimSpace(tmpl.Layout.WorkspaceDir) == "" {
			tmpl.Layout.WorkspaceDir = agentcatalog.DefaultWorkspaceDir
		}
		if tmpl.Env == nil {
			tmpl.Env = map[string]string{}
		}
		tmpl.Env = envauth.StripTemplateSecrets(tmpl.Env)
		delete(tmpl.Env, runtime.EnvCodeBuddyRegion)
		delete(tmpl.Env, runtime.EnvTraeRegion)
		applyOnboardingAgentRegion(tmpl.Env, string(selected.Backend), region)
		templates = append(templates, tmpl)
	}

	if err := s.seedSharedMCP(); err != nil {
		return api.OnboardingBootstrapResult{}, err
	}

	agentIDs := make([]string, 0, len(templates))
	for _, tmpl := range templates {
		if _, ok := s.Skills.Get(tmpl.Name); ok {
			// Re-entry keeps the saved Agent. Only missing canonical names are created.
			agentIDs = append(agentIDs, tmpl.Name)
			continue
		}
		if err := s.Skills.Save(tmpl); err != nil {
			return api.OnboardingBootstrapResult{}, fmt.Errorf("save agent %s: %w", tmpl.Name, err)
		}
		agentIDs = append(agentIDs, tmpl.Name)
	}

	soloLanguageKept, err := ensureOnboardingSolo(s.Skills, loc, configuration, req.ModelConfigurationIDs, region)
	if err != nil {
		return api.OnboardingBootstrapResult{}, fmt.Errorf("configure Solo agent: %w", err)
	}

	return api.OnboardingBootstrapResult{
		AgentIDs:         agentIDs,
		SoloAgentID:      OnboardingSoloAgentName,
		SoloLanguageKept: soloLanguageKept,
	}, nil
}

type onboardingTeamMember struct {
	Role                  agentapi.TeamRoleTemplate
	Name                  string
	ModelConfigurationID  string
	ModelConfigurationIDs []string
}

// resolveOnboardingTeam turns the wizard's choices into the Agents to save, in
// template order. Empty choices keep every template under the language's
// canonical names. A submitted team must include all four, and each name must
// match that canonical name.
func resolveOnboardingTeam(lang string, choices []api.OnboardingAgentChoice) ([]onboardingTeamMember, error) {
	canonical := canonicalOnboardingNames(lang)
	if len(choices) == 0 {
		out := make([]onboardingTeamMember, 0, len(agentcatalog.TeamTemplates()))
		for i, role := range agentcatalog.TeamTemplates() {
			out = append(out, onboardingTeamMember{Role: role, Name: canonical[i]})
		}
		return out, nil
	}
	picked := map[string]api.OnboardingAgentChoice{}
	for _, c := range choices {
		id := strings.TrimSpace(c.TemplateID)
		if _, ok := agentcatalog.TeamRoleByID(id); !ok {
			return nil, apperr.Wrap(api.ErrOnboardingInvalidTeam, http.StatusBadRequest, apperr.OnboardingTemplateUnknown, fmt.Sprintf("unknown template %q", id), map[string]any{"template": id})
		}
		if _, dup := picked[id]; dup {
			return nil, apperr.Wrap(api.ErrOnboardingInvalidTeam, http.StatusBadRequest, apperr.OnboardingTemplateDuplicate, fmt.Sprintf("duplicate template %q", id), map[string]any{"template": id})
		}
		picked[id] = c
	}
	for _, id := range OnboardingRequiredTemplateIDs {
		if _, ok := picked[id]; !ok {
			return nil, apperr.Wrap(api.ErrOnboardingInvalidTeam, http.StatusBadRequest, apperr.OnboardingTemplateRequired, fmt.Sprintf("template %q is required", id), map[string]any{"template": id})
		}
	}
	out := make([]onboardingTeamMember, 0, len(agentcatalog.TeamTemplates()))
	seen := map[string]bool{}
	for i, role := range agentcatalog.TeamTemplates() {
		c := picked[role.ID]
		name := canonical[i]
		if custom := strings.TrimSpace(c.Name); custom != "" {
			normalized, err := agentcatalog.NormalizeAndValidateAgentName(custom)
			if err != nil {
				return nil, err
			}
			if normalized != name {
				return nil, apperr.Wrap(api.ErrOnboardingInvalidTeam, http.StatusBadRequest, apperr.OnboardingAgentNameFixed, fmt.Sprintf("agent name %q must be %q", normalized, name), map[string]any{"agent": normalized, "expected": name})
			}
			name = normalized
		}
		if seen[name] {
			return nil, apperr.Wrap(api.ErrOnboardingInvalidTeam, http.StatusBadRequest, apperr.OnboardingAgentNameDuplicate, fmt.Sprintf("duplicate agent name %q", name), map[string]any{"agent": name})
		}
		seen[name] = true
		out = append(out, onboardingTeamMember{Role: role, Name: name, ModelConfigurationID: strings.TrimSpace(c.ModelConfigurationID), ModelConfigurationIDs: append([]string(nil), c.ModelConfigurationIDs...)})
	}
	return out, nil
}

func soloDefaultMCP() []agentapi.MCPServer {
	out := make([]agentapi.MCPServer, 0, len(soloMCPPresetIDs))
	for _, id := range soloMCPPresetIDs {
		if m, ok := agentcatalog.MCPPresetServer(id); ok {
			out = append(out, m)
		}
	}
	return out
}

// seedSharedMCP gives a new workspace's shared Agent the browser MCP, so
// every Agent inherits it. An entry with the same name is left as is.
func (s *Service) seedSharedMCP() error {
	if s.SharedAgent == nil {
		return errors.New("shared agent service unavailable")
	}
	cfg := s.SharedAgent.Get()
	browser, _ := agentcatalog.MCPPresetServer(agentcatalog.MCPPresetBrowser)
	for _, m := range cfg.MCP {
		if strings.TrimSpace(m.Name) == browser.Name {
			return nil
		}
	}
	cfg.MCP = append(cfg.MCP, browser)
	return s.SharedAgent.Save(cfg)
}

func applyOnboardingAgentRegion(env map[string]string, backend, region string) {
	if env == nil {
		return
	}
	switch agentcatalog.NormalizeAcpBackend(backend) {
	case modelrouting.BackendCodeBuddy:
		if region == "" {
			region = "public"
		}
		env[runtime.EnvCodeBuddyRegion] = region
	case modelrouting.BackendTrae:
		if region == "" {
			region = "intl"
		}
		env[runtime.EnvTraeRegion] = region
	case modelrouting.BackendKimiCode:
		if region == "" {
			region = "intl"
		}
		env[runtime.EnvKimiCodeRegion] = region
	}
}

var soloMCPPresetIDs = []string{agentcatalog.MCPPresetGraspTool, agentcatalog.MCPPresetBrowser, agentcatalog.MCPPresetDesktop}
